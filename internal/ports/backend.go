package ports

import (
	"context"
	"errors"
	"time"

	"go.mau.fi/whatsmeow/types"
)

var ErrProfilePictureNotSet = errors.New("profile picture not set")

type ProfilePictureParams struct {
	Preview     bool
	IsCommunity bool
}

type ProfilePictureInfo struct {
	URL string
}

type QRItem struct {
	Event string
	Code  string
	Error error
}

type SessionPort interface {
	IsConnected() bool
	IsLoggedIn() bool
	Connect() error
	AddEventHandler(func(any)) uint32
	RemoveEventHandler(uint32)
	DeviceJID() *types.JID
	PushName() string
}

type ContactsPort interface {
	GetContact(context.Context, types.JID) (types.ContactInfo, error)
	GetAllContacts(context.Context) (map[types.JID]types.ContactInfo, error)
	GetGroupInfo(context.Context, types.JID) (*types.GroupInfo, error)
	GetNewsletterName(context.Context, types.JID) (string, error)
}

type ProfilePort interface {
	GetUserInfo(context.Context, []types.JID) (map[types.JID]types.UserInfo, error)
	IsOnWhatsApp(context.Context, []string) ([]types.IsOnWhatsAppResponse, error)
	GetProfilePictureInfo(context.Context, types.JID, *ProfilePictureParams) (*ProfilePictureInfo, error)
}

type QRPort interface {
	GetQRChannel(context.Context) (<-chan QRItem, error)
}

type MessagingPort interface {
	Download(context.Context, any) ([]byte, error)
	SendText(context.Context, types.JID, string) (types.MessageID, time.Time, error)
	SendHistorySyncRequest(context.Context, types.JID, *types.MessageInfo, int) (types.MessageID, error)
	GenerateMessageID() types.MessageID
	SendAppStateMarkRead(context.Context, types.JID, time.Time, bool) error
}

type Client interface {
	SessionPort
	ContactsPort
	ProfilePort
	QRPort
	MessagingPort
}
