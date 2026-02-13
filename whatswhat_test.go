package main

import (
	"testing"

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
