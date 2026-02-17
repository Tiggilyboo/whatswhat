package app

import (
	"testing"

	"github.com/tiggilyboo/whatswhat/view"
)

type fakeHistory struct {
	items []view.Message
}

func (h *fakeHistory) Pop() view.Message {
	if len(h.items) == 0 {
		return view.Undefined
	}
	last := h.items[len(h.items)-1]
	h.items = h.items[:len(h.items)-1]
	return last
}
func (h *fakeHistory) Peek() view.Message {
	if len(h.items) == 0 {
		return view.Undefined
	}
	return h.items[len(h.items)-1]
}
func (h *fakeHistory) Len() int { return len(h.items) }

func TestDecideNavigationBackToChatListRefreshes(t *testing.T) {
	h := &fakeHistory{items: []view.Message{view.ChatListView, view.ChatView}}
	d := DecideNavigation(view.ResponseBackView, view.ChatView, h)
	if d.TargetView != view.ChatListView || !d.RefreshChatList || d.RestartQR {
		t.Fatalf("unexpected back decision: %#v", d)
	}
}

func TestDecideNavigationBackToQRRestarts(t *testing.T) {
	h := &fakeHistory{items: []view.Message{view.QrView, view.ErrorView}}
	d := DecideNavigation(view.ResponseBackView, view.ErrorView, h)
	if d.TargetView != view.QrView || !d.RestartQR {
		t.Fatalf("unexpected back decision: %#v", d)
	}
}

func TestDecideNavigationPushSameViewNoHistoryPush(t *testing.T) {
	h := &fakeHistory{items: []view.Message{view.QrView}}
	d := DecideNavigation(view.ResponsePushView, view.QrView, h)
	if d.PushHistory || d.WaitDone {
		t.Fatalf("expected same-view refresh decision, got %#v", d)
	}
}
