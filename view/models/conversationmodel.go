package models

import (
	"fmt"
	"time"

	"go.mau.fi/whatsmeow/types"
)

type ConversationInfoSource interface {
	DeviceJID() *types.JID
	PushName() string
	GetContact(types.JID) (types.ContactInfo, error)
	GetGroupInfo(types.JID) (*types.GroupInfo, error)
	GetNewsletterName(types.JID) (string, error)
}

type ConversationMemberModel struct {
	JID       types.JID
	FirstName string
	FullName  string
	PushName  string
}

type ConversationModel struct {
	ChatJID              types.JID
	Name                 string
	Members              []ConversationMemberModel
	UnreadCount          uint
	LastMessageTimestamp time.Time
}

func ResolveMember(source ConversationInfoSource, contacts map[types.JID]types.ContactInfo, pushNames map[types.JID]string, contactJID types.JID) ConversationMemberModel {
	nonAdJid := contactJID.ToNonAD()
	var member *ConversationMemberModel

	self := source.DeviceJID()
	if self != nil && contactJID == *self {
		member = &ConversationMemberModel{
			JID:       contactJID,
			FirstName: source.PushName(),
			FullName:  source.PushName(),
			PushName:  source.PushName(),
		}
	} else if pushName, ok := pushNames[nonAdJid]; ok {
		member = &ConversationMemberModel{
			JID:       contactJID,
			FirstName: pushName,
			FullName:  pushName,
			PushName:  pushName,
		}
	} else {
		otherContact, ok := contacts[nonAdJid]
		if !ok {
			var err error
			otherContact, err = source.GetContact(nonAdJid)
			if err == nil {
				contacts[nonAdJid] = otherContact
				ok = true
			}
		}
		if ok {
			member = &ConversationMemberModel{
				JID:       contactJID,
				FirstName: otherContact.FirstName,
				FullName:  otherContact.FullName,
				PushName:  otherContact.PushName,
			}
		}

	}
	if member == nil {
		member = &ConversationMemberModel{
			JID:       contactJID,
			FirstName: contactJID.User,
			FullName:  contactJID.User,
			PushName:  contactJID.User,
		}
	}

	return *member
}

func GetConversationModel(source ConversationInfoSource, contacts map[types.JID]types.ContactInfo, pushNames map[types.JID]string, chatJID types.JID, chatName string, unread uint, lastMessageTime time.Time, detailed bool) (*ConversationModel, error) {
	var members []ConversationMemberModel
	switch chatJID.Server {
	case types.DefaultUserServer:
		if detailed {
			members = make([]ConversationMemberModel, 2)
			members[0] = ResolveMember(source, contacts, pushNames, chatJID)
			selfJID := source.DeviceJID()
			if selfJID != nil {
				members[1] = ResolveMember(source, contacts, pushNames, *selfJID)
			}
		}
	case types.NewsletterServer:
		if detailed {
			name, err := source.GetNewsletterName(chatJID)
			if err != nil {
				return nil, err
			}
			chatName = name
		}
		members = []ConversationMemberModel{}

	case types.GroupServer:

		if detailed {
			info, err := source.GetGroupInfo(chatJID)
			if err != nil {
				return nil, err
			}
			members = make([]ConversationMemberModel, len(info.Participants))
			groupParticipants := info.Participants
			for i, p := range groupParticipants {
				members[i] = ResolveMember(source, contacts, pushNames, p.JID)
			}
		}

	default:
		return nil, fmt.Errorf("unsupported server %s", chatJID.Server)
	}

	return &ConversationModel{
		ChatJID:              chatJID,
		Name:                 chatName,
		Members:              members,
		UnreadCount:          unread,
		LastMessageTimestamp: lastMessageTime,
	}, nil
}
