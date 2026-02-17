package view

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tiggilyboo/whatswhat/internal/logging"
	"github.com/tiggilyboo/whatswhat/internal/ports"
	"github.com/tiggilyboo/whatswhat/view/models"
	"go.mau.fi/whatsmeow/types"
)

type qrTestParent struct {
	uiExec  UIExecutor
	queued  chan UiMessage
	msgPort ports.MessagingPort
}

func (p *qrTestParent) QueueMessage(id Message, payload interface{}) {
	p.queued <- UiMessage{Identifier: id, Payload: payload, Intent: ResponsePushView}
}

func (p *qrTestParent) QueueMessageWithIntent(id Message, payload interface{}, intent Response) {
	p.queued <- UiMessage{Identifier: id, Payload: payload, Intent: intent}
}

func (p *qrTestParent) GetUIExecutor() UIExecutor                   { return p.uiExec }
func (p *qrTestParent) GetSessionPort() ports.SessionPort           { return nil }
func (p *qrTestParent) GetContactsPort() ports.ContactsPort         { return nil }
func (p *qrTestParent) GetProfilePort() ports.ProfilePort           { return nil }
func (p *qrTestParent) GetQRPort() ports.QRPort                     { return nil }
func (p *qrTestParent) GetMessagingPort() ports.MessagingPort       { return p.msgPort }
func (p *qrTestParent) GetConversationRepo() ports.ConversationRepo { return nil }
func (p *qrTestParent) GetMessageRepo() ports.MessageRepo           { return nil }
func (p *qrTestParent) GetPushNameRepo() ports.PushNameRepo         { return nil }
func (p *qrTestParent) PersistOutgoingMessage(context.Context, *models.MessageModel) error {
	return nil
}
func (p *qrTestParent) GetDeviceJID() *types.JID                                         { return nil }
func (p *qrTestParent) GetSelfPushName() string                                          { return "" }
func (p *qrTestParent) GetWindowSize() (int, int)                                        { return 0, 0 }
func (p *qrTestParent) RequestHistory(types.JID, int, context.Context, chan RequestInfo) {}

func TestConsumeQrMessagesRoutesClientOutdatedToErrorView(t *testing.T) {
	parent := &qrTestParent{
		uiExec: NewSyncUIExecutor(),
		queued: make(chan UiMessage, 1),
	}

	qrChan := make(chan ports.QRItem, 1)
	qrChan <- ports.QRItem{Event: "err-client-outdated"}
	close(qrChan)

	qr := &QrUiView{
		parent:    parent,
		lifecycle: NewLifecycle(),
		qrChan:    qrChan,
	}

	go qr.consumeQrMessages()

	select {
	case got := <-parent.queued:
		if got.Identifier != ErrorView {
			t.Fatalf("expected %v, got %v", ErrorView, got.Identifier)
		}
		err, ok := got.Payload.(error)
		if !ok {
			t.Fatalf("expected error payload, got %T", got.Payload)
		}
		if err.Error() != logging.ClientOutdatedMessage() {
			t.Fatalf("expected %q, got %q", logging.ClientOutdatedMessage(), err.Error())
		}
	case <-time.After(250 * time.Millisecond):
		t.Fatal("timed out waiting for queued error message")
	}
}

func TestConsumeQrMessagesRoutesEventErrorToErrorView(t *testing.T) {
	parent := &qrTestParent{
		uiExec: NewSyncUIExecutor(),
		queued: make(chan UiMessage, 1),
	}

	wantErr := errors.New("qr channel failed")
	qrChan := make(chan ports.QRItem, 1)
	qrChan <- ports.QRItem{Error: wantErr}
	close(qrChan)

	qr := &QrUiView{
		parent:    parent,
		lifecycle: NewLifecycle(),
		qrChan:    qrChan,
	}

	go qr.consumeQrMessages()

	select {
	case got := <-parent.queued:
		if got.Identifier != ErrorView {
			t.Fatalf("expected %v, got %v", ErrorView, got.Identifier)
		}
		err, ok := got.Payload.(error)
		if !ok {
			t.Fatalf("expected error payload, got %T", got.Payload)
		}
		if !errors.Is(err, wantErr) {
			t.Fatalf("expected %v, got %v", wantErr, err)
		}
	case <-time.After(250 * time.Millisecond):
		t.Fatal("timed out waiting for queued error message")
	}
}
