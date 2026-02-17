package view

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
	"github.com/tiggilyboo/whatswhat/view/models"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

type statusRowUi struct {
	*gtk.ListBoxRow
	parent    UiParent
	ui        *gtk.Box
	spinner   *gtk.Spinner
	button    *gtk.Button
	status    *gtk.Label
	feedback  chan interface{}
	lifecycle *Lifecycle
}

func NewStatusRowUi(parent UiParent, buttonLabel string, initialStatus string) *statusRowUi {
	ui := gtk.NewBox(gtk.OrientationVertical, 0)

	rowUi := statusRowUi{
		ListBoxRow: gtk.NewListBoxRow(),
		parent:     parent,
		spinner:    gtk.NewSpinner(),
		button:     gtk.NewButtonWithLabel(buttonLabel),
		status:     gtk.NewLabel(initialStatus),
		feedback:   make(chan interface{}),
		lifecycle:  NewLifecycle(),
	}
	rowUi.SetVisible(false)

	rowUi.spinner.SetVisible(false)
	rowUi.spinner.SetHAlign(gtk.AlignCenter)
	rowUi.spinner.SetVAlign(gtk.AlignCenter)

	rowUi.status.SetVisible(false)
	rowUi.status.SetHAlign(gtk.AlignCenter)
	rowUi.status.SetVAlign(gtk.AlignCenter)

	rowUi.button.SetVisible(false)

	ui.SetHExpand(true)
	ui.SetVExpand(true)
	ui.Append(rowUi.status)
	ui.Append(rowUi.spinner)
	ui.Append(rowUi.button)

	rowUi.ListBoxRow.SetChild(ui)

	go rowUi.consumeFeedback()

	return &rowUi
}

func (sr *statusRowUi) SetLoading(status string) {
	sr.parent.GetUIExecutor().Post(func() {
		sr.SetVisible(true)
		sr.button.SetVisible(false)
		sr.spinner.SetVisible(true)
		sr.status.SetLabel(status)
		sr.status.SetVisible(true)
	})
}

func (sr *statusRowUi) SetLoaded() {
	sr.parent.GetUIExecutor().Post(func() {
		sr.SetVisible(true)
		sr.button.SetVisible(true)
		sr.spinner.SetVisible(false)
		sr.status.SetVisible(false)
	})
}

func (sr *statusRowUi) SetStatus(status string) {
	sr.parent.GetUIExecutor().Post(func() {
		sr.SetVisible(true)
		sr.button.SetVisible(false)
		sr.spinner.SetVisible(false)
		sr.status.SetVisible(true)
		sr.status.SetLabel(status)
	})
}

func (sr *statusRowUi) consumeFeedback() {
	for feedback := range sr.feedback {
		switch v := feedback.(type) {
		case error:
			sr.SetStatus(v.Error())
		case string:
			sr.SetStatus(v)
		case nil:
			sr.SetLoaded()
		default:
			sr.SetStatus(fmt.Sprintf("Unhandled status: %v", v))
		}
	}
}

type messageRowUi struct {
	*gtk.ListBoxRow
	parent         UiParent
	message        *models.MessageModel
	ui             *gtk.Box
	uiTop          *gtk.Box
	uiBottom       *gtk.Box
	uiMedia        *gtk.Box
	uiMediaWidgets []gtk.Widgetter
	timestamp      *gtk.Label
	text           *gtk.Label
	sender         *gtk.Label
	loadedChan     chan int
	loaded         bool
	downloaded     bool
	lock           sync.RWMutex
}

func (mr *messageRowUi) Timestamp() time.Time {
	if mr.message == nil {
		return time.Time{}
	}
	return mr.message.Timestamp
}

func NewMessageRowUi(parent UiParent, message *models.MessageModel, loadedChan chan int) *messageRowUi {
	ui := gtk.NewBox(gtk.OrientationVertical, 0)
	uiTop := gtk.NewBox(gtk.OrientationHorizontal, 5)
	uiTop.SetMarginEnd(10)
	uiTop.SetMarginStart(10)
	uiTop.SetHExpand(true)

	uiMedia := gtk.NewBox(gtk.OrientationHorizontal, 5)
	uiMedia.SetHExpand(true)

	uiBottom := gtk.NewBox(gtk.OrientationHorizontal, 5)
	uiBottom.SetHExpand(true)

	ui.SetHExpand(true)
	ui.SetVExpand(true)
	ui.Append(uiTop)
	ui.Append(uiMedia)
	ui.Append(uiBottom)

	var senderText string
	if message.IsFromMe {
		senderText = "Me"
	} else if len(message.PushName) > 0 {
		senderText = message.PushName
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		pushNames := make(map[types.JID]string)
		if deviceJID := parent.GetDeviceJID(); deviceJID != nil {
			if dbPushNames, err := parent.GetPushNameRepo().Get(ctx, *deviceJID); err == nil {
				for jid, pn := range dbPushNames {
					pushNames[jid] = pn
				}
			}
		}
		if pushName, ok := pushNames[message.SenderJID]; ok {
			senderText = pushName
		}
		if len(senderText) == 0 {
			contacts, err := parent.GetContactsPort().GetAllContacts(ctx)
			if err != nil {
				if !message.IsGroup {
					senderText = message.SenderJID.User
				}
			} else {
				senderContact, ok := contacts[message.SenderJID.ToNonAD()]
				if !ok {
					senderText = message.SenderJID.User
				} else {
					senderText = senderContact.FullName
				}
			}
		}
	}
	senderMarkup := fmt.Sprintf("<a href=\"%d/%s\">%s</a>", ProfileView, message.SenderJID, senderText)
	sender := gtk.NewLabel(senderMarkup)
	sender.SetUseMarkup(true)
	sender.ConnectActivateLink(func(uri string) bool {
		parent.QueueMessage(ProfileView, message.SenderJID.ToNonAD())
		return true
	})
	sender.SetHAlign(gtk.AlignStart)
	sender.SetVAlign(gtk.AlignStart)
	sender.SetHExpand(true)
	uiTop.Append(sender)

	text := gtk.NewLabel("...")
	text.SetUseMarkup(true)
	text.SetHAlign(gtk.AlignStart)
	text.SetVAlign(gtk.AlignStart)
	text.SetHExpand(true)
	text.SetWrap(true)
	text.SetSelectable(true)
	text.SetWrapMode(pango.WrapWordChar)
	uiBottom.Append(text)

	var timestampLabel *gtk.Label
	if time.Now().Format(time.DateOnly) == message.Timestamp.Format(time.DateOnly) {
		timestampLabel = gtk.NewLabel(message.Timestamp.Format(time.TimeOnly))
	} else {
		timestampLabel = gtk.NewLabel(message.Timestamp.Format(time.DateTime))
	}
	timestampLabel.SetSensitive(false)
	timestampLabel.SetHAlign(gtk.AlignEnd)
	uiTop.Append(timestampLabel)

	msg := messageRowUi{
		ListBoxRow: gtk.NewListBoxRow(),
		parent:     parent,
		message:    message,
		text:       text,
		ui:         ui,
		uiTop:      uiTop,
		uiBottom:   uiBottom,
		uiMedia:    uiMedia,
		timestamp:  timestampLabel,
		sender:     sender,
		loadedChan: loadedChan,
	}
	msg.ListBoxRow.SetChild(ui)
	msg.ListBoxRow.SetSelectable(false)
	msg.ListBoxRow.ConnectRealize(msg.handleRowVisible)
	msg.ListBoxRow.SetHExpand(true)
	msg.ListBoxRow.SetVExpand(true)

	return &msg
}

func (mr *messageRowUi) handleError(err error) {
	if err == nil {
		return
	}
	mr.parent.QueueMessage(ErrorView, err)
}

func (mr *messageRowUi) handleRowVisible() {
	if mr.loaded {
		return
	}

	go mr.loadRowContent()
}

func (mr *messageRowUi) downloadMediaContent() ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	mediaBytes, err := mr.parent.GetMessagingPort().Download(ctx, mr.message.Media)
	if err != nil {
		logDebugf("Unable to get media: %s", err.Error())
		return nil, err
	}
	return mediaBytes, nil
}

func (mr *messageRowUi) populateMediaContent() {
	logDebugf("populateMediaContent: loaded %v, downloaded: %v, msgID: %s", mr.loaded, mr.downloaded, mr.message.ID)
	if !mr.loaded {
		return
	}
	if mr.downloaded {
		return
	}

	logDebugf("populateMediaContent: locking")
	var spinner *gtk.Spinner
	var label *gtk.Label
	mr.parent.GetUIExecutor().Post(func() {
		mr.lock.Lock()
		defer mr.lock.Unlock()
		logDebugf("populateMediaContent: locked")
		if mr.uiMediaWidgets != nil {
			for _, widget := range mr.uiMediaWidgets {
				mr.uiMedia.Remove(widget)
			}
		}
		spinner = gtk.NewSpinner()
		spinner.SetSpinning(true)
		label = gtk.NewLabel("Downloading...")
		mr.uiMediaWidgets = []gtk.Widgetter{label, spinner}
		mr.uiMedia.Append(label)
		mr.uiMedia.Append(spinner)
	})
	logDebugf("populateMediaContent: unlocked")

	mediaBytes, err := mr.downloadMediaContent()
	if err != nil {
		mr.parent.GetUIExecutor().Post(func() {
			label.SetLabel(fmt.Sprintf("Error downloading: %s", err))
			spinner.SetVisible(false)
		})
		return
	}

	mr.parent.GetUIExecutor().Post(func() {
		err = mr.updateMediaContent(mediaBytes)
		if err != nil {
			label.SetLabel(fmt.Sprintf("Error updating media: %s", err))
			return
		}
		mr.lock.Lock()
		mr.downloaded = true
		mr.lock.Unlock()
	})
	logDebugf("populateMediaContent: done, downloaded")
}

func (mr *messageRowUi) getScaledMediaDimensions(imageWidth, imageHeight int) (int, int) {
	windowW, _ := mr.parent.GetWindowSize()
	maxWidth := 420
	if windowW > 140 {
		candidate := windowW - 96
		if candidate < maxWidth {
			maxWidth = candidate
		}
	}
	if maxWidth < 240 {
		maxWidth = 240
	}

	if imageWidth <= 0 || imageHeight <= 0 {
		return maxWidth, maxWidth
	}
	// Keep a readable render target width; ContentFitContain preserves aspect ratio.
	scale := float64(maxWidth) / float64(imageWidth)
	scaledH := int(float64(imageHeight) * scale)
	if scaledH < 120 {
		scaledH = 120
	}
	if scaledH > 520 {
		scaledH = 520
	}
	return maxWidth, scaledH
}

func (mr *messageRowUi) updateMediaContent(mediaBytes []byte) error {
	mr.lock.Lock()
	defer mr.lock.Unlock()

	if mr.uiMediaWidgets != nil {
		logDebugf("Removing existing media widgets: %d\n", len(mr.uiMediaWidgets))
		for _, widget := range mr.uiMediaWidgets {
			if widget == nil {
				continue
			}
			mr.uiMedia.Remove(widget)
		}
	}
	mr.uiMediaWidgets = make([]gtk.Widgetter, 0)

	switch mr.message.MsgType {
	case models.MessageTypeImage:
		var mediaWidget gtk.Widgetter
		if mediaBytes != nil {
			logDebugf("Loading %d image bytes\n", len(mediaBytes))

			mediaGlibBytes := glib.NewBytes(mediaBytes)
			mediaTexture, err := gdk.NewTextureFromBytes(mediaGlibBytes)
			if err != nil {
				return err
			}
			imageW := mediaTexture.IntrinsicWidth()
			imageH := mediaTexture.IntrinsicHeight()
			w, h := mr.getScaledMediaDimensions(imageW, imageH)

			mediaPicture := gtk.NewPictureForPaintable(mediaTexture)
			mediaPicture.SetCanShrink(false)
			mediaPicture.SetContentFit(gtk.ContentFitContain)
			mediaPicture.SetSizeRequest(w, h)
			mediaPicture.SetHExpand(true)
			mediaPicture.SetHAlign(gtk.AlignStart)
			mediaPicture.SetVAlign(gtk.AlignStart)
			mediaWidget = mediaPicture
		} else {
			mediaContainer := gtk.NewBox(gtk.OrientationHorizontal, 5)
			fileInfo := mr.message.Media.GetMimetype()
			if mediaWithFileName, ok := mr.message.Media.(models.MediaMessageWithFileName); ok {
				fileInfo = mediaWithFileName.GetFileName()
			}
			mediaSize := mr.message.MediaSize()
			if mediaSize != nil {
				fileInfo += fmt.Sprintf("%s (%s)", fileInfo, *mediaSize)
			}

			documentLabel := gtk.NewLabel(fileInfo)
			mediaContainer.Append(documentLabel)
			mediaDownloadButton := gtk.NewButtonFromIconName("folder-download-symbolic")
			mediaDownloadButton.ConnectClicked(func() {
				go mr.populateMediaContent()
			})
			mediaContainer.Append(mediaDownloadButton)
			mediaWidget = mediaContainer
		}

		mr.uiMediaWidgets = []gtk.Widgetter{mediaWidget}
		mr.uiMedia.Append(mediaWidget)

	case models.MessageTypeVideo:
		logDebug("Video messages not implemented")
	case models.MessageTypeAudio:
		logDebug("Audio messages not implemented")
	case models.MessageTypeDocument:
		if mediaBytes != nil {
			logDebugf("Loading %d document bytes\n", len(mediaBytes))

			return nil
		}

		uiDocument := gtk.NewBox(gtk.OrientationHorizontal, 5)
		fileInfo := mr.message.Media.GetMimetype()
		if mediaWithFileName, ok := mr.message.Media.(models.MediaMessageWithFileName); ok {
			fileInfo = mediaWithFileName.GetFileName()
		}
		fileInfo += fmt.Sprintf("%s (%s)", fileInfo, *mr.message.MediaSize())

		documentLabel := gtk.NewLabel(fileInfo)
		uiDocument.Append(documentLabel)
		documentButton := gtk.NewButtonFromIconName("folder-download-symbolic")
		documentButton.ConnectClicked(func() {
			go mr.populateMediaContent()
		})
		uiDocument.Append(documentButton)

		mr.uiMediaWidgets = []gtk.Widgetter{uiDocument}
		mr.uiMedia.Append(uiDocument)
	}

	return nil
}

func (mr *messageRowUi) loadRowContent() {
	if mr == nil {
		return
	}
	if mr.loaded {
		return
	}
	if mr.downloaded {
		return
	}

	message := mr.message
	if message == nil {
		return
	}

	logDebugf("messageRowUi.loadRowContent")
	mr.parent.GetUIExecutor().Post(func() {
		if !mr.loaded && message.Media != nil {
			err := mr.updateMediaContent(nil)
			if err != nil {
				logDebugf("Unable to update media content UI: %s", err.Error())
			}
		}

		mr.lock.Lock()
		defer mr.lock.Unlock()

		if len(message.Message) > 0 {
			mr.text.SetMarkup(message.Message)
		}
		mr.loaded = true

		idx := mr.ListBoxRow.Index()
		mr.loadedChan <- idx
		logDebugf("messageRowUi.loadRowContent: Row %d Loaded", idx)
	})
}

type ChatUiView struct {
	*gtk.Box
	viewport            *gtk.Viewport
	scrolledUi          *gtk.ScrolledWindow
	parent              UiParent
	composeUi           *gtk.Box
	composeText         *gtk.Entry
	send                *gtk.Button
	messageList         *gtk.ListBox
	statusRow           *statusRowUi
	messageRows         []*messageRowUi
	chat                *models.ConversationModel
	messagePending      *messageRowUi
	customScrollMessage *messageRowUi
	customScrolled      bool
	closed              bool
	messageLoaded       chan int
	lock                sync.RWMutex
	lifecycle           *Lifecycle
	evtHandle           uint32
}

func NewChatView(parent UiParent) *ChatUiView {
	v := ChatUiView{
		lifecycle:     NewLifecycle(),
		parent:        parent,
		messageLoaded: make(chan int),
		closed:        true,
		lock:          sync.RWMutex{},
	}

	ui := gtk.NewBox(gtk.OrientationVertical, 5)
	v.Box = ui

	v.messageList = gtk.NewListBox()
	v.messageList.SetSelectionMode(gtk.SelectionNone)
	v.messageList.SetVExpand(true)
	v.messageList.SetHExpand(true)

	v.statusRow = NewStatusRowUi(parent, "Load more", "")
	v.statusRow.SetVisible(false)
	v.statusRow.button.ConnectClicked(func() {
		v.LoadOlderMessages(30)
	})

	v.messageList.Append(v.statusRow)

	v.viewport = gtk.NewViewport(nil, v.messageList.Adjustment())
	v.viewport.SetChild(v.messageList)
	v.viewport.SetScrollToFocus(true)

	v.scrolledUi = gtk.NewScrolledWindow()
	v.scrolledUi.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	v.scrolledUi.SetChild(v.viewport)
	v.scrolledUi.SetPropagateNaturalHeight(true)
	v.scrolledUi.ConnectEdgeOvershot(v.handleMessageListEdgeOvershot)
	v.Box.Append(v.scrolledUi)

	composeUi := gtk.NewBox(gtk.OrientationHorizontal, 0)
	v.composeUi = composeUi
	v.Box.Append(composeUi)

	v.composeText = gtk.NewEntry()
	v.composeText.SetHExpand(true)
	v.composeUi.Append(v.composeText)

	v.send = gtk.NewButtonWithLabel("Send")
	v.send.ConnectClicked(v.handleSendClicked)
	v.composeUi.Append(v.send)

	go v.consumeMessageLoadedChannel()

	return &v
}

func (ch *ChatUiView) newTaskWithTimeout(timeout time.Duration) {
	ch.lifecycle.ResetTimeout(timeout)
}

func (ch *ChatUiView) Title() string {
	if ch.chat != nil && len(ch.chat.Name) > 0 {
		return ch.chat.Name
	} else {
		return "Chat"
	}
}

func (ch *ChatUiView) Done() <-chan struct{} {
	return ch.lifecycle.Done()
}

func (ch *ChatUiView) ChatJID() types.JID {
	return ch.chat.ChatJID
}

func (ch *ChatUiView) Close() {
	logDebug("ChatUiView.Close: Started")
	ch.lock.Lock()
	defer ch.lock.Unlock()

	chat := ch.parent.GetSessionPort()
	if ch.evtHandle != 0 && chat != nil {
		chat.RemoveEventHandler(ch.evtHandle)
	}
	ch.lifecycle.Close()
	ch.statusRow.lifecycle.Close()
	ch.customScrolled = false
	ch.customScrollMessage = nil
	ch.closed = true
	logDebug("ChatUiView.Close: Done")
}

func (ch *ChatUiView) chatEventHandler(evt interface{}) {
	switch v := evt.(type) {
	case *events.Connected:
		logDebug("ChatUiView.chatEventHandler: Connected")
		ch.parent.QueueMessageWithIntent(ChatListView, nil, ResponseBackView)

	case *events.Disconnected:
		logDebug("ChatUiView.chatEventHandler: Disconnected")
		ch.parent.QueueMessageWithIntent(ChatListView, nil, ResponseBackView)

	case *events.LoggedOut:
		logDebug("ChatUiView.chatEventHandler: Logged out")
		ch.parent.QueueMessageWithIntent(ChatListView, nil, ResponseBackView)
	case *events.Message:
		logDebugf("ChatUiView got message: %v\n", v)
	}
}

func (ch *ChatUiView) handleScrollToMessage(rowIndex int) {
	logDebugf("handleScrollToMessage: %d\n", rowIndex)
	ch.lock.Lock()
	defer ch.lock.Unlock()

	if ch.messageRows == nil || len(ch.messageRows) == 0 {
		return
	}
	if rowIndex < 0 || rowIndex >= len(ch.messageRows) {
		return
	}

	var messageRow *messageRowUi
	if !ch.customScrolled {
		//logDebugf("Message loaded, scrolling to last row\n")
		messageRow = ch.messageRows[len(ch.messageRows)-1]
	} else {
		if ch.customScrollMessage == nil {
			return
		}

		//logDebugf("Message loaded, scrolling to row %v\n", ch.customScrollMessage)
		messageRow = ch.customScrollMessage
	}
	if messageRow == nil {
		return
	}
	ch.viewport.ScrollTo(messageRow, nil)
}

func (ch *ChatUiView) consumeMessageLoadedChannel() {
	for rowIndex := range ch.messageLoaded {
		idx := rowIndex
		ch.parent.GetUIExecutor().Post(func() {
			ch.handleScrollToMessage(idx)
		})
	}
}

func (ch *ChatUiView) chatLoadedMarkRead(chatJID types.JID, lastMessageTimestamp time.Time, read bool) {
	ctx, cancel := context.WithTimeout(ch.lifecycle.Context(), 3*time.Second)
	defer cancel()
	chat := ch.parent.GetMessagingPort()
	err := chat.MarkConversationRead(ctx, chatJID, lastMessageTimestamp, read)
	if err != nil {
		logDebugf("Unable to mark conversation read: %s", err)
		return
	}

	ch.lock.Lock()
	// Actually mark the chats 'read' on the UI
	for _, messageRow := range ch.messageRows {
		if messageRow != nil && messageRow.Timestamp().Before(lastMessageTimestamp) {
			messageRow.message.Unread = false
		}
	}
	ch.lock.Unlock()

	// Update the UI
	logDebug("chatLoadedMarkRead: complete, updating ChatView with ResponseIgnore")
	ch.parent.QueueMessageWithIntent(ChatView, ch.chat, ResponseIgnore)
}

func (ch *ChatUiView) Update(msg *UiMessage) (Response, error) {
	logDebugf("ChatUiView.Update: Invoked: %v", msg)

	client := ch.parent.GetSessionPort()
	if client == nil || !client.IsConnected() {
		return msg.Intent, nil
	}
	ch.newTaskWithTimeout(2 * time.Second)

	// Bind the event handler
	ch.lock.Lock()
	if ch.evtHandle != 0 {
		client.RemoveEventHandler(ch.evtHandle)
	}
	ch.evtHandle = client.AddEventHandler(ch.chatEventHandler)
	ch.lock.Unlock()

	var beforeTime time.Time

	switch t := msg.Payload.(type) {
	case *models.ConversationModel:
		ch.lock.Lock()
		ch.chat = t
		ch.composeText.SetText("")
		beforeTime = time.Now()
		ch.lock.Unlock()
		ch.ClearMessages(nil, nil)
		ch.closed = false

	case *models.MessageModel:
		if ch.chat != nil && ch.chat.ChatJID == t.ChatJID {
			if t.Timestamp.IsZero() {
				return ResponsePushView, fmt.Errorf("Invalid message timestamp in new message event")
			}

			ch.lock.Lock()
			defer ch.lock.Unlock()
			uiRow := NewMessageRowUi(ch.parent, t, ch.messageLoaded)

			if len(ch.messageRows) == 0 {
				ch.messageRows = append(ch.messageRows, uiRow)
				ch.messageList.Append(uiRow)
			} else if t.Timestamp.Before(ch.messageRows[0].Timestamp()) {
				// prepend
				ch.messageList.Prepend(uiRow)
				ch.messageRows = append([]*messageRowUi{uiRow}, ch.messageRows...)

			} else if t.Timestamp.After(ch.messageRows[len(ch.messageRows)-1].Timestamp()) {
				// append
				ch.messageList.Append(uiRow)
				ch.messageRows = append(ch.messageRows, uiRow)

			} else {
				// insert
				insertIdx := ch.binarySearchInsert(uiRow)
				insertIdx = len(ch.messageRows) - insertIdx
				newMessagesRows := make([]*messageRowUi, len(ch.messageRows)+1)
				newMessagesRows[insertIdx] = uiRow
				copy(newMessagesRows[0:insertIdx], ch.messageRows[0:insertIdx])
				copy(newMessagesRows[insertIdx+1:], ch.messageRows[insertIdx:])
				ch.messageRows = newMessagesRows
				ch.messageList.Insert(uiRow, insertIdx)
			}

			return msg.Intent, nil
		}
	case *time.Time:
		// Set the period to load FROM
		beforeTime = *t
	case nil:
		if msg.Intent == ResponseBackView {
			ch.Close()
			return msg.Intent, nil
		} else {
			// Don't do anything, remain in the same chat
			logDebugf("ChatUiView.Update: remaining in chat view with intent: %v\n", msg.Intent)
		}

	default:
		return ResponseReplaceView, fmt.Errorf("Unable to handle message payload: %s", t)
	}

	if !client.IsLoggedIn() || ch.closed {
		logDebug("ChatUiView.Update: is closed or logged out")
		ch.lifecycle.Close()
		return ResponseReplaceView, fmt.Errorf("Chat closed")
	}

	if !ch.closed {
		logDebugf("Loading initial chat messages in %s", ch.chat.Name)
		ch.statusRow.SetLoading("Loading messages...")
		// Fetch initial chat messages
		go func() {
			ch.parent.GetUIExecutor().Post(func() {
				ch.LoadMessages(nil, &beforeTime, 30)
			})
		}()
	}

	return msg.Intent, nil
}

func (ch *ChatUiView) ClearMessages(startTimestamp *time.Time, endTimestamp *time.Time) {
	ch.lock.Lock()
	defer ch.messageList.Insert(ch.statusRow, 0)
	defer ch.lock.Unlock()

	if startTimestamp == nil && endTimestamp == nil {
		ch.messageList.RemoveAll()
		ch.messageRows = make([]*messageRowUi, 0)
		return
	}

	var startIndex int
	var endIndex int
	for i, messageRow := range ch.messageRows {
		ts := messageRow.Timestamp()
		if startTimestamp != nil {
			if ts.Before(*startTimestamp) {
				// Keep iterating
				continue
			}
		}
		if i < startIndex {
			startIndex = i
		}
		if endTimestamp != nil {
			if ts.After(*endTimestamp) {
				// Chronological order, shouldn't occur after
				endIndex = i
				break
			}
		}
	}

	// Remove all ui elements for these rows
	for _, row := range ch.messageRows[startIndex:endIndex] {
		ch.messageList.Remove(row)
	}

	ch.messageRows = ch.messageRows[startIndex : endIndex+1]
}

func (ch *ChatUiView) binarySearchInsert(message *messageRowUi) int {
	ch.lock.RLock()
	defer ch.lock.RUnlock()

	low := 0
	high := len(ch.messageRows) - 1
	target := message.Timestamp()

	for low <= high {
		mid := (low + high) / 2
		if ch.messageRows[mid].Timestamp() == target {
			return mid
		} else if ch.messageRows[mid].Timestamp().Before(target) {
			low = mid + 1
		} else {
			high = mid - 1
		}
	}

	return low
}

func (ch *ChatUiView) LoadOlderMessages(limit int) {
	oldest, _ := ch.getMessageTimestampRange()
	go func() {
		ch.parent.GetUIExecutor().Post(func() {
			ch.LoadMessages(nil, &oldest, limit)
		})
	}()
}

func (ch *ChatUiView) LoadMessages(startTimestamp *time.Time, endTimestamp *time.Time, limit int) {
	logDebugf("LoadMessages: %v, %v, %d\n", startTimestamp, endTimestamp, limit)
	if ch.closed {
		return
	}
	ch.newTaskWithTimeout(10 * time.Second)
	ctx := ch.lifecycle.Context()

	source := conversationInfoSource{parent: ch.parent, ctx: ctx}
	messageRepo := ch.parent.GetMessageRepo()
	deviceJID := ch.parent.GetDeviceJID()
	chatJID := ch.chat.ChatJID
	if deviceJID == nil || messageRepo == nil {
		return
	}

	messages, err := messageRepo.GetBetween(ctx, *deviceJID, chatJID, startTimestamp, endTimestamp, limit)
	if err != nil {
		ch.parent.QueueMessage(ErrorView, err)
		return
	}

	lenMessages := len(messages)
	lenOrig := len(ch.messageRows)
	logDebugf("Got %d messages in chat %s for device %s\n", lenMessages, chatJID, deviceJID)

	// Request more history
	if lenMessages == 0 && lenOrig > 0 {
		ch.loadMoreHistory()
		return
	} else if lenMessages == 0 && lenOrig == 0 {
		ch.statusRow.SetStatus("No messages")
		return
	}

	contacts, err := ch.parent.GetContactsPort().GetAllContacts(ctx)
	if err != nil {
		logDebugf("Unable to load contacts for messages, some messages may be missing sender details: %s", err.Error())
		contacts = make(map[types.JID]types.ContactInfo, 0)
	}
	pushNames := make(map[types.JID]string, 0)
	if deviceJID != nil {
		dbPushNames, err := ch.parent.GetPushNameRepo().Get(ctx, *deviceJID)
		if err != nil {
			logDebugf("Unable to load pushNames for messages, some messages may be missing sender details: %s", err.Error())
		} else {
			for jid, pn := range dbPushNames {
				pushNames[jid] = pn
			}
		}
	}

	// Convert messages to models
	msgModels := make([]*models.MessageModel, lenMessages)
	for i, message := range messages {
		if message.Message == nil && message.MessageData != nil {
			err := message.LoadMessage()
			if err != nil {
				ch.parent.QueueMessage(ErrorView, fmt.Errorf("Unable to load message from message data: %v", message.MessageID))
				continue
			}
		}
		if !models.MessageShouldBeParsed(message.Message) {
			continue
		}
		if message.Timestamp().IsZero() {
			logDebugf("Found zero timestamp at %d: %v\n", lenMessages-i-1, message)
			continue
		}

		// Resolve member details
		senderMember := models.ResolveMember(source, contacts, pushNames, message.SenderJID)

		// convert to UI model
		model, err := models.GetMessageModel(senderMember.PushName, message)
		if err != nil {
			ch.parent.QueueMessage(ErrorView, fmt.Errorf("Unable to convert message event to message model: %v", err))
			continue
		}

		// Inverse the position (ascending order)
		msgModels[lenMessages-i-1] = model
	}

	// Insert messages into the existing messages (if any) to keep chronological order
	i := 0
	j := 0
	merged := make([]*messageRowUi, lenOrig+lenMessages)

	logDebugf("Locking for inserting messages\n")
	ch.lock.Lock()

	for i < lenOrig && j < lenMessages {
		if ch.messageRows[i] == nil {
			lenOrig--
			i++
		} else if msgModels[j] == nil || (ch.messageRows[i].Timestamp().Equal(msgModels[j].Timestamp) && ch.messageRows[i].message.ID == msgModels[j].ID) {
			lenMessages--
			j++
		} else if ch.messageRows[i].Timestamp().Before(msgModels[j].Timestamp) {
			merged[i+j] = ch.messageRows[i]
			i++
		} else {
			newRow := NewMessageRowUi(ch.parent, msgModels[j], ch.messageLoaded)
			merged[i+j] = newRow
			j++

			ch.messageList.Insert(newRow, i+j)
		}
	}
	for i < lenOrig {
		merged[i+j] = ch.messageRows[i]
		i++
	}
	for j < lenMessages {
		if msgModels[j] == nil {
			lenMessages--
			j++
			continue
		}
		newRow := NewMessageRowUi(ch.parent, msgModels[j], ch.messageLoaded)
		merged[i+j] = newRow
		j++

		ch.messageList.Insert(newRow, i+j)
	}
	ch.messageRows = merged[:lenOrig+lenMessages]

	// Mark any messages read if any are not already in the time range
	lastUnreadTimestamp := time.Time{}

	for i, messageRow := range ch.messageRows {
		if messageRow == nil {
			logDebugf("Message row %d is nil!\n", i)
			continue
		}
		if messageRow.message.Unread {
			if messageRow.Timestamp().After(lastUnreadTimestamp) {
				lastUnreadTimestamp = messageRow.Timestamp()
			}
		}
	}

	ch.statusRow.SetVisible(true)
	ch.statusRow.SetLoaded()

	ch.lock.Unlock()
	logDebugf("Unlocked after inserting messages\n")

	if !lastUnreadTimestamp.IsZero() {
		logDebugf("Marking chat %s read, last read until: %s\n", chatJID, lastUnreadTimestamp)
		go ch.chatLoadedMarkRead(chatJID, lastUnreadTimestamp, true)
	}

	logDebug("ChatUiView.LoadMessages completed")
}

func (ch *ChatUiView) getMessageTimestampRange() (time.Time, time.Time) {
	var newestTimestamp time.Time
	var oldestTimestamp time.Time
	now := time.Now()

	ch.lock.RLock()
	if len(ch.messageRows) > 0 {
		if ch.messageRows[0] != nil {
			oldestTimestamp = ch.messageRows[0].Timestamp()
		}
		i := 0
		for {
			if !oldestTimestamp.IsZero() || i >= len(ch.messageRows) {
				break
			}
			if ch.messageRows[i] != nil {
				oldestTimestamp = ch.messageRows[i].Timestamp()
			}
			i++
		}
		newestRow := ch.messageRows[len(ch.messageRows)-1]
		if newestRow != nil {
			newestTimestamp = newestRow.Timestamp()
		}
		if newestTimestamp.IsZero() {
			newestTimestamp = now
		}
	} else {
		newestTimestamp = now
		oldestTimestamp = time.Time{}
	}
	ch.lock.RUnlock()

	return oldestTimestamp, newestTimestamp
}

func (ch *ChatUiView) loadMoreHistory() {
	logDebug("loadMoreHistory")

ready:
	for {
		select {
		case <-ch.lifecycle.Done():
			return
		case <-ch.statusRow.lifecycle.Done():
			if ch.closed {
				return
			}
			break ready
		default:
			// Don't request if contexts are busy
			return
		}
	}

	logDebug("loadMoreHistory: Setting UI")
	statusCtx := ch.statusRow.lifecycle.ResetTimeout(10 * time.Second)
	ch.statusRow.SetLoading("Requesting for more messages...")

	feedback := make(chan RequestInfo, 1)
	go ch.parent.RequestHistory(ch.chat.ChatJID, 30, statusCtx, feedback)
	go ch.consumeRequestFeedback(statusCtx, feedback)
	logDebug("loadMoreHistory: Done")
}

func (ch *ChatUiView) consumeRequestFeedback(ctx context.Context, feedback chan RequestInfo) {
	defer close(feedback)

	var info RequestInfo = nil
ready:
	for {
		select {
		case infoReceved, ok := <-feedback:
			if ok {
				info = infoReceved
				break ready
			}
			// timeout
		case <-ctx.Done():
			break ready
		}
	}

	ch.lock.Lock()
	defer ch.lock.Unlock()

	if info == nil {
		logDebug("Timeout waiting for message request")
		// timeout
		ctx, cancel := context.WithTimeout(ch.lifecycle.Context(), time.Second)
		defer cancel()
		context.AfterFunc(ctx, func() {
			ch.statusRow.SetLoaded()
		})
		ch.statusRow.SetStatus("Timeout, no messages received")
	} else if info.Err() == nil {
		logDebugf("Message request returned success: %v\n", info)
		onDemandInfo, ok := info.(*models.OnDemandRequestInfo)
		if !ok {
			ch.statusRow.SetStatus("Expected request info to be of type OnDemandRequestInfo")
			return
		}

		minTime, maxTime := ch.getMessageTimestampRange()
		repeatable := onDemandInfo.MinTime != minTime || onDemandInfo.MinTime.After(maxTime)

		if repeatable {
			ch.statusRow.SetLoaded()
		} else {
			ch.statusRow.SetStatus("No more history")
		}
	} else {
		ch.statusRow.SetStatus(info.Err().Error())
	}
}

func (ch *ChatUiView) handleMessageListEdgeOvershot(posType gtk.PositionType) {
	if posType == gtk.PosTop {
		if ch.customScrolled && ch.customScrollMessage != nil {
			logDebugf("Already requested for newest history: top")
			return
		}
		ch.lock.Lock()
		ch.customScrolled = true
		ch.customScrollMessage = ch.messageRows[0]
		ch.lock.Unlock()

		// Load new messages in history from the oldest loaded message timestamp
		logDebugf("Got request to load older messages before oldest message\n")
		go ch.LoadOlderMessages(30)
	}
}

func (ch *ChatUiView) handleSendClicked() {

	// Check for existing pending message that is being sent
	// There can only be one
	if ch.messagePending != nil {
		return
	}

	deviceJID := ch.parent.GetDeviceJID()
	if deviceJID == nil {
		logDebugf("DeviceJID empty when trying to send message\n")
		ch.parent.QueueMessage(ChatListView, nil)
		return
	}

	ch.newTaskWithTimeout(30 * time.Second)
	sendCtx := ch.lifecycle.Context()
	context.AfterFunc(sendCtx, func() {
		ch.parent.GetUIExecutor().Post(ch.finishPendingMessage)
	})
	ch.lock.Lock()
	defer ch.lock.Unlock()

	ch.send.SetLabel("Sending...")
	ch.composeText.SetEditable(false)

	msgText := strings.Clone(ch.composeText.Text())
	logDebugf("Send event: %s\n", msgText)

	chatJID := ch.chat.ChatJID
	msgModel := models.NewPendingMessage("Pending", chatJID, *deviceJID, "Me", msgText, models.MessageTypeText, nil)
	pending := NewMessageRowUi(ch.parent, &msgModel, ch.messageLoaded)

	// Append the pending message to the list

	ch.messageList.Append(pending)
	ch.messageRows = append(ch.messageRows, pending)
	ch.messagePending = pending

	go ch.sendPendingMessage(sendCtx, &msgModel)
}

func (ch *ChatUiView) finishPendingMessage() {

	// Reset UI
	ch.send.SetLabel("Send")
	ch.composeText.SetEditable(true)

	if ch.messagePending == nil {
		return
	}
	// Sent?
	if ch.messagePending.message.ID != "Pending" {
		ch.composeText.SetText("")
		ch.messagePending = nil
		return
	}

	// Remove it, timed out
	logDebugf("Removing pending message, timed out\n")
	lastRow := ch.messageRows[len(ch.messageRows)-1]
	if lastRow != ch.messagePending {
		ch.parent.QueueMessage(ErrorView, fmt.Errorf("Pending message should be at end of chat, but was not"))
		return
	}

	nextRows, err := trimPendingMessageRow(ch.messageRows, ch.messagePending)
	if err != nil {
		ch.parent.QueueMessage(ErrorView, err)
		return
	}
	ch.messageRows = nextRows
	ch.messageList.Remove(ch.messagePending)
	ch.messagePending = nil

	ch.parent.QueueMessage(ErrorView, fmt.Errorf("Timed out sending message"))
}

func trimPendingMessageRow(rows []*messageRowUi, pending *messageRowUi) ([]*messageRowUi, error) {
	if len(rows) == 0 {
		return rows, nil
	}
	lastRow := rows[len(rows)-1]
	if lastRow != pending {
		return nil, fmt.Errorf("pending message should be at end of chat, but was not")
	}
	return rows[:len(rows)-1], nil
}

func (ch *ChatUiView) sendPendingMessage(ctx context.Context, msg *models.MessageModel) {
	if ch.messagePending == nil {
		logDebugf("Error sending message: No pending message row\n")
		return
	}
	pending := ch.messagePending
	if pending.message != msg {
		logDebugf("Error sending message: Pending message row model does not match passed message\n")
		return
	}

	logDebug("Sending message...")
	client := ch.parent.GetMessagingPort()
	sendID, sentAt, err := client.SendText(ctx, ch.chat.ChatJID, msg.Message)
	if err == nil {
		deviceJID := ch.parent.GetDeviceJID()

		pending.message.ID = sendID
		pending.message.Timestamp = sentAt
		pending.message.ChatJID = msg.ChatJID
		pending.message.SenderJID = *deviceJID

		if err := ch.parent.PersistOutgoingMessage(ctx, pending.message); err != nil {
			logDebugf("Error persisting outgoing message: %s", err.Error())
			return
		}

		// Have the chat list update recents
		ch.parent.QueueMessageWithIntent(ChatListView, nil, ResponseIgnore)

		logDebugf("Sent message\n")
	} else {
		logDebugf("Error sending message: %s\n", err.Error())
		return
	}
}
