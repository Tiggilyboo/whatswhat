package app

import (
	"context"
	"fmt"
	"time"

	"github.com/tiggilyboo/whatswhat/internal/logging"
	"github.com/tiggilyboo/whatswhat/internal/ports"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

type UIState interface {
	IsChatListVisible() bool
	IsChatVisibleFor(types.JID) bool
}

type UIActions interface {
	ShowError(error)
	ShowProtocolError(string)
	NavigateToQR()
	RefreshChatList()
	ReplaceWithChatList()
	SetReconnectVisible(bool)
	SetProfileVisible(bool)
	ClearHistory()
}

type Controller struct {
	conversationRepo ports.ConversationRepo
}

type SessionState struct {
	Connected bool
	Contacts  map[types.JID]types.ContactInfo
	PushNames map[types.JID]string
}

func NewController(conversationRepo ports.ConversationRepo) *Controller {
	return &Controller{
		conversationRepo: conversationRepo,
	}
}

func (c *Controller) HandleClientOutdated(ui UIActions) {
	if ui == nil {
		return
	}
	ui.ShowProtocolError(logging.ClientOutdatedMessage())
}

func (c *Controller) HandleConnectFailure(evt *events.ConnectFailure, ui UIActions) {
	if evt == nil || ui == nil {
		return
	}
	if evt.Reason == events.ConnectFailureClientOutdated {
		ui.ShowProtocolError(logging.ClientOutdatedMessage())
		return
	}
	msg := logging.FormatConnectFailure(int(evt.Reason), evt.Reason.String(), evt.Message)
	ui.ShowError(fmt.Errorf("%s", msg))
}

func (c *Controller) HandleLoggedOut(evt *events.LoggedOut, ui UIActions) {
	if evt == nil || ui == nil {
		return
	}
	ui.ClearHistory()
	ui.SetProfileVisible(false)
	if evt.Reason.IsLoggedOut() {
		ui.SetReconnectVisible(false)
		ui.NavigateToQR()
		return
	}
	ui.SetReconnectVisible(true)
}

func (c *Controller) HandleDeleteChat(ctx context.Context, evt *events.DeleteChat, connected bool, deviceJID *types.JID, ui UIActions, uiState UIState) error {
	if evt == nil || !connected {
		return nil
	}
	if deviceJID == nil {
		return fmt.Errorf("device JID unavailable")
	}
	if c.conversationRepo == nil {
		return fmt.Errorf("conversation repository unavailable")
	}
	if err := c.conversationRepo.Delete(ctx, *deviceJID, evt.JID); err != nil {
		return err
	}
	if ui == nil || uiState == nil {
		return nil
	}
	if uiState.IsChatListVisible() {
		ui.RefreshChatList()
		return nil
	}
	if uiState.IsChatVisibleFor(evt.JID) {
		ui.ReplaceWithChatList()
	}
	return nil
}

func (c *Controller) HandleConnectedState(ctx context.Context, connected bool, isLoggedIn bool, state *SessionState, ui UIActions, loadContacts func(context.Context) (map[types.JID]types.ContactInfo, error), loadPushNames func(context.Context) (map[types.JID]string, error)) error {
	if state == nil || ui == nil {
		return nil
	}
	state.Connected = connected
	ui.SetReconnectVisible(!connected)

	if !isLoggedIn {
		state.Contacts = nil
		state.PushNames = nil
		ui.SetProfileVisible(false)
		return nil
	}

	contactsCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	contacts, err := loadContacts(contactsCtx)
	if err != nil {
		return err
	}
	state.Contacts = contacts

	pushNames, err := loadPushNames(contactsCtx)
	if err != nil {
		state.PushNames = map[types.JID]string{}
	} else {
		state.PushNames = pushNames
	}

	ui.SetProfileVisible(true)
	return nil
}

func (c *Controller) HandleContactEvent(evt *events.Contact, contacts map[types.JID]types.ContactInfo) map[types.JID]types.ContactInfo {
	if evt == nil || evt.Action == nil {
		return contacts
	}
	if contacts == nil {
		contacts = make(map[types.JID]types.ContactInfo)
	}
	contact := contacts[evt.JID]
	if evt.Action.FirstName != nil {
		contact.FirstName = evt.Action.GetFirstName()
	}
	if evt.Action.FullName != nil {
		contact.FullName = evt.Action.GetFullName()
	}
	contacts[evt.JID] = contact
	return contacts
}
