package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tiggilyboo/whatswhat/internal/ports"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	waWeb "go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

type hsConversationRepo struct {
	putErr      error
	updateErr   error
	putCalls    int
	updateCalls int
}

func (r *hsConversationRepo) GetRecent(context.Context, types.JID, int, bool) ([]*ports.ConversationRecord, error) {
	return nil, nil
}
func (r *hsConversationRepo) Get(context.Context, types.JID, types.JID) (*ports.ConversationRecord, error) {
	return nil, nil
}
func (r *hsConversationRepo) Put(context.Context, types.JID, *ports.ConversationRecord) error {
	r.putCalls++
	return r.putErr
}
func (r *hsConversationRepo) Delete(context.Context, types.JID, types.JID) error { return nil }
func (r *hsConversationRepo) DeleteAll(context.Context, types.JID) error         { return nil }
func (r *hsConversationRepo) UpdateLastMessageTimestamp(context.Context, types.JID, types.JID) error {
	r.updateCalls++
	return r.updateErr
}

type hsMessageRepo struct {
	putErr   error
	putCalls int
}

func (r *hsMessageRepo) GetBetween(context.Context, types.JID, types.JID, *time.Time, *time.Time, int) ([]*ports.MessageRecord, error) {
	return nil, nil
}
func (r *hsMessageRepo) Put(context.Context, types.JID, types.JID, []*ports.MessageRecord) error {
	r.putCalls++
	return r.putErr
}
func (r *hsMessageRepo) DeleteAll(context.Context, types.JID) error                  { return nil }
func (r *hsMessageRepo) DeleteAllInChat(context.Context, types.JID, types.JID) error { return nil }

type hsPushNameRepo struct{}

func (r *hsPushNameRepo) Get(context.Context, types.JID) (map[types.JID]string, error) {
	return nil, nil
}
func (r *hsPushNameRepo) Put(context.Context, types.JID, []ports.PushNameRecord) error { return nil }
func (r *hsPushNameRepo) DeleteAll(context.Context, types.JID) error                   { return nil }

func buildHistorySyncEvent(chatJID types.JID, syncType waHistorySync.HistorySync_HistorySyncType) *events.HistorySync {
	id := chatJID.String()
	ts := uint64(time.Now().Add(-time.Minute).Unix())
	return &events.HistorySync{
		Data: &waHistorySync.HistorySync{
			SyncType: &syncType,
			Conversations: []*waHistorySync.Conversation{
				{
					ID:               &id,
					LastMsgTimestamp: &ts,
					Messages: []*waHistorySync.HistorySyncMsg{
						{Message: &waWeb.WebMessageInfo{}},
					},
				},
			},
		},
	}
}

func parserWithTimestamp(ts time.Time) func(types.JID, *waWeb.WebMessageInfo) (*events.Message, error) {
	return func(chatJID types.JID, _ *waWeb.WebMessageInfo) (*events.Message, error) {
		return &events.Message{
			Info: types.MessageInfo{
				MessageSource: types.MessageSource{
					Chat:     chatJID,
					Sender:   types.NewJID("sender", types.DefaultUserServer),
					IsFromMe: false,
					IsGroup:  chatJID.Server == types.GroupServer,
				},
				ID:        "msg-1",
				PushName:  "Alice",
				Timestamp: ts,
			},
			Message: &waE2E.Message{Conversation: proto.String("hello")},
		}, nil
	}
}

func TestProcessHistorySyncFailureAccounting(t *testing.T) {
	chat := types.NewJID("chat", types.DefaultUserServer)
	device := types.NewJID("self", types.DefaultUserServer)
	convoRepo := &hsConversationRepo{}
	msgRepo := &hsMessageRepo{putErr: context.DeadlineExceeded}
	syncType := waHistorySync.HistorySync_INITIAL_BOOTSTRAP
	evt := buildHistorySyncEvent(chat, syncType)
	_, err := ProcessHistorySync(context.Background(), evt, HistorySyncDeps{
		DeviceJID:        device,
		PushNames:        map[types.JID]string{},
		ParseWebMessage:  parserWithTimestamp(time.Now().UTC()),
		ConversationRepo: convoRepo,
		MessageRepo:      msgRepo,
		PushNameRepo:     &hsPushNameRepo{},
	})
	if err == nil {
		t.Fatal("expected failure accounting error")
	}
	if !strings.Contains(err.Error(), "failed to save") {
		t.Fatalf("expected failure accounting message, got %q", err.Error())
	}
	if convoRepo.putCalls != 1 || msgRepo.putCalls != 1 {
		t.Fatalf("expected conversation/message writes, got convo=%d msg=%d", convoRepo.putCalls, msgRepo.putCalls)
	}
}

func TestProcessHistorySyncOnDemandResolvesRequest(t *testing.T) {
	chat := types.NewJID("chat", types.DefaultUserServer)
	device := types.NewJID("self", types.DefaultUserServer)
	convoRepo := &hsConversationRepo{}
	msgRepo := &hsMessageRepo{}
	syncType := waHistorySync.HistorySync_ON_DEMAND
	evt := buildHistorySyncEvent(chat, syncType)

	reg := NewHistoryRequestRegistry()
	defer reg.Close()
	done := make(chan RequestInfo, 1)
	reg.Register(chat, func(info RequestInfo) {
		done <- info
	})

	_, err := ProcessHistorySync(context.Background(), evt, HistorySyncDeps{
		DeviceJID:        device,
		PushNames:        map[types.JID]string{},
		ParseWebMessage:  parserWithTimestamp(time.Now().UTC().Add(-2 * time.Minute)),
		ConversationRepo: convoRepo,
		MessageRepo:      msgRepo,
		PushNameRepo:     &hsPushNameRepo{},
		RequestRegistry:  reg,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	select {
	case info := <-done:
		if info == nil || info.JID() == nil || info.JID().String() != chat.String() {
			t.Fatalf("unexpected on-demand info: %#v", info)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("expected on-demand resolution callback")
	}
}
