package view

import (
	"context"
	"fmt"
	"time"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
	"github.com/tiggilyboo/whatswhat/view/models"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

type chatItemRow struct {
	*gtk.ListBoxRow
	parent               UiParent
	chat                 *models.ConversationModel
	ui                   *gtk.Box
	uiTop                *gtk.Box
	uiBottom             *gtk.Box
	title                *gtk.Label
	lastMessage          *gtk.Label
	lastMessageTimestamp *gtk.Label
	status               *gtk.Image
}

type conversationInfoSource struct {
	parent UiParent
	ctx    context.Context
}

func (s conversationInfoSource) DeviceJID() *types.JID { return s.parent.GetDeviceJID() }
func (s conversationInfoSource) PushName() string      { return s.parent.GetSelfPushName() }
func (s conversationInfoSource) GetContact(jid types.JID) (types.ContactInfo, error) {
	return s.parent.GetContactsPort().GetContact(s.ctx, jid)
}
func (s conversationInfoSource) GetGroupInfo(jid types.JID) (*types.GroupInfo, error) {
	return s.parent.GetContactsPort().GetGroupInfo(s.ctx, jid)
}
func (s conversationInfoSource) GetNewsletterName(jid types.JID) (string, error) {
	return s.parent.GetContactsPort().GetNewsletterName(s.ctx, jid)
}

func NewChatRow(ctx context.Context, parent UiParent, chatJID types.JID, chatName string, unread uint, lastMessageTimestamp time.Time) (*chatItemRow, error) {
	//logDebug("NewChatRow")
	source := conversationInfoSource{parent: parent, ctx: ctx}
	contacts, err := parent.GetContactsPort().GetAllContacts(ctx)
	if err != nil {
		return nil, err
	}
	pushNames := make(map[types.JID]string)
	if deviceJID := parent.GetDeviceJID(); deviceJID != nil {
		dbPushNames, err := parent.GetPushNameRepo().Get(ctx, *deviceJID)
		if err != nil {
			return nil, err
		}
		for jid, pn := range dbPushNames {
			pushNames[jid] = pn
		}
	}
	chatInfo, err := models.GetConversationModel(source, contacts, pushNames, chatJID, chatName, unread, lastMessageTimestamp, false)
	if err != nil {
		return nil, fmt.Errorf("Error GetConversationModel: %s", err.Error())
	}

	chatItemRow := chatItemRow{
		parent: parent,
	}

	ui := gtk.NewBox(gtk.OrientationVertical, 5)
	uiTop := gtk.NewBox(gtk.OrientationHorizontal, 5)
	uiBottom := gtk.NewBox(gtk.OrientationHorizontal, 5)
	ui.Append(uiTop)
	ui.Append(uiBottom)

	chatItemRow.ui = ui
	chatItemRow.uiTop = uiTop
	chatItemRow.uiBottom = uiBottom

	chatItemRow.ListBoxRow = gtk.NewListBoxRow()
	chatItemRow.ListBoxRow.SetChild(ui)

	if err := chatItemRow.Update(ctx, chatInfo); err != nil {
		return nil, fmt.Errorf("Error chatItemRow.Update: %s", err.Error())
	}

	return &chatItemRow, nil
}

func (ci *chatItemRow) Update(ctx context.Context, model *models.ConversationModel) error {
	ci.chat = model

	titleText := model.Name
	if len(titleText) == 0 {
		titleText = model.ChatJID.User
	}
	title := gtk.NewLabel(titleText)
	titleFont := title.PangoContext().FontDescription()
	titleFont.SetSize(14 * pango.SCALE)
	title.PangoContext().SetFontDescription(titleFont)
	title.SetVExpand(true)
	title.SetVAlign(gtk.AlignFill)
	title.SetWrap(true)
	title.SetWrapMode(pango.WrapWordChar)
	if ci.title != nil {
		ci.uiTop.Remove(ci.title)
	}
	ci.title = title
	ci.uiTop.Append(title)

	var status *gtk.Image
	if model.UnreadCount > 0 {
		status = gtk.NewImageFromIconName("media-record-symbolic")
	} else {
		status = gtk.NewImage()
	}
	status.SetVExpand(true)
	status.SetHAlign(gtk.AlignStart)
	if ci.status != nil {
		ci.uiTop.Remove(ci.status)
	}
	ci.status = status
	ci.uiTop.Prepend(status)

	messageRepo := ci.parent.GetMessageRepo()
	deviceJID := ci.parent.GetDeviceJID()
	if deviceJID == nil {
		return fmt.Errorf("device JID unavailable")
	}
	pushNames := make(map[types.JID]string, 0)
	if repo := ci.parent.GetPushNameRepo(); repo != nil && deviceJID != nil {
		dbPushNames, err := repo.Get(ctx, *deviceJID)
		if err == nil {
			for jid, pn := range dbPushNames {
				pushNames[jid] = pn
			}
		}
	}

	mostRecentMessages, err := messageRepo.GetBetween(ctx, *deviceJID, model.ChatJID, nil, nil, 1)
	if err != nil {
		logDebugf("Unable to load last message for: %s", model.ChatJID)
		mostRecentMessages = nil
	}

	var lastMessageText *string
	var lastMessageTimestamp *time.Time
	if len(mostRecentMessages) > 0 {
		pushName := mostRecentMessages[0].SenderJID.User
		if dbPushName, ok := pushNames[mostRecentMessages[0].SenderJID.ToNonAD()]; ok {
			pushName = dbPushName
		}
		messageModel, err := models.GetMessageModel(pushName, mostRecentMessages[0])
		if err == nil {
			lastMessageTrimmed := fmt.Sprintf("%.*s", 35, messageModel.Message)
			lastMessageText = &lastMessageTrimmed
			lastMessageTimestamp = &messageModel.Timestamp
		}
	}

	if ci.lastMessage != nil {
		ci.uiBottom.Remove(ci.lastMessage)
	}
	if lastMessageText != nil {
		lastMessage := gtk.NewLabel(*lastMessageText)
		lastMessage.SetHAlign(gtk.AlignStart)
		lastMessage.SetHExpand(true)
		ci.uiBottom.Append(lastMessage)
	}

	if ci.lastMessageTimestamp != nil {
		ci.uiBottom.Remove(ci.lastMessageTimestamp)
	}
	if lastMessageTimestamp != nil && !lastMessageTimestamp.IsZero() {
		lastMessageTimeLabel := gtk.NewLabel(lastMessageTimestamp.Local().Format(time.DateTime))
		lastMessageTimeLabel.SetHExpand(true)
		lastMessageTimeLabel.SetHAlign(gtk.AlignEnd)
		ci.uiBottom.Append(lastMessageTimeLabel)
	}

	return nil
}

type ChatListUiView struct {
	*gtk.ScrolledWindow
	parent   UiParent
	view     *gtk.Box
	login    *gtk.Button
	chatList *gtk.ListBox
	chats    []*chatItemRow
	contacts map[types.JID]types.ContactInfo

	lifecycle *Lifecycle
	evtHandle uint32
}

func NewChatListView(parent UiParent) *ChatListUiView {
	v := ChatListUiView{
		lifecycle: NewLifecycle(),
		parent:    parent,
	}

	v.view = gtk.NewBox(gtk.OrientationVertical, 0)

	v.login = gtk.NewButtonWithLabel("Login")
	v.login.ConnectClicked(func() {
		parent.QueueMessage(QrView, nil)
	})
	v.view.Append(v.login)

	v.chatList = gtk.NewListBox()
	v.chatList.SetHExpand(true)
	v.chatList.SetVExpand(true)
	v.chatList.SetVisible(false)
	v.chatList.SetSelectionMode(gtk.SelectionSingle)
	v.chatList.UnselectAll()
	v.chatList.ConnectRowSelected(v.handleChatSelected)
	v.view.Append(v.chatList)

	viewport := gtk.NewViewport(nil, nil)
	viewport.SetScrollToFocus(true)
	viewport.SetChild(v.view)

	v.ScrolledWindow = gtk.NewScrolledWindow()
	v.ScrolledWindow.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	v.ScrolledWindow.SetChild(viewport)
	v.ScrolledWindow.SetPropagateNaturalHeight(true)

	return &v
}

func (ch *ChatListUiView) chatEventHandler(evt interface{}) {

	switch evt.(type) {
	case *events.Connected:
		logDebug("chatEventHandler: Connected")
		ch.parent.GetUIExecutor().Post(func() {
			ch.login.SetVisible(false)
			ch.chatList.SetVisible(false)
			ch.parent.QueueMessage(ChatListView, nil)
		})

	case *events.Disconnected:
		logDebug("chatEventHandler: Disconnected")
		ch.parent.GetUIExecutor().Post(func() {
			ch.Close()
			ch.login.SetVisible(true)
			ch.chatList.SetVisible(false)
		})

	case *events.LoggedOut:
		logDebug("chatEventHandler: Logged out")
		ch.parent.GetUIExecutor().Post(func() {
			ch.Close()
			ch.login.SetVisible(true)
			ch.chatList.SetVisible(false)
		})
	}
}

func (ch *ChatListUiView) Done() <-chan struct{} {
	return ch.lifecycle.Done()
}

func (ch *ChatListUiView) Close() {
	chat := ch.parent.GetSessionPort()
	if ch.evtHandle != 0 && chat != nil {
		chat.RemoveEventHandler(ch.evtHandle)
	}
	ch.lifecycle.Close()
	ch.chatList.SetVisible(false)
	ch.login.SetVisible(true)
}

func (ch *ChatListUiView) Title() string {
	return "Chats"
}

func (ch *ChatListUiView) handleChatSelected(row *gtk.ListBoxRow) {
	if row == nil {
		return
	}
	if !row.IsSelected() {
		return
	}
	logDebugf("Selected chat row: %d\n", row.Index())

	if row.Index() >= len(ch.chats) || row.Index() < 0 {
		ch.parent.QueueMessage(ErrorView, fmt.Errorf("Invalid chat row index: %d", row.Index()))
		return
	}
	chatRowUi := ch.chats[row.Index()]
	if chatRowUi == nil {
		ch.parent.QueueMessage(ErrorView, fmt.Errorf("Invalid chat row UI: %d", row.Index()))
		return
	}

	chat := chatRowUi.chat
	ch.chatList.UnselectAll()
	ch.parent.QueueMessage(ChatView, chat)
}

func (ch *ChatListUiView) Update(msg *UiMessage) (Response, error) {
	logDebug("ChatListUiView.Update: Invoked")

	// Clear any old state
	initialize := false
	if msg.Intent == ResponsePushView {
		ch.contacts = nil
		ch.chats = nil
		ch.chatList.RemoveAll()
		initialize = true
	}

	client := ch.parent.GetSessionPort()
	if client == nil {
		ch.login.SetVisible(true)
		ch.chatList.SetVisible(false)
		return msg.Intent, nil
	}

	if initialize {
		ch.lifecycle.Close()
		if ch.evtHandle != 0 {
			ch.Close()
		}
	}

	if initialize || ch.evtHandle == 0 {
		// Bind event handler before connectivity checks so we can react to
		// subsequent Connected events after QR success.
		ch.evtHandle = client.AddEventHandler(ch.chatEventHandler)
	}

	if !client.IsConnected() {
		ch.login.SetVisible(true)
		ch.chatList.SetVisible(false)
		return msg.Intent, nil
	}

	ctx := ch.lifecycle.ResetTimeout(2 * time.Second)

	if !client.IsLoggedIn() {
		ch.login.SetVisible(true)
		ch.chatList.SetVisible(false)
		return msg.Intent, nil
	}

	logDebug("Getting conversations from chat DB...")
	conversationRepo := ch.parent.GetConversationRepo()
	archived := false
	conversations, err := conversationRepo.GetRecent(ctx, *ch.parent.GetDeviceJID(), 100, archived)
	if err != nil {
		return ResponsePushView, fmt.Errorf("Error getting recent conversations: %s", err.Error())
	}

	logDebugf("Got %d conversations\n", len(conversations))

	ch.chatList.UnselectAll()
	ch.chatList.RemoveAll()

	chats := make([]*chatItemRow, len(conversations))
	for i, convo := range conversations {
		unread := uint(convo.UnreadCount)
		chatRow, err := NewChatRow(ctx, ch.parent, convo.ChatJID, convo.Name, unread, convo.LastMessageTimestamp)
		if err != nil {
			return ResponsePushView, fmt.Errorf("Error creating chat row: %s", err.Error())
		}

		// By default don't process any selection until a user clicks the item
		chatRow.SetSelectable(false)

		//logDebugf("Appending %s into row index: %d\n", chatRow.chat.Name, i)
		ch.chatList.Append(chatRow)
		chats[i] = chatRow
	}
	ch.chats = chats

	// Allow any selections
	ch.chatList.UnselectAll()
	for _, chatRow := range chats {
		chatRow.SetSelectable(true)
	}

	ch.chatList.SetVisible(true)
	ch.login.SetVisible(false)

	logDebug("ChatListUiView: Done")
	return msg.Intent, nil
}
