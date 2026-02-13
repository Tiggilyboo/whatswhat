package ports

import (
	"context"
	"fmt"
	"time"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

type ConversationRecord struct {
	ChatJID              types.JID
	LastMessageTimestamp time.Time
	UnreadCount          uint32
	Name                 string
}

type MessageRecord struct {
	DeviceJID     types.JID
	ChatJID       types.JID
	SenderJID     types.JID
	MessageID     types.MessageID
	UnixTimestamp *int64
	MessageData   []byte
	Message       *waE2E.Message
}

func (m *MessageRecord) Timestamp() time.Time {
	if m == nil || m.UnixTimestamp == nil {
		return time.Time{}
	}
	return time.Unix(*m.UnixTimestamp, 0)
}

func (m *MessageRecord) LoadMessage() error {
	if m.MessageData == nil {
		return fmt.Errorf("nil message data")
	}
	if len(m.MessageData) == 0 {
		m.Message = &waE2E.Message{}
		return nil
	}
	msg := waE2E.Message{}
	if err := proto.Unmarshal(m.MessageData, &msg); err != nil {
		return err
	}
	m.Message = &msg
	return nil
}

func (m *MessageRecord) SaveMessageData() error {
	if m.Message == nil {
		return fmt.Errorf("message is nil %v", m.MessageID)
	}
	bytes, err := proto.Marshal(m.Message)
	if err != nil {
		return err
	}
	m.MessageData = bytes
	return nil
}

type PushNameRecord struct {
	JID  types.JID
	Name string
}

type ConversationRepo interface {
	GetRecent(ctx context.Context, deviceJID types.JID, limit int, archived bool) ([]*ConversationRecord, error)
	Get(ctx context.Context, deviceJID types.JID, chatJID types.JID) (*ConversationRecord, error)
	Put(ctx context.Context, deviceJID types.JID, convo *ConversationRecord) error
	Delete(ctx context.Context, deviceJID types.JID, chatJID types.JID) error
	DeleteAll(ctx context.Context, deviceJID types.JID) error
	UpdateLastMessageTimestamp(ctx context.Context, deviceJID types.JID, chatJID types.JID) error
}

type MessageRepo interface {
	GetBetween(ctx context.Context, deviceJID types.JID, chatJID types.JID, start, end *time.Time, limit int) ([]*MessageRecord, error)
	Put(ctx context.Context, deviceJID types.JID, chatJID types.JID, msgs []*MessageRecord) error
	DeleteAll(ctx context.Context, deviceJID types.JID) error
	DeleteAllInChat(ctx context.Context, deviceJID types.JID, chatJID types.JID) error
}

type PushNameRepo interface {
	Get(ctx context.Context, deviceJID types.JID) (map[types.JID]string, error)
	Put(ctx context.Context, deviceJID types.JID, names []PushNameRecord) error
	DeleteAll(ctx context.Context, deviceJID types.JID) error
}
