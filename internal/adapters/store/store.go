package storeadapter

import (
	"context"
	"time"

	"github.com/tiggilyboo/whatswhat/db"
	"github.com/tiggilyboo/whatswhat/internal/ports"
	"go.mau.fi/whatsmeow/types"
)

type ConversationRepo struct{ q *db.ConversationQuery }
type MessageRepo struct{ q *db.MessageQuery }
type PushNameRepo struct{ q *db.PushNameQuery }

func NewConversationRepo(chatDB *db.Database) *ConversationRepo {
	return &ConversationRepo{q: chatDB.Conversation}
}
func NewMessageRepo(chatDB *db.Database) *MessageRepo   { return &MessageRepo{q: chatDB.Message} }
func NewPushNameRepo(chatDB *db.Database) *PushNameRepo { return &PushNameRepo{q: chatDB.PushName} }

func (r *ConversationRepo) GetRecent(ctx context.Context, d types.JID, l int, a bool) ([]*ports.ConversationRecord, error) {
	rows, err := r.q.GetRecent(ctx, d, l, a)
	if err != nil {
		return nil, err
	}
	out := make([]*ports.ConversationRecord, 0, len(rows))
	for _, c := range rows {
		if c == nil {
			continue
		}
		unread := uint32(0)
		if c.UnreadCount != nil {
			unread = *c.UnreadCount
		}
		out = append(out, &ports.ConversationRecord{
			ChatJID:              c.ChatJID,
			LastMessageTimestamp: c.LastMessageTimestamp,
			UnreadCount:          unread,
			Name:                 c.Name,
		})
	}
	return out, nil
}
func (r *ConversationRepo) Get(ctx context.Context, d types.JID, c types.JID) (*ports.ConversationRecord, error) {
	row, err := r.q.Get(ctx, d, c)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, nil
	}
	unread := uint32(0)
	if row.UnreadCount != nil {
		unread = *row.UnreadCount
	}
	return &ports.ConversationRecord{
		ChatJID:              row.ChatJID,
		LastMessageTimestamp: row.LastMessageTimestamp,
		UnreadCount:          unread,
		Name:                 row.Name,
	}, nil
}
func (r *ConversationRepo) Put(ctx context.Context, d types.JID, convo *ports.ConversationRecord) error {
	unread := convo.UnreadCount
	row := &db.Conversation{
		ChatJID:              convo.ChatJID,
		LastMessageTimestamp: convo.LastMessageTimestamp,
		UnreadCount:          &unread,
		Name:                 convo.Name,
	}
	return r.q.Put(ctx, d, row)
}
func (r *ConversationRepo) Delete(ctx context.Context, d types.JID, c types.JID) error {
	return r.q.Delete(ctx, d, c)
}
func (r *ConversationRepo) DeleteAll(ctx context.Context, d types.JID) error {
	return r.q.DeleteAll(ctx, d)
}
func (r *ConversationRepo) UpdateLastMessageTimestamp(ctx context.Context, d types.JID, c types.JID) error {
	return r.q.UpdateLastMessageTimestamp(ctx, d, c)
}

func (r *MessageRepo) GetBetween(ctx context.Context, d types.JID, c types.JID, s, e *time.Time, l int) ([]*ports.MessageRecord, error) {
	rows, err := r.q.GetBetween(ctx, d, c, s, e, l)
	if err != nil {
		return nil, err
	}
	out := make([]*ports.MessageRecord, 0, len(rows))
	for _, m := range rows {
		if m == nil {
			continue
		}
		out = append(out, &ports.MessageRecord{
			DeviceJID:     m.DeviceJID,
			ChatJID:       m.ChatJID,
			SenderJID:     m.SenderJID,
			MessageID:     m.MessageID,
			UnixTimestamp: m.UnixTimestamp,
			MessageData:   m.MessageData,
			Message:       m.Message,
		})
	}
	return out, nil
}
func (r *MessageRepo) Put(ctx context.Context, d types.JID, c types.JID, msgs []*ports.MessageRecord) error {
	dbMsgs := make([]*db.Message, 0, len(msgs))
	for _, m := range msgs {
		if m == nil {
			continue
		}
		dbMsgs = append(dbMsgs, &db.Message{
			DeviceJID:     m.DeviceJID,
			ChatJID:       m.ChatJID,
			SenderJID:     m.SenderJID,
			MessageID:     m.MessageID,
			UnixTimestamp: m.UnixTimestamp,
			MessageData:   m.MessageData,
			Message:       m.Message,
		})
	}
	return r.q.Put(ctx, d, c, dbMsgs)
}
func (r *MessageRepo) DeleteAll(ctx context.Context, d types.JID) error { return r.q.DeleteAll(ctx, d) }
func (r *MessageRepo) DeleteAllInChat(ctx context.Context, d types.JID, c types.JID) error {
	return r.q.DeleteAllInChat(ctx, d, c)
}

func (r *PushNameRepo) Get(ctx context.Context, d types.JID) (map[types.JID]string, error) {
	rows, err := r.q.Get(ctx, d)
	if err != nil {
		return nil, err
	}
	out := make(map[types.JID]string, len(rows))
	for jid, row := range rows {
		if row != nil {
			out[jid] = row.Name
		}
	}
	return out, nil
}
func (r *PushNameRepo) Put(ctx context.Context, d types.JID, p []ports.PushNameRecord) error {
	rows := make([]*db.PushName, 0, len(p))
	for _, n := range p {
		row := n
		rows = append(rows, &db.PushName{JID: row.JID, Name: row.Name})
	}
	return r.q.Put(ctx, d, rows)
}
func (r *PushNameRepo) DeleteAll(ctx context.Context, d types.JID) error {
	return r.q.DeleteAll(ctx, d)
}
