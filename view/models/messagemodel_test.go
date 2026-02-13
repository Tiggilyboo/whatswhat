package models

import (
	"testing"
	"time"

	"github.com/tiggilyboo/whatswhat/internal/ports"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
)

func TestGetMessageModelIsGroupDerivedFromChatJID(t *testing.T) {
	now := time.Now().Unix()
	chatJID := types.NewJID("group-1", types.GroupServer)
	senderJID := types.NewJID("member-1", types.DefaultUserServer)
	deviceJID := types.NewJID("self", types.DefaultUserServer)
	text := "hello"

	msg := &ports.MessageRecord{
		DeviceJID:     deviceJID,
		ChatJID:       chatJID,
		SenderJID:     senderJID,
		MessageID:     "msg-1",
		UnixTimestamp: &now,
		Message:       &waE2E.Message{Conversation: &text},
	}

	model, err := GetMessageModel("Member", msg)
	if err != nil {
		t.Fatalf("GetMessageModel returned error: %v", err)
	}
	if !model.IsGroup {
		t.Fatalf("expected IsGroup to be true for group chat JID")
	}
}
