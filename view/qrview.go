package view

import (
	"fmt"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/skip2/go-qrcode"
	"github.com/tiggilyboo/whatswhat/internal/logging"
	"github.com/tiggilyboo/whatswhat/internal/ports"
)

type QrUiView struct {
	*gtk.ScrolledWindow
	parent      UiParent
	view        *gtk.Box
	qrImage     *gtk.Picture
	qrChan      <-chan ports.QRItem
	description *gtk.Label
	refresh     *gtk.Button

	lifecycle *Lifecycle
}

func NewQrUiView(parent UiParent) *QrUiView {
	v := QrUiView{
		lifecycle: NewLifecycle(),
		parent:    parent,
	}
	v.qrImage = gtk.NewPicture()
	v.qrImage.SetCanShrink(false)
	v.qrImage.SetContentFit(gtk.ContentFitContain)
	v.qrImage.SetSizeRequest(320, 320)
	v.qrImage.SetHAlign(gtk.AlignCenter)
	v.qrImage.SetVAlign(gtk.AlignStart)
	v.view = gtk.NewBox(gtk.OrientationVertical, 5)
	v.view.Append(v.qrImage)

	v.description = gtk.NewLabel("Loading...")
	v.description.SetVExpand(true)
	v.description.SetVExpand(true)
	v.view.Append(v.description)

	v.refresh = gtk.NewButtonFromIconName("update-symbolic")
	v.refresh.ConnectClicked(func() {
		v.RefreshQrCode()
	})
	v.view.Append(v.refresh)

	viewport := gtk.NewViewport(nil, nil)
	viewport.SetScrollToFocus(true)
	viewport.SetChild(v.view)

	v.ScrolledWindow = gtk.NewScrolledWindow()
	v.ScrolledWindow.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	v.ScrolledWindow.SetChild(viewport)
	v.ScrolledWindow.SetPropagateNaturalHeight(true)

	return &v
}

func (qr *QrUiView) Title() string {
	return "WhatsWhat - Login"
}

func (m *QrUiView) Done() <-chan struct{} {
	return m.lifecycle.Done()
}

func (m *QrUiView) Close() {
	m.lifecycle.Close()
}

func (qr *QrUiView) ShowError(err error) {
	qr.parent.GetUIExecutor().Post(func() {
		qr.description.SetLabel(err.Error())
		qr.refresh.SetVisible(true)
	})
}

func (qr *QrUiView) RefreshQrCode() {
	qr.parent.QueueMessage(QrView, nil)
}

func (qr *QrUiView) Update(msg *UiMessage) (Response, error) {
	client := qr.parent.GetSessionPort()
	if client == nil {
		return ResponsePushView, fmt.Errorf("WhatsApp client not initialized")
	}

	if client.IsLoggedIn() {
		qr.description.SetLabel("Already logged in.")
		qr.refresh.SetVisible(false)
		qr.Close()
		return msg.Intent, nil
	}

	var code *string
	if msg.Payload != nil {
		codeStr, ok := msg.Payload.(string)
		if !ok {
			return ResponsePushView, fmt.Errorf("unexpected QR payload type %T", msg.Payload)
		}
		code = &codeStr
	}

	if code != nil {
		logInfo("qr event: code")

		// Update the label
		qr.description.SetLabel("Scan the WhatsApp QR code on your phone to login")
		qr.refresh.SetVisible(false)

	} else {

		// Set up QR view
		qr.description.SetLabel("Loading QR code...")
		qr.refresh.SetVisible(true)

		qr.lifecycle.Reset()

		var err error
		qr.qrChan, err = qr.parent.GetQRPort().GetQRChannel(qr.lifecycle.Context())
		if err != nil {
			return ResponsePushView, err
		}

		if err = client.Connect(); err != nil {
			return ResponsePushView, err
		}

		// Consume any new QR messages in another routine
		// This routine will automatically exit when the context has been cancelled
		go qr.consumeQrMessages()
	}

	if code == nil {
		logDebug("Empty code, load icon to show loading...")
		qr.qrImage.SetPaintable(nil)
	} else {
		logDebug("Encoding qrcode bytes...")
		var qrCodeBytes []byte
		qrCodeBytes, err := qrcode.Encode(*code, qrcode.Medium, 512)
		if err != nil {
			return ResponsePushView, err
		}

		logDebug("Making texture from QR code PNG bytes")
		qrCodeGlibBytes := glib.NewBytes(qrCodeBytes)
		texture, err := gdk.NewTextureFromBytes(qrCodeGlibBytes)
		if err != nil {
			return ResponsePushView, err
		}
		logInfof("qr texture size: %dx%d", texture.Width(), texture.Height())
		qr.qrImage.SetPaintable(texture)
	}
	qr.view.SetVisible(true)
	qr.SetVisible(true)
	qr.qrImage.SetVisible(true)

	return msg.Intent, nil
}

func (qr *QrUiView) success() {
	qr.refresh.SetVisible(false)
	qr.qrImage.SetVisible(false)
	qr.description.SetLabel("Success! Loading...")

	qr.parent.QueueMessage(ChatListView, nil)
}

func (qr *QrUiView) consumeQrMessages() {
	for {
		select {
		case <-qr.lifecycle.Done():
			return

		case evt, ok := <-qr.qrChan:
			if !ok {
				// channel closed, exit
				logDebug("QR channel closed, exiting")
				return
			}
			logDebug("QR channel received: ", evt)

			if evt.Error != nil {
				logInfof("qr event error: %v", evt.Error)
				qr.parent.GetUIExecutor().Post(func() {
					qr.parent.QueueMessage(ErrorView, evt.Error)
				})
				break
			}
			switch evt.Event {
			case "code":
				logInfo("qr channel event: code")
				code := evt.Code
				qr.parent.GetUIExecutor().Post(func() {
					_, err := qr.Update(&UiMessage{
						Identifier: QrView,
						Payload:    code,
					})
					if err != nil {
						qr.parent.QueueMessage(ErrorView, err)
					}
				})
			case "success":
				logInfo("qr channel event: success")
				qr.parent.GetUIExecutor().Post(qr.success)
			case "err-client-outdated":
				logInfo("qr channel event: err-client-outdated")
				outdated := fmt.Errorf("%s", logging.ClientOutdatedMessage())
				qr.parent.GetUIExecutor().Post(func() {
					qr.parent.QueueMessage(ErrorView, outdated)
				})
			default:
				logDebug("Login event: ", evt.Event)
			}
		}
	}
}
