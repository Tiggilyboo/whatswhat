package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/tiggilyboo/whatswhat/internal/logging"
	"github.com/tiggilyboo/whatswhat/internal/ports"
	waSyncAction "go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

type fakeUIActions struct {
	lastErr          error
	lastProtocol     string
	navigatedToQR    bool
	refreshedChat    bool
	replacedChatList bool
	reconnectVisible *bool
	profileVisible   *bool
	historyCleared   bool
}

func (f *fakeUIActions) ShowError(err error)          { f.lastErr = err }
func (f *fakeUIActions) ShowProtocolError(msg string) { f.lastProtocol = msg }
func (f *fakeUIActions) NavigateToQR()                { f.navigatedToQR = true }
func (f *fakeUIActions) RefreshChatList()             { f.refreshedChat = true }
func (f *fakeUIActions) ReplaceWithChatList()         { f.replacedChatList = true }
func (f *fakeUIActions) SetReconnectVisible(v bool)   { f.reconnectVisible = &v }
func (f *fakeUIActions) SetProfileVisible(v bool)     { f.profileVisible = &v }
func (f *fakeUIActions) ClearHistory()                { f.historyCleared = true }
func (f *fakeUIActions) reconnectEquals(v bool) bool {
	return f.reconnectVisible != nil && *f.reconnectVisible == v
}
func (f *fakeUIActions) profileVisibleEquals(v bool) bool {
	return f.profileVisible != nil && *f.profileVisible == v
}

type fakeUIState struct {
	chatListVisible bool
	activeChat      *types.JID
}

func (f *fakeUIState) IsChatListVisible() bool { return f.chatListVisible }
func (f *fakeUIState) IsChatVisibleFor(jid types.JID) bool {
	return f.activeChat != nil && f.activeChat.String() == jid.String()
}

type fakeConversationRepo struct {
	deleteErr    error
	deletedJID   *types.JID
	deletedDevID *types.JID
}

func (f *fakeConversationRepo) GetRecent(context.Context, types.JID, int, bool) ([]*ports.ConversationRecord, error) {
	return nil, nil
}
func (f *fakeConversationRepo) Get(context.Context, types.JID, types.JID) (*ports.ConversationRecord, error) {
	return nil, nil
}
func (f *fakeConversationRepo) Put(context.Context, types.JID, *ports.ConversationRecord) error {
	return nil
}
func (f *fakeConversationRepo) Delete(_ context.Context, d types.JID, c types.JID) error {
	f.deletedDevID = &d
	f.deletedJID = &c
	return f.deleteErr
}
func (f *fakeConversationRepo) DeleteAll(context.Context, types.JID) error { return nil }
func (f *fakeConversationRepo) UpdateLastMessageTimestamp(context.Context, types.JID, types.JID) error {
	return nil
}

func TestControllerHandleConnectFailureClientOutdated(t *testing.T) {
	c := NewController(nil)
	ui := &fakeUIActions{}
	c.HandleConnectFailure(&events.ConnectFailure{Reason: events.ConnectFailureClientOutdated}, ui)
	if ui.lastProtocol != logging.ClientOutdatedMessage() {
		t.Fatalf("expected protocol error %q, got %q", logging.ClientOutdatedMessage(), ui.lastProtocol)
	}
	if ui.lastErr != nil {
		t.Fatalf("did not expect generic error, got %v", ui.lastErr)
	}
}

func TestControllerHandleConnectFailureGeneric(t *testing.T) {
	c := NewController(nil)
	ui := &fakeUIActions{}
	c.HandleConnectFailure(&events.ConnectFailure{Reason: events.ConnectFailureUnknownLogout, Message: "backend unavailable"}, ui)
	if ui.lastErr == nil {
		t.Fatal("expected generic error")
	}
	if !strings.Contains(ui.lastErr.Error(), "backend unavailable") {
		t.Fatalf("expected formatted connect failure to include message, got %q", ui.lastErr.Error())
	}
}

func TestControllerHandleLoggedOutTerminal(t *testing.T) {
	c := NewController(nil)
	ui := &fakeUIActions{}
	c.HandleLoggedOut(&events.LoggedOut{Reason: events.ConnectFailureLoggedOut}, ui)
	if !ui.historyCleared {
		t.Fatal("expected history cleared")
	}
	if !ui.profileVisibleEquals(false) {
		t.Fatal("expected profile hidden")
	}
	if !ui.reconnectEquals(false) {
		t.Fatal("expected reconnect hidden")
	}
	if !ui.navigatedToQR {
		t.Fatal("expected QR navigation")
	}
}

func TestControllerHandleLoggedOutRecoverable(t *testing.T) {
	c := NewController(nil)
	ui := &fakeUIActions{}
	c.HandleLoggedOut(&events.LoggedOut{Reason: events.ConnectFailureTempBanned}, ui)
	if !ui.reconnectEquals(true) {
		t.Fatal("expected reconnect visible")
	}
	if ui.navigatedToQR {
		t.Fatal("did not expect QR navigation")
	}
}

func TestControllerHandleDeleteChatRoutesFromChatList(t *testing.T) {
	repo := &fakeConversationRepo{}
	c := NewController(repo)
	ui := &fakeUIActions{}
	state := &fakeUIState{chatListVisible: true}
	device := types.NewJID("self", types.DefaultUserServer)
	chat := types.NewJID("chat", types.DefaultUserServer)
	err := c.HandleDeleteChat(context.Background(), &events.DeleteChat{JID: chat}, true, &device, ui, state)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if repo.deletedJID == nil || repo.deletedJID.String() != chat.String() {
		t.Fatal("expected delete on target chat")
	}
	if !ui.refreshedChat {
		t.Fatal("expected chat list refresh")
	}
}

func TestControllerHandleDeleteChatRoutesFromActiveChat(t *testing.T) {
	repo := &fakeConversationRepo{}
	c := NewController(repo)
	ui := &fakeUIActions{}
	chat := types.NewJID("chat", types.DefaultUserServer)
	state := &fakeUIState{activeChat: &chat}
	device := types.NewJID("self", types.DefaultUserServer)
	err := c.HandleDeleteChat(context.Background(), &events.DeleteChat{JID: chat}, true, &device, ui, state)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ui.replacedChatList {
		t.Fatal("expected replace with chat list")
	}
}

func TestControllerHandleDeleteChatRepoError(t *testing.T) {
	repo := &fakeConversationRepo{deleteErr: errors.New("db fail")}
	c := NewController(repo)
	ui := &fakeUIActions{}
	state := &fakeUIState{}
	device := types.NewJID("self", types.DefaultUserServer)
	chat := types.NewJID("chat", types.DefaultUserServer)
	err := c.HandleDeleteChat(context.Background(), &events.DeleteChat{JID: chat}, true, &device, ui, state)
	if err == nil {
		t.Fatal("expected repo error")
	}
}

func TestControllerHandleConnectedStateLoggedIn(t *testing.T) {
	c := NewController(nil)
	ui := &fakeUIActions{}
	state := &SessionState{}
	contactJID := types.NewJID("contact", types.DefaultUserServer)
	err := c.HandleConnectedState(context.Background(), true, true, state, ui,
		func(context.Context) (map[types.JID]types.ContactInfo, error) {
			return map[types.JID]types.ContactInfo{contactJID: {FirstName: "Alice"}}, nil
		},
		func(context.Context) (map[types.JID]string, error) {
			return map[types.JID]string{contactJID: "Alice"}, nil
		},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !state.Connected {
		t.Fatal("expected connected state")
	}
	if len(state.Contacts) != 1 || len(state.PushNames) != 1 {
		t.Fatal("expected loaded contacts and push names")
	}
	if !ui.profileVisibleEquals(true) {
		t.Fatal("expected profile visible")
	}
	if !ui.reconnectEquals(false) {
		t.Fatal("expected reconnect hidden")
	}
}

func TestControllerHandleConnectedStateLoggedOutClearsCaches(t *testing.T) {
	c := NewController(nil)
	ui := &fakeUIActions{}
	state := &SessionState{
		Connected: true,
		Contacts:  map[types.JID]types.ContactInfo{types.NewJID("x", types.DefaultUserServer): {}},
		PushNames: map[types.JID]string{types.NewJID("x", types.DefaultUserServer): "x"},
	}
	err := c.HandleConnectedState(context.Background(), false, false, state, ui,
		func(context.Context) (map[types.JID]types.ContactInfo, error) {
			return nil, nil
		},
		func(context.Context) (map[types.JID]string, error) {
			return nil, nil
		},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if state.Connected {
		t.Fatal("expected disconnected state")
	}
	if state.Contacts != nil || state.PushNames != nil {
		t.Fatal("expected caches cleared")
	}
	if !ui.profileVisibleEquals(false) {
		t.Fatal("expected profile hidden")
	}
	if !ui.reconnectEquals(true) {
		t.Fatal("expected reconnect visible while disconnected")
	}
}

func TestControllerHandleContactEventMergesFields(t *testing.T) {
	c := NewController(nil)
	jid := types.NewJID("contact-1", types.DefaultUserServer)
	firstName := "Alice"
	fullName := "Alice Doe"
	contacts := map[types.JID]types.ContactInfo{
		jid: {FirstName: "Old", FullName: "Old Name"},
	}
	next := c.HandleContactEvent(&events.Contact{
		JID: jid,
		Action: &waSyncAction.ContactAction{
			FirstName: &firstName,
			FullName:  &fullName,
		},
	}, contacts)
	got := next[jid]
	if got.FirstName != firstName || got.FullName != fullName {
		t.Fatalf("expected merged contact update, got %#v", got)
	}
}
