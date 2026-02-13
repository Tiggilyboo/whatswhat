package view

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tiggilyboo/whatswhat/internal/ports"
	"github.com/tiggilyboo/whatswhat/view/models"
	"go.mau.fi/whatsmeow/types"
)

type fakeMessagingPort struct {
	sendTextID  types.MessageID
	sendTextTS  time.Time
	sendTextErr error
	called      bool
}

func (f *fakeMessagingPort) Download(context.Context, any) ([]byte, error) { return nil, nil }
func (f *fakeMessagingPort) SendText(_ context.Context, _ types.JID, _ string) (types.MessageID, time.Time, error) {
	f.called = true
	if f.sendTextErr != nil {
		return "", time.Time{}, f.sendTextErr
	}
	return f.sendTextID, f.sendTextTS, nil
}
func (f *fakeMessagingPort) SendHistorySyncRequest(context.Context, types.JID, *types.MessageInfo, int) (types.MessageID, error) {
	return "", nil
}
func (f *fakeMessagingPort) GenerateMessageID() types.MessageID { return "generated" }
func (f *fakeMessagingPort) SendAppStateMarkRead(context.Context, types.JID, time.Time, bool) error {
	return nil
}

type fakeUiParent struct {
	deviceJID           *types.JID
	messagingPort       ports.MessagingPort
	persisted           *models.MessageModel
	persistErr          error
	queuedIdentifier    Message
	queuedIntent        Response
	queuedMessageCalled bool
}

func (f *fakeUiParent) QueueMessage(Message, interface{}) {}
func (f *fakeUiParent) QueueMessageWithIntent(id Message, _ interface{}, intent Response) {
	f.queuedIdentifier = id
	f.queuedIntent = intent
	f.queuedMessageCalled = true
}
func (f *fakeUiParent) GetUIExecutor() UIExecutor                   { return NewSyncUIExecutor() }
func (f *fakeUiParent) GetSessionPort() ports.SessionPort           { return nil }
func (f *fakeUiParent) GetContactsPort() ports.ContactsPort         { return nil }
func (f *fakeUiParent) GetProfilePort() ports.ProfilePort           { return nil }
func (f *fakeUiParent) GetQRPort() ports.QRPort                     { return nil }
func (f *fakeUiParent) GetMessagingPort() ports.MessagingPort       { return f.messagingPort }
func (f *fakeUiParent) GetConversationRepo() ports.ConversationRepo { return nil }
func (f *fakeUiParent) GetMessageRepo() ports.MessageRepo           { return nil }
func (f *fakeUiParent) GetPushNameRepo() ports.PushNameRepo         { return nil }
func (f *fakeUiParent) PersistOutgoingMessage(_ context.Context, m *models.MessageModel) error {
	if f.persistErr != nil {
		return f.persistErr
	}
	f.persisted = m
	return nil
}
func (f *fakeUiParent) GetDeviceJID() *types.JID                                         { return f.deviceJID }
func (f *fakeUiParent) GetSelfPushName() string                                          { return "Me" }
func (f *fakeUiParent) GetWindowSize() (int, int)                                        { return 800, 600 }
func (f *fakeUiParent) RequestHistory(types.JID, int, context.Context, chan RequestInfo) {}

func TestSendPendingMessageUsesPortsAndPersists(t *testing.T) {
	chatJID := types.NewJID("chat-1", types.DefaultUserServer)
	deviceJID := types.NewJID("self-1", types.DefaultUserServer)
	sentAt := time.Now().UTC()

	msg := models.NewPendingMessage("Pending", chatJID, deviceJID, "Me", "hello", models.MessageTypeText, nil)
	pending := &messageRowUi{message: &msg}
	messaging := &fakeMessagingPort{sendTextID: "msg-123", sendTextTS: sentAt}
	parent := &fakeUiParent{deviceJID: &deviceJID, messagingPort: messaging}

	ch := &ChatUiView{
		parent:         parent,
		chat:           &models.ConversationModel{ChatJID: chatJID},
		messagePending: pending,
	}

	ch.sendPendingMessage(context.Background(), &msg)

	if !messaging.called {
		t.Fatal("expected MessagingPort.SendText to be called")
	}
	if pending.message.ID != "msg-123" {
		t.Fatalf("expected pending message ID updated, got %q", pending.message.ID)
	}
	if !pending.message.Timestamp.Equal(sentAt) {
		t.Fatalf("expected pending message timestamp %v, got %v", sentAt, pending.message.Timestamp)
	}
	if parent.persisted != pending.message {
		t.Fatal("expected PersistOutgoingMessage to receive pending message model")
	}
	if !parent.queuedMessageCalled {
		t.Fatal("expected chat list refresh message to be queued")
	}
	if parent.queuedIdentifier != ChatListView || parent.queuedIntent != ResponseIgnore {
		t.Fatalf("unexpected queued message: id=%v intent=%v", parent.queuedIdentifier, parent.queuedIntent)
	}
}

func TestSendPendingMessageDoesNotPersistOnSendError(t *testing.T) {
	chatJID := types.NewJID("chat-1", types.DefaultUserServer)
	deviceJID := types.NewJID("self-1", types.DefaultUserServer)

	msg := models.NewPendingMessage("Pending", chatJID, deviceJID, "Me", "hello", models.MessageTypeText, nil)
	pending := &messageRowUi{message: &msg}
	messaging := &fakeMessagingPort{sendTextErr: errors.New("send failed")}
	parent := &fakeUiParent{deviceJID: &deviceJID, messagingPort: messaging}

	ch := &ChatUiView{
		parent:         parent,
		chat:           &models.ConversationModel{ChatJID: chatJID},
		messagePending: pending,
	}

	ch.sendPendingMessage(context.Background(), &msg)

	if !messaging.called {
		t.Fatal("expected MessagingPort.SendText to be called")
	}
	if parent.persisted != nil {
		t.Fatal("expected no persisted message when send fails")
	}
	if parent.queuedMessageCalled {
		t.Fatal("expected no chat list refresh message when send fails")
	}
}
