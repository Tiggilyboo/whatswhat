package main

import (
	"database/sql"
	"time"

	"github.com/rs/zerolog"
	"github.com/tiggilyboo/whatswhat/db"
	storeadapter "github.com/tiggilyboo/whatswhat/internal/adapters/store"
	whatsmeowadapter "github.com/tiggilyboo/whatswhat/internal/adapters/whatsmeow"
	internalapp "github.com/tiggilyboo/whatswhat/internal/app"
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
	requestRegistry  *internalapp.HistoryRequestRegistry
	controller       *internalapp.Controller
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
		Application:     app,
		ctx:             ctx,
		requestRegistry: internalapp.NewHistoryRequestRegistry(),
		uiExecutor:      view.NewGLibUIExecutor(),
		logger:          logging.NewRootLogger("app"),
	}
	context.AfterFunc(ctx, ww.requestRegistry.Close)
	ww.controller = internalapp.NewController(ww.conversationRepo)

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

func (ww *WhatsWhatApp) ShowError(err error) {
	ww.showConnectionError(err)
}

func (ww *WhatsWhatApp) ShowProtocolError(msg string) {
	ww.showProtocolError(msg)
}

func (ww *WhatsWhatApp) NavigateToQR() {
	ww.QueueMessage(view.QrView, nil)
}

func (ww *WhatsWhatApp) RefreshChatList() {
	ww.QueueMessageWithIntent(view.ChatListView, nil, view.ResponseIgnore)
}

func (ww *WhatsWhatApp) ReplaceWithChatList() {
	ww.QueueMessageWithIntent(view.ChatListView, nil, view.ResponseReplaceView)
}

func (ww *WhatsWhatApp) SetReconnectVisible(v bool) {
	ww.reconnect.SetVisible(v)
}

func (ww *WhatsWhatApp) SetProfileVisible(v bool) {
	ww.profile.SetVisible(v)
}

func (ww *WhatsWhatApp) ClearHistory() {
	ww.ui.history.Clear()
}

func (ww *WhatsWhatApp) IsChatListVisible() bool {
	return ww.ui.history.Peek() == view.ChatListView
}

func (ww *WhatsWhatApp) IsChatVisibleFor(chatJID types.JID) bool {
	if ww.ui.history.Peek() != view.ChatView {
		return false
	}
	member := ww.ui.members[view.ChatView]
	if member == nil {
		return false
	}
	chatView, ok := member.(*view.ChatUiView)
	if !ok {
		return false
	}
	return chatView.ChatJID().String() == chatJID.String()
}

func (ww *WhatsWhatApp) handleClientOutdated() {
	ww.logger.Error().Str("event", "client_outdated").Msg("client outdated")
	ww.controller.HandleClientOutdated(ww)
}

func (ww *WhatsWhatApp) handleConnectFailure(evt *events.ConnectFailure) {
	if evt == nil {
		return
	}

	ww.logger.Error().
		Int("reason_code", int(evt.Reason)).
		Str("reason_text", evt.Reason.String()).
		Str("message", evt.Message).
		Msg("connect failure")

	ww.controller.HandleConnectFailure(evt, ww)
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

	ctx, cancel := context.WithTimeout(ww.ctx, 2*time.Second)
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
	histRes, err := client.RequestHistory(ctx, chatJID, count)
	if err != nil {
		if ctx.Err() == nil {
			info := models.OnDemandRequestInfo{
				ChatJID: chatJID,
				Error:   err,
			}
			feedback <- info

			ww.requestRegistry.Cancel(chatJID)
		}

		ww.logger.Error().Err(err).Str("chat_jid", chatJID.String()).Msg("error sending history request")
		return
	}

	ww.logger.Info().Any("history_request_response", histRes).Str("chat_jid", chatJID.String()).Msg("sent history request")

	// Don't send success feedback until we've received the response from history sync!
	ww.requestRegistry.Register(chatJID, func(info internalapp.RequestInfo) {
		if info == nil {
			return
		}
		select {
		case feedback <- info:
		default:
		}
	})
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
	waitTimeout, cancel := context.WithTimeout(ww.ctx, 3*time.Second)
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
				decision := internalapp.DecideNavigation(response, msg.Identifier, ww.ui.history)
				if decision.UpdateOverlay {
					member = ww.getUiView(decision.TargetView)
					ww.updateOverlayUiView(decision.TargetView, member, decision.WaitDone)
					return
				}
				member = ww.getUiView(decision.TargetView)
				ww.updateCurrentUiView(decision.TargetView, member, decision.ChangeVisibleChild, decision.PushHistory, decision.WaitDone)
				if decision.RefreshChatList {
					ww.QueueMessageWithIntent(decision.TargetView, nil, view.ResponseIgnore)
				}
				if decision.RestartQR {
					ww.QueueMessage(view.QrView, nil)
				}
				if response == view.ResponseBackView {
					ww.logger.Debug().Any("from", decision.LastView).Any("to", decision.TargetView).Int("remaining", ww.ui.history.Len()).Msg("went back in view history")
				}
				if response == view.ResponseReplaceView {
					ww.logger.Debug().Any("from", decision.LastView).Any("to", decision.TargetView).Msg("replaced view")
				}
			})
		}
	}
}

func (ww *WhatsWhatApp) handleConnectedState(connected bool) {
	ww.logger.Info().Bool("connected", connected).Msg("connection state changed")
	state := &internalapp.SessionState{
		Connected: ww.connected,
		Contacts:  ww.contacts,
		PushNames: ww.pushNames,
	}
	err := ww.controller.HandleConnectedState(ww.ctx, connected, ww.client.IsLoggedIn(), state, ww,
		func(ctx context.Context) (map[types.JID]types.ContactInfo, error) {
			return ww.clientPort.GetAllContacts(ctx)
		},
		func(context.Context) (map[types.JID]string, error) {
			return ww.GetPushNames()
		},
	)
	if err != nil {
		ww.QueueMessage(view.ErrorView, err)
		return
	}
	ww.connected = state.Connected
	ww.contacts = state.Contacts
	ww.pushNames = state.PushNames
	ww.logger.Info().Int("contacts", len(ww.contacts)).Int("push_names", len(ww.pushNames)).Msg("session state updated")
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
		ctx, cancel := context.WithTimeout(ww.ctx, time.Second)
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
	deviceJID := ww.GetDeviceJID()
	if deviceJID == nil {
		ww.QueueMessage(view.ErrorView, fmt.Errorf("device JID unavailable"))
		return
	}
	err := internalapp.HandleMessageEvent(ww.ctx, evt, internalapp.MessageHandlerDeps{
		DeviceJID:        *deviceJID,
		ConversationRepo: ww.conversationRepo,
		MessageRepo:      ww.messageRepo,
		IsChatVisibleFor: ww.IsChatVisibleFor,
		QueueNotification: func(evt *events.Message) {
			ww.queueMessageNotification(evt)
		},
	})
	if err != nil {
		ww.QueueMessage(view.ErrorView, err)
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
	ww.handleConnectedState(false)
	ww.controller.HandleLoggedOut(evt, ww)
	if evt != nil && evt.Reason.IsLoggedOut() {
		go ww.ClearChatDatabase()
	}
}

func (ww *WhatsWhatApp) handleDeleteChat(evt *events.DeleteChat) {
	ww.logger.Info().Str("chat_jid", evt.JID.String()).Any("action", evt.Action).Msg("delete chat event")
	ctx, cancel := context.WithCancel(ww.ctx)
	defer cancel()
	if err := ww.controller.HandleDeleteChat(ctx, evt, ww.connected, ww.GetDeviceJID(), ww, ww); err != nil {
		ww.QueueMessage(view.ErrorView, fmt.Errorf("Unable to delete chat: %s", err.Error()))
	}
}

func (ww *WhatsWhatApp) ClearChatDatabase() {
	ctx, cancel := context.WithTimeout(ww.ctx, 3*time.Second)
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

	ctx, cancel := context.WithCancel(ww.ctx)
	context.AfterFunc(ctx, func() {
		ww.QueueMessageWithIntent(view.ChatListView, nil, view.ResponseReplaceView)
	})
	defer cancel()

	deviceID := ww.client.Store.ID
	if deviceID == nil {
		ww.QueueMessage(view.ErrorView, fmt.Errorf("unable to handle history sync, device JID unavailable"))
		return
	}
	if ww.pushNames == nil {
		ww.pushNames = make(map[types.JID]string)
	}

	addedMessages, err := internalapp.ProcessHistorySync(ctx, evt, internalapp.HistorySyncDeps{
		DeviceJID:        *deviceID,
		PushNames:        ww.pushNames,
		ParseWebMessage:  ww.client.ParseWebMessage,
		ConversationRepo: ww.conversationRepo,
		MessageRepo:      ww.messageRepo,
		PushNameRepo:     ww.pushNameRepo,
		RequestRegistry:  ww.requestRegistry,
		QueueUnreadNotification: func(convo *waHistorySync.Conversation) {
			ww.queueUnreadChatNotification(convo)
		},
	})
	if err != nil {
		ww.QueueMessage(view.ErrorView, err)
		return
	}
	ww.logger.Info().Int("added_messages", addedMessages).Msg("history sync completed")
}

func (ww *WhatsWhatApp) handleContactEvent(evt *events.Contact) {
	ww.logger.Debug().Any("event", evt).Msg("contact event")
	ww.contacts = ww.controller.HandleContactEvent(evt, ww.contacts)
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
	ww.controller = internalapp.NewController(ww.conversationRepo)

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
