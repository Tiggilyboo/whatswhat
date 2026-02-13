package models

import (
	"testing"
	"time"

	"go.mau.fi/whatsmeow/types"
)

func TestGetConversationModelGroupMembersDetailed(t *testing.T) {
	selfJID := types.NewJID("self", types.DefaultUserServer)
	member1 := types.NewJID("member-1", types.DefaultUserServer)
	member2 := types.NewJID("member-2", types.DefaultUserServer)
	groupJID := types.NewJID("group-1", types.GroupServer)

	contacts := map[types.JID]types.ContactInfo{}
	pushNames := map[types.JID]string{
		member1: "Member One",
		member2: "Member Two",
	}

	source := fakeConversationInfoSource{
		selfJID:      &selfJID,
		selfPushName: "Me",
		groupInfoFn: func(chatJID types.JID) (*types.GroupInfo, error) {
			if chatJID != groupJID {
				t.Fatalf("unexpected chat JID: %v", chatJID)
			}
			return &types.GroupInfo{Participants: []types.GroupParticipant{{JID: member1}, {JID: member2}}}, nil
		},
	}

	model, err := GetConversationModel(source, contacts, pushNames, groupJID, "Group", 0, time.Now(), true)
	if err != nil {
		t.Fatalf("GetConversationModel returned error: %v", err)
	}
	if len(model.Members) != 2 {
		t.Fatalf("expected 2 group members, got %d", len(model.Members))
	}
	if model.Members[0].JID != member1 || model.Members[0].PushName != "Member One" {
		t.Fatalf("unexpected first member: %+v", model.Members[0])
	}
	if model.Members[1].JID != member2 || model.Members[1].PushName != "Member Two" {
		t.Fatalf("unexpected second member: %+v", model.Members[1])
	}
}

type fakeConversationInfoSource struct {
	selfJID      *types.JID
	selfPushName string
	groupInfoFn  func(types.JID) (*types.GroupInfo, error)
}

func (f fakeConversationInfoSource) DeviceJID() *types.JID { return f.selfJID }
func (f fakeConversationInfoSource) PushName() string {
	return f.selfPushName
}
func (f fakeConversationInfoSource) GetContact(types.JID) (types.ContactInfo, error) {
	return types.ContactInfo{}, nil
}
func (f fakeConversationInfoSource) GetGroupInfo(jid types.JID) (*types.GroupInfo, error) {
	return f.groupInfoFn(jid)
}
func (f fakeConversationInfoSource) GetNewsletterName(types.JID) (string, error) {
	return "", nil
}
