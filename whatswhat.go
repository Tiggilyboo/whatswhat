package main

import (
	"database/sql"
	"time"

	"github.com/rs/zerolog"
	"github.com/tiggilyboo/whatswhat/db"
	storeadapter "github.com/tiggilyboo/whatswhat/internal/adapters/store"
	whatsmeowadapter "github.com/tiggilyboo/whatswhat/internal/adapters/whatsmeow"
	"github.com/tiggilyboo/whatswhat/internal/logging"
	"github.com/tiggilyboo/whatswhat/internal/ports"
	"github.com/tiggilyboo/whatswhat/services"
	"github.com/tiggilyboo/whatswhat/view"
	"github.com/tiggilyboo/whatswhat/view/models"

	"context"
	"fmt"
	"os"
	"os/signal"

	_ "github.com/mattn/go-sqlite3"

	wwdb "github.com/tiggilyboo/whatswhat/db"
	"go.mau.fi/util/dbutil"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

type WhatsWhatApp struct {
	*gtk.Application
	window           *gtk.ApplicationWindow
	header           *gtk.HeaderBar
	back             *gtk.Button
	profile          *gtk.Button
	reconnect        *gtk.Button
	overlay          *gtk.Overlay
	client           *whatsmeow.Client
	clientPort       ports.Client
	chatDB           *db.Database
	conversationRepo ports.ConversationRepo
	messageRepo      ports.MessageRepo
	pushNameRepo     ports.PushNameRepo
	notifier         *services.NotificationService
	logger           zerolog.Logger
	contacts         map[types.JID]types.ContactInfo
	pushNames        map[types.JID]string
	viewChan         chan view.UiMessage
	ctx              context.Context
	connected        bool
	onDemandRequests map[types.JID]chan view.RequestInfo
	uiExecutor       view.UIExecutor

	ui struct {
		*gtk.Stack
		history *view.ViewStack
		members map[view.Message]view.UiView
		current view.UiView
		overlay view.UiView
	}
}

func NewWhatsWhatApp(ctx context.Context, app *gtk.Application) (*WhatsWhatApp, error) {
	ww := WhatsWhatApp{
		Application:      app,
		ctx:              ctx,
		onDemandRequests: make(map[types.JID]chan view.RequestInfo),
		uiExecutor:       view.NewGLibUIExecutor(),
		logger:           logging.NewRootLogger("app"),
	}

	notifier, err := services.NewNotificationService(ctx)
	if err != nil {
		return nil, err
	}
	ww.notifier = notifier

	ww.viewChan = make(chan view.UiMessage, 10)
	ww.ui.Stack = gtk.NewStack()
	ww.ui.history = view.NewViewStack()
	ww.ui.SetTransitionType(gtk.StackTransitionTypeSlideLeftRight)
	ww.ui.members = make(map[view.Message]view.UiView)

	ww.subscribeUiView(view.QrView, view.NewQrUiView(&ww))
	ww.subscribeUiView(view.ChatListView, view.NewChatListView(&ww))
	ww.subscribeUiView(view.ProfileView, view.NewProfileUiView(&ww))
	ww.subscribeUiView(view.ChatView, view.NewChatView(&ww))

	ww.subscribeUiView(view.ErrorView, view.NewMessageView(&ww))
	ww.subscribeUiView(view.LoadingView, view.NewMessageView(&ww))

	ww.overlay = gtk.NewOverlay()
	ww.overlay.SetHAlign(gtk.AlignCenter)
	ww.overlay.SetVAlign(gtk.AlignCenter)
	ww.overlay.SetVisible(false)

	ww.back = gtk.NewButtonFromIconName("go-previous-symbolic")
	ww.back.SetTooltipText("Back")
	ww.back.ConnectClicked(func() {
		current := ww.ui.history.Peek()
		ww.QueueMessageWithIntent(current, nil, view.ResponseBackView)
	})

	ww.profile = gtk.NewButtonFromIconName("avatar-default-symbolic")
	ww.profile.SetTooltipText("Account")
	ww.profile.SetVisible(false)
	ww.profile.ConnectClicked(func() {
		ww.QueueMessage(view.ProfileView, nil)
	})

	ww.reconnect = gtk.NewButtonFromIconName("computer-fail-symbolic")
	ww.reconnect.SetTooltipText("Disconnected")
	ww.reconnect.SetVisible(false)
	ww.reconnect.ConnectClicked(func() {
		ctx, cancel := context.WithTimeout(ww.ctx, 5*time.Second)
		context.AfterFunc(ctx, func() {
			ww.reconnect.SetVisible(!ww.connected)
		})
		go ww.waitReconnect(ww.ctx, cancel)
	})

	ww.header = gtk.NewHeaderBar()
	ww.header.PackStart(ww.back)
	ww.header.PackEnd(ww.profile)
	ww.header.PackEnd(ww.reconnect)

	ww.window = gtk.NewApplicationWindow(app)
	ww.window.SetTitle("WhatsWhat")
	ww.window.SetTitlebar(ww.header)
	ww.window.SetChild(ww.ui)

	ww.QueueMessage(view.ChatListView, nil)
	ww.back.SetVisible(false)

	return &ww, nil
}

func (ww *WhatsWhatApp) logInfo(msg string) {
	ww.logger.Info().Msg(msg)
}

func (ww *WhatsWhatApp) logError(err error, msg string) {
	if err == nil {
		ww.logger.Error().Msg(msg)
		return
	}
	ww.logger.Error().Err(err).Msg(msg)
}

func (ww *WhatsWhatApp) showProtocolError(msg string) {
	ww.logger.Error().Msg(msg)
	ww.QueueMessage(view.ErrorView, fmt.Errorf("%s", msg))
}

func (ww *WhatsWhatApp) showConnectionError(err error) {
	ww.logError(err, "connection failure")
	ww.QueueMessage(view.ErrorView, err)
}

func (ww *WhatsWhatApp) handleClientOutdated() {
	msg := logging.ClientOutdatedMessage()
	ww.logger.Error().Str("event", "client_outdated").Msg(msg)
	ww.showProtocolError(msg)
}

func (ww *WhatsWhatApp) handleConnectFailure(evt *events.ConnectFailure) {
	if evt == nil {
		return
	}

	msg := logging.FormatConnectFailure(int(evt.Reason), evt.Reason.String(), evt.Message)
	ww.logger.Error().
		Int("reason_code", int(evt.Reason)).
		Str("reason_text", evt.Reason.String()).
		Str("message", evt.Message).
		Msg("connect failure")

	if evt.Reason == events.ConnectFailureClientOutdated {
		ww.showProtocolError(logging.ClientOutdatedMessage())
		return
	}
	ww.showConnectionError(fmt.Errorf("%s", msg))
}

func (ww *WhatsWhatApp) QueueMessageWithIntent(id view.Message, payload interface{}, intent view.Response) {
	ww.viewChan <- view.UiMessage{
		Identifier: id,
		Payload:    payload,
		Intent:     intent,
	}
}

func (ww *WhatsWhatApp) QueueOverlayMessage(id view.Message, payload interface{}) {
	ww.QueueMessageWithIntent(id, payload, view.ResponseOverlay)
}

func (ww *WhatsWhatApp) QueueMessage(id view.Message, payload interface{}) {
	ww.QueueMessageWithIntent(id, payload, view.ResponsePushView)
}

func (ww *WhatsWhatApp) GetSessionPort() ports.SessionPort {
	return ww.clientPort
}

func (ww *WhatsWhatApp) GetContactsPort() ports.ContactsPort {
	return ww.clientPort
}

func (ww *WhatsWhatApp) GetProfilePort() ports.ProfilePort {
	return ww.clientPort
}

func (ww *WhatsWhatApp) GetQRPort() ports.QRPort {
	return ww.clientPort
}

func (ww *WhatsWhatApp) GetMessagingPort() ports.MessagingPort {
	return ww.clientPort
}

func (ww *WhatsWhatApp) GetUIExecutor() view.UIExecutor {
	return ww.uiExecutor
}

func (ww *WhatsWhatApp) GetConversationRepo() ports.ConversationRepo {
	return ww.conversationRepo
}

func (ww *WhatsWhatApp) GetMessageRepo() ports.MessageRepo {
	return ww.messageRepo
}

func (ww *WhatsWhatApp) GetPushNameRepo() ports.PushNameRepo {
	return ww.pushNameRepo
}

func (ww *WhatsWhatApp) GetDeviceJID() *types.JID {
	if ww.clientPort == nil || ww.clientPort.DeviceJID() == nil {
		return nil
	}
	return ww.clientPort.DeviceJID()
}

func (ww *WhatsWhatApp) GetWindowSize() (int, int) {
	width := ww.window.Size(gtk.OrientationHorizontal)
	height := ww.window.Size(gtk.OrientationVertical)
	return width, height
}

func (ww *WhatsWhatApp) GetContacts() (map[types.JID]types.ContactInfo, error) {
	if ww.contacts != nil {
		return ww.contacts, nil
	}

	ctx, cancel := context.WithTimeout(ww.ctx, 3*time.Second)
	defer cancel()
	contacts, err := ww.clientPort.GetAllContacts(ctx)
	if err != nil {
		return nil, err
	}

	return contacts, nil
}

func (ww *WhatsWhatApp) GetContact(jid types.JID) (types.ContactInfo, error) {
	contacts := ww.GetContactsPort()
	if contacts == nil {
		return types.ContactInfo{}, fmt.Errorf("chat client not initialized")
	}
	ctx, cancel := context.WithTimeout(ww.ctx, 3*time.Second)
	defer cancel()
	return contacts.GetContact(ctx, jid)
}

func (ww *WhatsWhatApp) GetPushNames() (map[types.JID]string, error) {
	if ww.pushNames != nil {
		return ww.pushNames, nil
	}
	if ww.GetDeviceJID() == nil {
		return nil, fmt.Errorf("Unable to get push names, logged out")
	}

	// No push names loaded yet
	if ww.chatDB == nil {
		return nil, fmt.Errorf("Unable to get push names, chatDB not initialized")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	dbPushNames, err := ww.pushNameRepo.Get(ctx, *ww.GetDeviceJID())
	if err != nil {
		return nil, err
	}

	pushNames := make(map[types.JID]string, len(dbPushNames))
	for jid, name := range dbPushNames {
		pushNames[jid] = name
	}

	ww.logger.Info().Int("count", len(pushNames)).Msg("loaded push names from database")
	return pushNames, nil
}

func (ww *WhatsWhatApp) GetSelfPushName() string {
	client := ww.GetSessionPort()
	if client == nil {
		return ""
	}
	return client.PushName()
}

func (ww *WhatsWhatApp) PersistOutgoingMessage(ctx context.Context, msg *models.MessageModel) error {
	deviceJID := ww.GetDeviceJID()
	if deviceJID == nil {
		return fmt.Errorf("device JID unavailable")
	}

	record := msg.IntoMessageRecord(deviceJID)
	if err := record.SaveMessageData(); err != nil {
		return err
	}
	if err := ww.messageRepo.Put(ctx, *deviceJID, msg.ChatJID, []*ports.MessageRecord{&record}); err != nil {
		return err
	}
	return ww.conversationRepo.UpdateLastMessageTimestamp(ctx, *deviceJID, msg.ChatJID)
}

func (ww *WhatsWhatApp) DeviceJID() *types.JID {
	return ww.GetDeviceJID()
}

func (ww *WhatsWhatApp) PushName() string {
	return ww.GetSelfPushName()
}

func (ww *WhatsWhatApp) GetGroupInfo(jid types.JID) (*types.GroupInfo, error) {
	ctx, cancel := context.WithTimeout(ww.ctx, 3*time.Second)
	defer cancel()
	return ww.clientPort.GetGroupInfo(ctx, jid)
}

func (ww *WhatsWhatApp) GetNewsletterName(jid types.JID) (string, error) {
	ctx, cancel := context.WithTimeout(ww.ctx, 3*time.Second)
	defer cancel()
	return ww.clientPort.GetNewsletterName(ctx, jid)
}

func (ww *WhatsWhatApp) RequestHistory(chatJID types.JID, count int, ctx context.Context, feedback chan view.RequestInfo) {
	ww.logger.Debug().Str("chat_jid", chatJID.String()).Err(ctx.Err()).Msg("request history invoked")

	// TODO: Fix
	// [Client WARN] Server returned different participant list hash when sending to xxxxxxx@s.whatsapp.net. Some devices may not have received the message.
	//
	// Causes blank messages to be sent to the chat!

	ww.logger.Debug().Str("chat_jid", chatJID.String()).Int("count", count).Msg("building history request")
	client := ww.GetMessagingPort()
	id := client.GenerateMessageID()
	lastKnownMsgInfo := &types.MessageInfo{
		MessageSource: types.MessageSource{
			Chat:     chatJID,
			Sender:   *ww.GetDeviceJID(),
			IsGroup:  chatJID.Server == types.GroupServer,
			IsFromMe: false,
		},
		ID:        id,
		Timestamp: time.Now(),
	}
	histRes, err := client.SendHistorySyncRequest(ctx, chatJID, lastKnownMsgInfo, count)
	if err != nil {
		if ctx.Err() == nil {
			info := models.OnDemandRequestInfo{
				ChatJID: chatJID,
				Error:   err,
			}
			feedback <- info

			existing := ww.onDemandRequests[chatJID]
			if existing != nil {
				// It's not our responsibility to close channels, we just accept them. Whoever creates them also closes them
				ww.onDemandRequests[chatJID] = nil
			}
		}

		ww.logger.Error().Err(err).Str("chat_jid", chatJID.String()).Msg("error sending history request")
		return
	}

	ww.logger.Info().Any("history_request_response", histRes).Str("chat_jid", chatJID.String()).Msg("sent history request")

	// Don't send success feedback until we've received the response from history sync!
	ww.onDemandRequests[chatJID] = feedback
}

func (ww *WhatsWhatApp) subscribeUiView(ident view.Message, ui view.UiView) {
	if _, exists := ww.ui.members[ident]; exists {
		panic(fmt.Sprint("Already subscribed UI: ", ident))
	}
	ww.ui.members[ident] = ui
	ww.ui.AddChild(ui)
}

func (ww *WhatsWhatApp) getUiView(v view.Message) view.UiView {
	member, ok := ww.ui.members[v]
	if !ok {
		return nil
	}
	return member
}

func (ww *WhatsWhatApp) waitViewDone(v view.UiView) {
	// Wait while current member is busy
	if v == nil {
		return
	}
	// Signal shutdown before waiting so Done can actually complete.
	v.Close()
	waitTimeout, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

ready:
	for {
		select {
		case <-v.Done():
			ww.logger.Debug().Msg("ui view done")
			break ready
		case <-waitTimeout.Done():
			ww.logger.Warn().Msg("ui view did not close before timeout")
			break ready
		}
	}
}

func (ww *WhatsWhatApp) updateOverlayUiView(v view.Message, member view.UiView, waitDone bool) {
	ww.logger.Debug().Any("view", v).Msg("waiting for current overlay to finish")
	// Wait for any other overlays to complete
	ww.waitViewDone(ww.ui.overlay)

	ww.logger.Debug().Msg("setting overlay child")

	ww.overlay.SetChild(member)
	ww.ui.overlay = member

	ww.logger.Debug().Msg("overlay view updated")
}

func (ww *WhatsWhatApp) updateCurrentUiView(v view.Message, member view.UiView, changeVisibleChild bool, pushHistory bool, waitDone bool) {
	if waitDone {
		//ww.waitViewDone(ww.ui.overlay)
		ww.waitViewDone(ww.ui.current)
	}

	// Loading and message views are special, we pop them as well from history before pushing the next view
	peeked := ww.ui.history.Peek()
	for {
		if peeked == view.ErrorView {
			peeked = ww.ui.history.Pop()
		} else {
			break
		}
	}

	ww.ui.current = member
	if pushHistory {
		ww.ui.history.Push(v)
	}

	glib.IdleAdd(func() {
		ww.window.SetTitle(member.Title())

		if ww.ui.history.Len() <= 1 {
			ww.back.SetVisible(false)
		} else {
			ww.back.SetVisible(true)
		}
		if changeVisibleChild {
			ww.ui.SetVisibleChild(member)
		}
	})
}

func (ww *WhatsWhatApp) consumeMessages() {
	for msg := range ww.viewChan {
		ww.logger.Debug().Any("message", msg).Msg("consuming ui message")

		member, ok := ww.ui.members[msg.Identifier]
		if !ok {
			ww.logger.Warn().Any("message", msg).Msg("unhandled ui message")
		} else {
			glib.IdleAdd(func() {
				ww.logger.Debug().Any("view", msg.Identifier).Msg("updating view")
				response, err := member.Update(&msg)
				if err != nil {
					ww.QueueMessage(view.ErrorView, err)
					return
				}
				switch response {
				case view.ResponseIgnore:
					// Don't do anything with view stack
					ww.updateCurrentUiView(msg.Identifier, member, false, false, false)

				case view.ResponseBackView:
					last := ww.ui.history.Pop()
					current := ww.ui.history.Peek()
					if current == view.Undefined {
						current = view.ChatListView
					}
					member = ww.getUiView(current)
					ww.updateCurrentUiView(current, member, true, false, true)
					// Back navigation restores previously mounted view instances.
					// Only force-refresh views that are expected to rebuild from session state.
					if current == view.ChatListView {
						ww.QueueMessageWithIntent(current, nil, view.ResponseIgnore)
					}
					if current == view.QrView {
						// Re-entering login view should always re-bootstrap QR subscription/connect flow.
						ww.QueueMessage(view.QrView, nil)
					}

					ww.logger.Debug().Any("from", last).Any("to", current).Int("remaining", ww.ui.history.Len()).Msg("went back in view history")

				case view.ResponseReplaceView:
					last := ww.ui.history.Pop()
					member = ww.getUiView(msg.Identifier)
					ww.updateCurrentUiView(msg.Identifier, member, true, true, true)
					ww.logger.Debug().Any("from", last).Any("to", msg.Identifier).Msg("replaced view")

				case view.ResponsePushView:
					if ww.ui.history.Len() == 0 || ww.ui.history.Peek() != msg.Identifier {
						member = ww.getUiView(msg.Identifier)
						ww.updateCurrentUiView(msg.Identifier, member, true, true, true)
					} else {
						// Same-view refresh (e.g. QR code event updates) should not close the active view.
						ww.updateCurrentUiView(msg.Identifier, member, true, false, false)
					}

				case view.ResponseOverlay:
					member = ww.getUiView(msg.Identifier)
					ww.updateOverlayUiView(msg.Identifier, member, true)
				}
			})
		}
	}
}

func (ww *WhatsWhatApp) handleConnectedState(connected bool) {
	ww.connected = connected
	ww.reconnect.SetVisible(!connected)
	ww.logger.Info().Bool("connected", connected).Msg("connection state changed")

	if ww.client.IsLoggedIn() {
		ctx, cancel := context.WithTimeout(ww.ctx, 3*time.Second)
		defer cancel()
		contacts, err := ww.clientPort.GetAllContacts(ctx)
		if err != nil {
			ww.QueueMessage(view.ErrorView, err)
			return
		}
		ww.logger.Info().Int("count", len(contacts)).Msg("loaded contacts")
		ww.contacts = contacts
		ww.pushNames, err = ww.GetPushNames()
		if err != nil {
			ww.logger.Warn().Err(err).Msg("unable to load push names for contacts")
			ww.pushNames = make(map[types.JID]string)
		}
		ww.logger.Info().Int("count", len(ww.pushNames)).Msg("loaded push names")

		ww.profile.SetVisible(true)
	} else {
		// Disconnected, clear contacts and pushName cache
		ww.pushNames = nil
		ww.contacts = nil
		ww.profile.SetVisible(false)
	}
}

func (ww *WhatsWhatApp) queueMessageNotification(evt *events.Message) {
	dbMsg, err := wwdb.NewMessageFromEvent(*ww.GetDeviceJID(), evt)
	if err != nil {
		ww.QueueMessage(view.ErrorView, err)
		return
	}
	msgRecord := &ports.MessageRecord{
		DeviceJID:     dbMsg.DeviceJID,
		ChatJID:       dbMsg.ChatJID,
		SenderJID:     dbMsg.SenderJID,
		MessageID:     dbMsg.MessageID,
		UnixTimestamp: dbMsg.UnixTimestamp,
		MessageData:   dbMsg.MessageData,
		Message:       dbMsg.Message,
	}
	msgModel, err := models.GetMessageModel(evt.Info.PushName, msgRecord)
	if err != nil {
		ww.QueueMessage(view.ErrorView, err)
		return
	}
	title := msgModel.PushName
	if evt.Info.Chat.Server == types.GroupServer {
		// TODO: Cache names?
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		conversation, err := ww.chatDB.Conversation.Get(ctx, *ww.GetDeviceJID(), evt.Info.Chat)
		if err == nil {
			title = fmt.Sprintf("%s - %s", conversation.Name, msgModel.PushName)
		}
	}

	id := ww.notifier.NextNotificationID()
	notification := services.Notification{
		ID:            id,
		Summary:       title,
		Body:          msgModel.Message,
		Icon:          "mail-unread",
		ExpirySeconds: 0,
	}
	ww.notifier.QueueNotification(&notification)
}

func (ww *WhatsWhatApp) queueUnreadChatNotification(convo *waHistorySync.Conversation) {
	unreadCount := uint(convo.GetUnreadCount())
	if unreadCount == 0 {
		return
	}
	ts := time.Time{}
	if convo.LastMsgTimestamp != nil && *convo.LastMsgTimestamp > 0 {
		ts = time.Unix(int64(*convo.LastMsgTimestamp), 0)
	}
	chatJID, err := types.ParseJID(*convo.ID)
	if err != nil {
		return
	}
	chatName := ""
	if convo.Name != nil {
		chatName = *convo.Name
	}
	convoModel, err := models.GetConversationModel(ww, ww.contacts, ww.pushNames, chatJID, chatName, unreadCount, ts, false)
	if err != nil {
		ww.QueueMessage(view.ErrorView, err)
		return
	}

	id := ww.notifier.NextNotificationID()
	notification := services.Notification{
		ID:            id,
		Summary:       convoModel.Name,
		Body:          fmt.Sprintf("%d unread messages", convoModel.UnreadCount),
		Icon:          "mail-unread",
		ExpirySeconds: 0,
	}
	ww.notifier.QueueNotification(&notification)
}

func (ww *WhatsWhatApp) handleMessage(evt *events.Message) {
	if !models.MessageEventShouldBeParsed(evt) {
		return
	}

	deviceJID := ww.client.Store.ID
	existingChat, err := ww.chatDB.Conversation.Get(ww.ctx, *deviceJID, evt.Info.Chat)
	if err != nil {
		ww.QueueMessage(view.ErrorView, fmt.Errorf("No existing chat: %s", err.Error()))
		return
	}
	// Create a new conversation for this message
	if existingChat == nil {
		newConversation := db.Conversation{
			DeviceJID: *deviceJID,
			ChatJID:   evt.Info.Chat,
			Name:      evt.Info.PushName,
		}
		existingChat = &newConversation
	}

	// Update the last message time to latest received event
	existingChat.LastMessageTimestamp = evt.Info.Timestamp

	// Notification to dbus if chat is not open
	if !evt.Info.IsFromMe {
		sendNotification := true
		if chatView, inChat := ww.ui.current.(*view.ChatUiView); inChat {
			if chatView.ChatJID() == evt.Info.Chat {
				sendNotification = false
			}
		}
		if sendNotification {
			go ww.queueMessageNotification(evt)
		}
	}

	if err := ww.chatDB.Conversation.Put(ww.ctx, *deviceJID, existingChat); err != nil {
		ww.QueueMessage(view.ErrorView, fmt.Errorf("Unable to Put conversation for new message: %s", err.Error()))
		return
	}

	message, err := wwdb.NewMessageFromEvent(*deviceJID, evt)
	if err != nil {
		ww.QueueMessage(view.ErrorView, fmt.Errorf("Unable to make new db message: %s", err.Error()))
		return
	}

	messages := []*wwdb.Message{message}
	if err := messages[0].SaveMessageData(); err != nil {
		ww.QueueMessage(view.ErrorView, err)
		return
	}
	if err := ww.chatDB.Message.Put(ww.ctx, *deviceJID, evt.Info.Chat, messages); err != nil {
		ww.QueueMessage(view.ErrorView, err)
		return
	}
	if err := ww.chatDB.Conversation.UpdateLastMessageTimestamp(ww.ctx, *deviceJID, evt.Info.Chat); err != nil {
		ww.QueueMessage(view.ErrorView, err)
		return
	}

}

func (ww *WhatsWhatApp) waitReconnect(ctx context.Context, cancel context.CancelFunc) {
	defer cancel()
	ww.connected = ww.client.IsConnected()

	for !ww.connected {
		select {
		case <-ctx.Done():
			ww.QueueMessage(view.ErrorView, fmt.Errorf("Unable to reconnect: %v", ctx.Err()))
			return
		default:
			ww.connected = ww.client.IsConnected()
			time.Sleep(500 * time.Millisecond)
		}
	}
}

func (ww *WhatsWhatApp) handleLoggedOut(evt *events.LoggedOut) {
	ww.logger.Warn().Str("reason", evt.Reason.String()).Bool("is_logged_out", evt.Reason.IsLoggedOut()).Msg("logged out event")

	ww.ui.history.Clear()
	ww.handleConnectedState(false)
	ww.profile.SetVisible(false)

	// Delete session data?
	if evt.Reason.IsLoggedOut() {
		ww.reconnect.SetVisible(false)
		ww.QueueMessage(view.QrView, nil)
		go ww.ClearChatDatabase()
	} else {
		ww.reconnect.SetVisible(true)
	}
}

func (ww *WhatsWhatApp) handleDeleteChat(evt *events.DeleteChat) {
	ww.logger.Info().Str("chat_jid", evt.JID.String()).Any("action", evt.Action).Msg("delete chat event")

	if !ww.connected {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	err := ww.chatDB.Conversation.Delete(ctx, *ww.GetDeviceJID(), evt.JID)
	if err != nil {
		ww.QueueMessage(view.ErrorView, fmt.Errorf("Unable to delete chat: %s", err.Error()))
		return
	}

	currentView := ww.ui.history.Peek()
	if currentView == view.ChatListView {
		ww.logger.Debug().Msg("updating chat list view after chat deletion")
		ww.QueueMessageWithIntent(view.ChatListView, nil, view.ResponseIgnore)
	} else if currentView == view.ChatView {
		member := ww.ui.members[currentView]
		chatView := member.(*view.ChatUiView)
		if evt.JID.String() == chatView.ChatJID().String() {
			ww.logger.Debug().Msg("leaving chat view after chat deletion")
			ww.QueueMessageWithIntent(view.ChatListView, nil, view.ResponseReplaceView)
		}
	}
}

func (ww *WhatsWhatApp) ClearChatDatabase() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	deviceJID := ww.GetDeviceJID()
	ww.logger.Info().Str("device_jid", deviceJID.String()).Msg("clearing chat database")

	if err := ww.chatDB.Conversation.DeleteAll(ctx, *deviceJID); err != nil {
		ww.logger.Error().Err(err).Str("device_jid", deviceJID.String()).Msg("error clearing conversations")
	}
	if err := ww.chatDB.Message.DeleteAll(ctx, *deviceJID); err != nil {
		ww.logger.Error().Err(err).Str("device_jid", deviceJID.String()).Msg("error clearing messages")
	}

	ww.logger.Info().Str("device_jid", deviceJID.String()).Msg("cleared chat database")
}

func (ww *WhatsWhatApp) handleHistorySync(evt *events.HistorySync) {
	if ww.chatDB == nil {
		ww.QueueMessage(view.ErrorView, fmt.Errorf("Chat database not initialized, cannot load chat history"))
		return
	}
	if ww.client == nil || !ww.client.IsLoggedIn() {
		ww.QueueMessage(view.ErrorView, fmt.Errorf("Unable to handle history sync, logged in!"))
		return
	}
	ww.QueueMessage(view.LoadingView, "Loading history...")

	ctx, cancel := context.WithCancel(context.Background())
	context.AfterFunc(ctx, func() {
		ww.QueueMessageWithIntent(view.ChatListView, nil, view.ResponseReplaceView)
	})
	defer cancel()

	isOnDemand := *evt.Data.SyncType.Enum() == waHistorySync.HistorySync_ON_DEMAND
	failedToSaveConversations := 0
	failedToSaveMessages := 0
	addedMessages := 0

	deviceID := ww.client.Store.ID
	pushNameArr := make([]*db.PushName, len(evt.Data.Pushnames))
	pnCount := 0
	for _, pn := range evt.Data.Pushnames {
		if pn == nil || pn.ID == nil || pn.Pushname == nil {
			continue
		}
		pnID, err := types.ParseJID(pn.GetID())
		if err != nil {
			ww.logger.Warn().Err(err).Any("pushname", pn).Msg("unable to parse pushname")
			continue
		}
		dbPn := db.PushName{
			JID:  pnID,
			Name: *pn.Pushname,
		}
		ww.pushNames[pnID] = dbPn.Name
		pushNameArr[pnCount] = &dbPn
		pnCount++
	}
	if pnCount > 0 {
		err := ww.chatDB.PushName.Put(ctx, *deviceID, pushNameArr)
		if err != nil {
			ww.QueueMessage(view.ErrorView, fmt.Errorf("Unable to update pushnames: %s", err.Error()))
			return
		}
	}

	for _, convo := range evt.Data.Conversations {
		if convo == nil {
			continue
		}

		chatJID, err := types.ParseJID(convo.GetID())
		if err != nil {
			ww.QueueMessage(view.ErrorView, fmt.Errorf("Unable to parse conversation JID: %s", err.Error()))
			return
		}

		var maxTime time.Time
		var minTime time.Time
		messages := make([]*wwdb.Message, len(convo.GetMessages()))
		count := 0
		for _, rawMsg := range convo.GetMessages() {
			msgEvt, err := ww.client.ParseWebMessage(chatJID, rawMsg.GetMessage())
			if err != nil {
				ww.logger.Warn().Err(err).Str("chat_jid", chatJID.String()).Msg("dropping historical message due to parse error")
				continue
			}
			if maxTime.IsZero() || msgEvt.Info.Timestamp.After(maxTime) {
				maxTime = msgEvt.Info.Timestamp
			}
			if minTime.IsZero() || msgEvt.Info.Timestamp.Before(minTime) {
				minTime = msgEvt.Info.Timestamp
			}
			if msgEvt.Message == nil {
				msgEvt.UnwrapRaw()
			}
			message, err := wwdb.NewMessageFromEvent(*deviceID, msgEvt)
			if err != nil {
				ww.logger.Warn().Err(err).Str("chat_jid", chatJID.String()).Msg("dropping historical message")
				continue
			}
			if err = message.SaveMessageData(); err != nil {
				ww.logger.Warn().Err(err).Str("chat_jid", chatJID.String()).Msg("dropping historical message due to serialize error")
				continue
			}

			messages[count] = message
			count++
		}
		messages = messages[:count]

		if isOnDemand {
			requestInfo := ww.onDemandRequests[chatJID]
			if requestInfo != nil {
				requestInfo <- models.OnDemandRequestInfo{
					ChatJID: chatJID,
					MinTime: minTime,
				}
			}
		}

		// Update the last message time
		var convoLastMsgTime time.Time
		if convo.LastMsgTimestamp == nil || *convo.LastMsgTimestamp == 0 {
			convoLastMsgTime = time.Time{}
		} else {
			convoLastMsgTime = time.Unix(int64(*convo.LastMsgTimestamp), 0)
		}
		if maxTime.After(convoLastMsgTime) {
			convoLastMsgTime = maxTime
		}
		lastMsgUnixTs := uint64(convoLastMsgTime.Unix())
		convo.LastMsgTimestamp = &lastMsgUnixTs

		if len(messages) > 0 {
			fallbackChatName := chatJID.User
			fallbackPushName, ok := ww.pushNames[chatJID]
			if ok {
				fallbackChatName = fallbackPushName
			}

			dbConvo := wwdb.NewConversation(*deviceID, chatJID, fallbackChatName, convo)
			if err := ww.chatDB.Conversation.Put(ctx, *deviceID, dbConvo); err != nil {
				failedToSaveConversations += 1
				ww.logger.Error().Err(err).Str("chat_jid", chatJID.String()).Msg("unable to save conversation metadata")
				continue
			}
			if err := ww.chatDB.Message.Put(ctx, *deviceID, chatJID, messages); err != nil {
				failedToSaveMessages += len(messages)
				ww.logger.Error().Err(err).Str("chat_jid", chatJID.String()).Int("count", len(messages)).Msg("unable to save messages")
				continue
			} else {
				addedMessages += len(messages)

				if err := ww.chatDB.Conversation.UpdateLastMessageTimestamp(ctx, *deviceID, dbConvo.ChatJID); err != nil {
					failedToSaveConversations += 1
					ww.logger.Error().Err(err).Str("chat_jid", chatJID.String()).Msg("unable to update conversation last message timestamp")
					continue
				}
			}
		}

		// Received some unread messages, send notifications
		if len(messages) > 0 && convo.GetUnreadCount() > 0 {
			go ww.queueUnreadChatNotification(convo)
		}
	}

	if failedToSaveConversations > 0 || failedToSaveMessages > 0 {
		ww.QueueMessage(view.ErrorView, fmt.Errorf("Failed to save %v conversations and %v messages", failedToSaveConversations, failedToSaveMessages))
		return
	} else {
		ww.logger.Info().Int("added_messages", addedMessages).Msg("history sync completed")
	}
}

func (ww *WhatsWhatApp) handleContactEvent(evt *events.Contact) {
	ww.logger.Debug().Any("event", evt).Msg("contact event")
	if evt.Action == nil {
		return
	}

	if ww.contacts == nil {
		ww.contacts = make(map[types.JID]types.ContactInfo)
	}

	contact := ww.contacts[evt.JID]
	ww.logger.Debug().Str("jid", evt.JID.String()).Msg("updating contact")
	if evt.Action.FirstName != nil {
		contact.FirstName = evt.Action.GetFirstName()
	}
	if evt.Action.FullName != nil {
		contact.FullName = evt.Action.GetFullName()
	}
	ww.contacts[evt.JID] = contact
}

func (ww *WhatsWhatApp) handleCommonEvents(evt interface{}) {
	switch v := evt.(type) {
	case *events.Connected:
		ww.handleConnectedState(true)
	case *events.Disconnected:
		ww.handleConnectedState(false)
	case *events.ClientOutdated:
		ww.handleClientOutdated()
	case *events.ConnectFailure:
		ww.handleConnectFailure(v)
	case *events.HistorySync:
		ww.handleHistorySync(v)
	case *events.Message:
		ww.handleMessage(v)
	case *events.Contact:
		ww.handleContactEvent(v)
	case *events.LoggedOut:
		ww.handleLoggedOut(v)
	case *events.DeleteChat:
		ww.handleDeleteChat(v)
	default:
		ww.logger.Debug().Type("event_type", v).Msg("unhandled event")
	}
}

func (ww *WhatsWhatApp) Initialize(ctx context.Context) error {
	sqlDb, err := sql.Open("sqlite3", "file:whatswhat.db?_foreign_keys=on")
	if err != nil {
		return err
	}

	dbLog := logging.NewWhatsmeowLogger(logging.Sub(ww.logger, "whatsmeow.database"))
	container := sqlstore.NewWithDB(sqlDb, "sqlite3", dbLog)

	ww.logInfo("upgrading whatsapp database")
	if err := container.Upgrade(ctx); err != nil {
		return err
	}

	deviceStore, err := container.GetFirstDevice(ctx)
	if err != nil {
		return err
	}
	clientLog := logging.NewWhatsmeowLogger(logging.Sub(ww.logger, "whatsmeow.client"))
	wrappedDb, err := dbutil.NewWithDB(sqlDb, "sqlite3")
	if err != nil {
		return err
	}

	chatDbLog := logging.Sub(ww.logger, "chatdb")
	chatDb := wwdb.New(wrappedDb, chatDbLog)
	ww.chatDB = chatDb
	ww.conversationRepo = storeadapter.NewConversationRepo(chatDb)
	ww.messageRepo = storeadapter.NewMessageRepo(chatDb)
	ww.pushNameRepo = storeadapter.NewPushNameRepo(chatDb)

	ww.logInfo("upgrading chat database")
	if err := chatDb.Upgrade(ctx); err != nil {
		return err
	}

	ww.logInfo("creating whatsapp client")
	ww.client = whatsmeow.NewClient(deviceStore, clientLog)
	ww.clientPort = whatsmeowadapter.NewClientAdapter(ww.client)
	ww.client.AddEventHandler(ww.handleCommonEvents)

	ww.client.EnableAutoReconnect = true
	ww.client.AutoTrustIdentity = true

	// New login?
	if ww.client.Store.ID == nil {
		// initially set QR view without code
		ww.QueueMessage(view.QrView, nil)
		ww.profile.SetVisible(false)
	} else {
		// Already logged in, connect
		if err = ww.client.Connect(); err != nil {
			return err
		}
		ww.profile.SetVisible(true)
		ww.QueueMessage(view.ChatListView, nil)
	}

	return nil
}

func Run() {
	// Initialize UI
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	app := gtk.NewApplication("com.github.tiggilyboo.whatswhat", gio.ApplicationFlagsNone)
	app.ConnectActivate(func() {
		ww, err := NewWhatsWhatApp(ctx, app)
		if err != nil {
			ww.QueueMessage(view.ErrorView, err)
		} else {
			go ww.consumeMessages()

			if err == nil {
				err = ww.Initialize(ctx)
				if err != nil {
					ww.QueueMessage(view.ErrorView, err)
				}
			}
		}

		ww.window.SetVisible(true)
	})
	go func() {
		<-ctx.Done()
		glib.IdleAdd(app.Quit)
	}()
	if code := app.Run(os.Args); code > 0 {
		cancel()
		os.Exit(code)
	}
}

func main() {
	Run()
}
