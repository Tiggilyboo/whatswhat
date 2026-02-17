package app

import (
	"context"
	"fmt"
	"time"

	wwdb "github.com/tiggilyboo/whatswhat/db"
	"github.com/tiggilyboo/whatswhat/internal/ports"
	"github.com/tiggilyboo/whatswhat/view/models"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	waWeb "go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

type HistorySyncDeps struct {
	DeviceJID               types.JID
	PushNames               map[types.JID]string
	ParseWebMessage         func(types.JID, *waWeb.WebMessageInfo) (*events.Message, error)
	ConversationRepo        ports.ConversationRepo
	MessageRepo             ports.MessageRepo
	PushNameRepo            ports.PushNameRepo
	RequestRegistry         *HistoryRequestRegistry
	QueueUnreadNotification func(*waHistorySync.Conversation)
}

func ProcessHistorySync(ctx context.Context, evt *events.HistorySync, deps HistorySyncDeps) (int, error) {
	if evt == nil || evt.Data == nil {
		return 0, fmt.Errorf("history sync event is empty")
	}
	if deps.ParseWebMessage == nil {
		return 0, fmt.Errorf("history parser is not configured")
	}
	if deps.PushNames == nil {
		deps.PushNames = make(map[types.JID]string)
	}

	isOnDemand := *evt.Data.SyncType.Enum() == waHistorySync.HistorySync_ON_DEMAND
	failedToSaveConversations := 0
	failedToSaveMessages := 0
	addedMessages := 0

	pushNames := make([]ports.PushNameRecord, 0, len(evt.Data.Pushnames))
	for _, pn := range evt.Data.Pushnames {
		if pn == nil || pn.ID == nil || pn.Pushname == nil {
			continue
		}
		pnID, err := types.ParseJID(pn.GetID())
		if err != nil {
			continue
		}
		deps.PushNames[pnID] = pn.GetPushname()
		pushNames = append(pushNames, ports.PushNameRecord{JID: pnID, Name: pn.GetPushname()})
	}
	if len(pushNames) > 0 {
		if err := deps.PushNameRepo.Put(ctx, deps.DeviceJID, pushNames); err != nil {
			return 0, fmt.Errorf("unable to update pushnames: %w", err)
		}
	}

	for _, convo := range evt.Data.Conversations {
		if convo == nil {
			continue
		}

		chatJID, err := types.ParseJID(convo.GetID())
		if err != nil {
			return 0, fmt.Errorf("unable to parse conversation JID: %w", err)
		}

		var maxTime time.Time
		var minTime time.Time
		msgRecords := make([]*ports.MessageRecord, 0, len(convo.GetMessages()))
		for _, rawMsg := range convo.GetMessages() {
			msgEvt, err := deps.ParseWebMessage(chatJID, rawMsg.GetMessage())
			if err != nil {
				continue
			}
			if maxTime.IsZero() || msgEvt.Info.Timestamp.After(maxTime) {
				maxTime = msgEvt.Info.Timestamp
			}
			if minTime.IsZero() || msgEvt.Info.Timestamp.Before(minTime) {
				minTime = msgEvt.Info.Timestamp
			}
			if msgEvt.Message == nil {
				msgEvt.UnwrapRaw()
			}
			message, err := wwdb.NewMessageFromEvent(deps.DeviceJID, msgEvt)
			if err != nil {
				continue
			}
			if err = message.SaveMessageData(); err != nil {
				continue
			}
			msgRecords = append(msgRecords, &ports.MessageRecord{
				DeviceJID:     message.DeviceJID,
				ChatJID:       message.ChatJID,
				SenderJID:     message.SenderJID,
				MessageID:     message.MessageID,
				UnixTimestamp: message.UnixTimestamp,
				MessageData:   message.MessageData,
				Message:       message.Message,
			})
		}

		if isOnDemand && deps.RequestRegistry != nil {
			deps.RequestRegistry.Resolve(chatJID, models.OnDemandRequestInfo{
				ChatJID: chatJID,
				MinTime: minTime,
			})
		}

		var convoLastMsgTime time.Time
		if convo.LastMsgTimestamp == nil || *convo.LastMsgTimestamp == 0 {
			convoLastMsgTime = time.Time{}
		} else {
			convoLastMsgTime = time.Unix(int64(*convo.LastMsgTimestamp), 0)
		}
		if maxTime.After(convoLastMsgTime) {
			convoLastMsgTime = maxTime
		}

		if len(msgRecords) > 0 {
			fallbackChatName := chatJID.User
			if fallbackPushName, ok := deps.PushNames[chatJID]; ok {
				fallbackChatName = fallbackPushName
			}

			dbConvo := wwdb.NewConversation(deps.DeviceJID, chatJID, fallbackChatName, convo)
			if err := deps.ConversationRepo.Put(ctx, deps.DeviceJID, &ports.ConversationRecord{
				ChatJID:              dbConvo.ChatJID,
				LastMessageTimestamp: dbConvo.LastMessageTimestamp,
				Name:                 dbConvo.Name,
			}); err != nil {
				failedToSaveConversations++
				continue
			}
			if err := deps.MessageRepo.Put(ctx, deps.DeviceJID, chatJID, msgRecords); err != nil {
				failedToSaveMessages += len(msgRecords)
				continue
			}
			addedMessages += len(msgRecords)

			if err := deps.ConversationRepo.UpdateLastMessageTimestamp(ctx, deps.DeviceJID, dbConvo.ChatJID); err != nil {
				failedToSaveConversations++
				continue
			}
		}

		if len(msgRecords) > 0 && convo.GetUnreadCount() > 0 && deps.QueueUnreadNotification != nil {
			go deps.QueueUnreadNotification(convo)
		}
	}

	if failedToSaveConversations > 0 || failedToSaveMessages > 0 {
		return addedMessages, fmt.Errorf("failed to save %v conversations and %v messages", failedToSaveConversations, failedToSaveMessages)
	}
	return addedMessages, nil
}
