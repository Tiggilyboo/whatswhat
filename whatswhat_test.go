package main

import (
	"strings"
	"testing"

	"github.com/tiggilyboo/whatswhat/internal/logging"
	"github.com/tiggilyboo/whatswhat/view"
	waSyncAction "go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

func TestHandleCommonEventsDispatchesContactUpdates(t *testing.T) {
	jid := types.NewJID("contact-1", types.DefaultUserServer)
	firstName := "Alice"
	fullName := "Alice Doe"

	app := &WhatsWhatApp{
		contacts: map[types.JID]types.ContactInfo{
			jid: {FirstName: "Old", FullName: "Old Name"},
		},
	}

	app.handleCommonEvents(&events.Contact{
		JID: jid,
		Action: &waSyncAction.ContactAction{
			FirstName: &firstName,
			FullName:  &fullName,
		},
	})

	updated, ok := app.contacts[jid]
	if !ok {
		t.Fatalf("expected contact %v to exist after update", jid)
	}
	if updated.FirstName != firstName {
		t.Fatalf("expected first name %q, got %q", firstName, updated.FirstName)
	}
	if updated.FullName != fullName {
		t.Fatalf("expected full name %q, got %q", fullName, updated.FullName)
	}
}

func TestHandleCommonEventsClientOutdatedQueuesErrorView(t *testing.T) {
	app := &WhatsWhatApp{
		viewChan: make(chan view.UiMessage, 1),
	}

	app.handleCommonEvents(&events.ClientOutdated{})

	select {
	case msg := <-app.viewChan:
		if msg.Identifier != view.ErrorView {
			t.Fatalf("expected %v, got %v", view.ErrorView, msg.Identifier)
		}

		err, ok := msg.Payload.(error)
		if !ok {
			t.Fatalf("expected error payload, got %T", msg.Payload)
		}
		if err.Error() != logging.ClientOutdatedMessage() {
			t.Fatalf("expected %q, got %q", logging.ClientOutdatedMessage(), err.Error())
		}
	default:
		t.Fatal("expected queued UI message")
	}
}

func TestHandleCommonEventsConnectFailureQueuesFormattedError(t *testing.T) {
	app := &WhatsWhatApp{
		viewChan: make(chan view.UiMessage, 1),
	}

	event := &events.ConnectFailure{
		Reason:  events.ConnectFailureUnknownLogout,
		Message: "backend unavailable",
	}
	app.handleCommonEvents(event)

	select {
	case msg := <-app.viewChan:
		if msg.Identifier != view.ErrorView {
			t.Fatalf("expected %v, got %v", view.ErrorView, msg.Identifier)
		}

		err, ok := msg.Payload.(error)
		if !ok {
			t.Fatalf("expected error payload, got %T", msg.Payload)
		}

		want := logging.FormatConnectFailure(int(event.Reason), event.Reason.String(), event.Message)
		if err.Error() != want {
			t.Fatalf("expected %q, got %q", want, err.Error())
		}
	default:
		t.Fatal("expected queued UI message")
	}
}

func TestHandleCommonEventsConnectFailureClientOutdatedUsesProtocolCopy(t *testing.T) {
	app := &WhatsWhatApp{
		viewChan: make(chan view.UiMessage, 1),
	}

	app.handleCommonEvents(&events.ConnectFailure{
		Reason:  events.ConnectFailureClientOutdated,
		Message: "405",
	})

	select {
	case msg := <-app.viewChan:
		if msg.Identifier != view.ErrorView {
			t.Fatalf("expected %v, got %v", view.ErrorView, msg.Identifier)
		}

		err, ok := msg.Payload.(error)
		if !ok {
			t.Fatalf("expected error payload, got %T", msg.Payload)
		}
		if !strings.Contains(err.Error(), logging.ClientOutdatedMessage()) {
			t.Fatalf("expected outdated message %q in %q", logging.ClientOutdatedMessage(), err.Error())
		}
	default:
		t.Fatal("expected queued UI message")
	}
}
