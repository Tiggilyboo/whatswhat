package app

import (
	"context"
	"fmt"

	wwdb "github.com/tiggilyboo/whatswhat/db"
	"github.com/tiggilyboo/whatswhat/internal/ports"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

type MessageHandlerDeps struct {
	DeviceJID         types.JID
	ConversationRepo  ports.ConversationRepo
	MessageRepo       ports.MessageRepo
	IsChatVisibleFor  func(types.JID) bool
	QueueNotification func(*events.Message)
}

func HandleMessageEvent(ctx context.Context, evt *events.Message, deps MessageHandlerDeps) error {
	if evt == nil {
		return fmt.Errorf("message event is nil")
	}
	if deps.ConversationRepo == nil || deps.MessageRepo == nil {
		return fmt.Errorf("message dependencies unavailable")
	}

	existingChat, err := deps.ConversationRepo.Get(ctx, deps.DeviceJID, evt.Info.Chat)
	if err != nil {
		return fmt.Errorf("no existing chat: %w", err)
	}
	if existingChat == nil {
		existingChat = &ports.ConversationRecord{
			ChatJID: evt.Info.Chat,
			Name:    evt.Info.PushName,
		}
	}
	existingChat.LastMessageTimestamp = evt.Info.Timestamp

	if !evt.Info.IsFromMe && deps.QueueNotification != nil {
		visible := false
		if deps.IsChatVisibleFor != nil {
			visible = deps.IsChatVisibleFor(evt.Info.Chat)
		}
		if !visible {
			go deps.QueueNotification(evt)
		}
	}

	if err := deps.ConversationRepo.Put(ctx, deps.DeviceJID, existingChat); err != nil {
		return fmt.Errorf("unable to put conversation for new message: %w", err)
	}

	message, err := wwdb.NewMessageFromEvent(deps.DeviceJID, evt)
	if err != nil {
		return fmt.Errorf("unable to make new db message: %w", err)
	}
	if err := message.SaveMessageData(); err != nil {
		return err
	}
	if err := deps.MessageRepo.Put(ctx, deps.DeviceJID, evt.Info.Chat, []*ports.MessageRecord{{
		DeviceJID:     message.DeviceJID,
		ChatJID:       message.ChatJID,
		SenderJID:     message.SenderJID,
		MessageID:     message.MessageID,
		UnixTimestamp: message.UnixTimestamp,
		MessageData:   message.MessageData,
		Message:       message.Message,
	}}); err != nil {
		return err
	}
	if err := deps.ConversationRepo.UpdateLastMessageTimestamp(ctx, deps.DeviceJID, evt.Info.Chat); err != nil {
		return err
	}
	return nil
}
