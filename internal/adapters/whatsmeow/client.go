package whatsmeowadapter

import (
	"context"
	"errors"
	"time"

	"github.com/tiggilyboo/whatswhat/internal/ports"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	waSyncAction "go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

type ClientAdapter struct {
	client *whatsmeow.Client
}

func NewClientAdapter(client *whatsmeow.Client) *ClientAdapter {
	return &ClientAdapter{client: client}
}

func (a *ClientAdapter) IsConnected() bool                  { return a.client.IsConnected() }
func (a *ClientAdapter) IsLoggedIn() bool                   { return a.client.IsLoggedIn() }
func (a *ClientAdapter) Connect() error                     { return a.client.Connect() }
func (a *ClientAdapter) AddEventHandler(h func(any)) uint32 { return a.client.AddEventHandler(h) }
func (a *ClientAdapter) RemoveEventHandler(id uint32)       { a.client.RemoveEventHandler(id) }
func (a *ClientAdapter) DeviceJID() *types.JID              { return a.client.Store.ID }
func (a *ClientAdapter) PushName() string                   { return a.client.Store.PushName }

func (a *ClientAdapter) GetContact(ctx context.Context, jid types.JID) (types.ContactInfo, error) {
	return a.client.Store.Contacts.GetContact(ctx, jid)
}

func (a *ClientAdapter) GetAllContacts(ctx context.Context) (map[types.JID]types.ContactInfo, error) {
	return a.client.Store.Contacts.GetAllContacts(ctx)
}

func (a *ClientAdapter) GetGroupInfo(ctx context.Context, j types.JID) (*types.GroupInfo, error) {
	return a.client.GetGroupInfo(ctx, j)
}

func (a *ClientAdapter) GetNewsletterName(ctx context.Context, j types.JID) (string, error) {
	info, err := a.client.GetNewsletterInfo(ctx, j)
	if err != nil {
		return "", err
	}
	return info.ThreadMeta.Name.Text, nil
}

func (a *ClientAdapter) GetUserInfo(ctx context.Context, j []types.JID) (map[types.JID]types.UserInfo, error) {
	return a.client.GetUserInfo(ctx, j)
}

func (a *ClientAdapter) IsOnWhatsApp(ctx context.Context, u []string) ([]types.IsOnWhatsAppResponse, error) {
	return a.client.IsOnWhatsApp(ctx, u)
}

func (a *ClientAdapter) GetProfilePictureInfo(ctx context.Context, j types.JID, p *ports.ProfilePictureParams) (*ports.ProfilePictureInfo, error) {
	params := &whatsmeow.GetProfilePictureParams{}
	if p != nil {
		params.Preview = p.Preview
		params.IsCommunity = p.IsCommunity
	}
	info, err := a.client.GetProfilePictureInfo(ctx, j, params)
	if err != nil {
		if errors.Is(err, whatsmeow.ErrProfilePictureNotSet) {
			return nil, ports.ErrProfilePictureNotSet
		}
		return nil, err
	}
	return &ports.ProfilePictureInfo{URL: info.URL}, nil
}

func (a *ClientAdapter) GetQRChannel(ctx context.Context) (<-chan ports.QRItem, error) {
	in, err := a.client.GetQRChannel(ctx)
	if err != nil {
		return nil, err
	}
	out := make(chan ports.QRItem)
	go func() {
		defer close(out)
		for item := range in {
			select {
			case <-ctx.Done():
				return
			case out <- ports.QRItem{Event: item.Event, Code: item.Code, Error: item.Error}:
			}
		}
	}()
	return out, nil
}

func (a *ClientAdapter) Download(ctx context.Context, m any) ([]byte, error) {
	d, ok := m.(whatsmeow.DownloadableMessage)
	if !ok {
		return nil, errors.New("media is not downloadable")
	}
	return a.client.Download(ctx, d)
}

func (a *ClientAdapter) SendText(ctx context.Context, j types.JID, text string) (types.MessageID, time.Time, error) {
	msg := &waE2E.Message{Conversation: &text}
	sendRes, err := a.client.SendMessage(ctx, j, msg)
	if err != nil {
		return "", time.Time{}, err
	}
	return sendRes.ID, sendRes.Timestamp, nil
}

func (a *ClientAdapter) RequestHistory(ctx context.Context, chatJID types.JID, count int) (types.MessageID, error) {
	if a.client.Store.ID == nil {
		return "", errors.New("device JID unavailable")
	}
	info := &types.MessageInfo{
		MessageSource: types.MessageSource{
			Chat:     chatJID,
			Sender:   *a.client.Store.ID,
			IsGroup:  chatJID.Server == types.GroupServer,
			IsFromMe: false,
		},
		ID:        a.client.GenerateMessageID(),
		Timestamp: time.Now(),
	}
	histReq := a.client.BuildHistorySyncRequest(info, count)
	extraReq := whatsmeow.SendRequestExtra{Peer: true, ID: info.ID}
	histRes, err := a.client.SendMessage(ctx, chatJID, histReq, extraReq)
	if err != nil {
		return "", err
	}
	return histRes.ID, nil
}

func (a *ClientAdapter) MarkConversationRead(ctx context.Context, chatJID types.JID, lastMessageTimestamp time.Time, read bool) error {
	if lastMessageTimestamp.IsZero() {
		lastMessageTimestamp = time.Now()
	}
	mutationInfo := appstate.MutationInfo{
		Index:   []string{appstate.IndexMarkChatAsRead, chatJID.String()},
		Version: 3,
		Value: &waSyncAction.SyncActionValue{
			MarkChatAsReadAction: &waSyncAction.MarkChatAsReadAction{
				Read: proto.Bool(read),
				MessageRange: &waSyncAction.SyncActionMessageRange{
					LastMessageTimestamp: proto.Int64(lastMessageTimestamp.Unix()),
				},
			},
		},
	}
	patchInfo := appstate.PatchInfo{Type: appstate.WAPatchRegularLow, Mutations: []appstate.MutationInfo{mutationInfo}}
	return a.client.SendAppState(ctx, patchInfo)
}
