package app

import (
	"context"
	"testing"
	"time"

	"github.com/tiggilyboo/whatswhat/internal/ports"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

type fakeMessageRepo struct {
	putCalls int
	lastChat types.JID
	lastMsgs []*ports.MessageRecord
}

func (f *fakeMessageRepo) GetBetween(context.Context, types.JID, types.JID, *time.Time, *time.Time, int) ([]*ports.MessageRecord, error) {
	return nil, nil
}
func (f *fakeMessageRepo) Put(_ context.Context, _ types.JID, c types.JID, msgs []*ports.MessageRecord) error {
	f.putCalls++
	f.lastChat = c
	f.lastMsgs = msgs
	return nil
}
func (f *fakeMessageRepo) DeleteAll(context.Context, types.JID) error                  { return nil }
func (f *fakeMessageRepo) DeleteAllInChat(context.Context, types.JID, types.JID) error { return nil }

func makeEvent(chat types.JID, isFromMe bool) *events.Message {
	ts := time.Now().UTC()
	id := types.MessageID("msg-1")
	sender := types.NewJID("sender", types.DefaultUserServer)
	return &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{
				Chat:     chat,
				Sender:   sender,
				IsFromMe: isFromMe,
				IsGroup:  chat.Server == types.GroupServer,
			},
			ID:        id,
			PushName:  "Sender",
			Timestamp: ts,
		},
		Message: &waE2E.Message{
			Conversation: proto.String("hello"),
		},
	}
}

func TestHandleMessageEventSavesConversationAndMessage(t *testing.T) {
	chat := types.NewJID("chat", types.DefaultUserServer)
	device := types.NewJID("self", types.DefaultUserServer)
	convoRepo := &fakeConversationRepo{}
	msgRepo := &fakeMessageRepo{}

	err := HandleMessageEvent(context.Background(), makeEvent(chat, false), MessageHandlerDeps{
		DeviceJID:        device,
		ConversationRepo: convoRepo,
		MessageRepo:      msgRepo,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if convoRepo.deletedJID != nil {
		t.Fatal("did not expect delete call")
	}
	if msgRepo.putCalls != 1 {
		t.Fatalf("expected one message put call, got %d", msgRepo.putCalls)
	}
	if len(msgRepo.lastMsgs) != 1 || msgRepo.lastMsgs[0] == nil {
		t.Fatal("expected one saved message")
	}
	if msgRepo.lastMsgs[0].MessageData == nil {
		t.Fatal("expected serialized message data")
	}
}

func TestHandleMessageEventQueuesNotificationWhenChatNotVisible(t *testing.T) {
	chat := types.NewJID("chat", types.DefaultUserServer)
	device := types.NewJID("self", types.DefaultUserServer)
	convoRepo := &fakeConversationRepo{}
	msgRepo := &fakeMessageRepo{}
	notified := make(chan struct{}, 1)

	err := HandleMessageEvent(context.Background(), makeEvent(chat, false), MessageHandlerDeps{
		DeviceJID:        device,
		ConversationRepo: convoRepo,
		MessageRepo:      msgRepo,
		IsChatVisibleFor: func(types.JID) bool { return false },
		QueueNotification: func(*events.Message) {
			notified <- struct{}{}
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	select {
	case <-notified:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("expected notification callback")
	}
}

func TestHandleMessageEventSkipsNotificationWhenChatVisible(t *testing.T) {
	chat := types.NewJID("chat", types.DefaultUserServer)
	device := types.NewJID("self", types.DefaultUserServer)
	convoRepo := &fakeConversationRepo{}
	msgRepo := &fakeMessageRepo{}
	notified := make(chan struct{}, 1)

	err := HandleMessageEvent(context.Background(), makeEvent(chat, false), MessageHandlerDeps{
		DeviceJID:        device,
		ConversationRepo: convoRepo,
		MessageRepo:      msgRepo,
		IsChatVisibleFor: func(types.JID) bool { return true },
		QueueNotification: func(*events.Message) {
			notified <- struct{}{}
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	select {
	case <-notified:
		t.Fatal("did not expect notification callback")
	case <-time.After(100 * time.Millisecond):
	}
}
