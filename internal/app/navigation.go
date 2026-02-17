package app

import "github.com/tiggilyboo/whatswhat/view"

type NavigationHistory interface {
	Pop() view.Message
	Peek() view.Message
	Len() int
}

type NavigationDecision struct {
	TargetView         view.Message
	LastView           view.Message
	ChangeVisibleChild bool
	PushHistory        bool
	WaitDone           bool
	UpdateOverlay      bool
	RefreshChatList    bool
	RestartQR          bool
}

func DecideNavigation(response view.Response, requested view.Message, history NavigationHistory) NavigationDecision {
	decision := NavigationDecision{TargetView: requested}
	switch response {
	case view.ResponseIgnore:
		decision.ChangeVisibleChild = false
		decision.PushHistory = false
		decision.WaitDone = false
	case view.ResponseBackView:
		decision.LastView = history.Pop()
		current := history.Peek()
		if current == view.Undefined {
			current = view.ChatListView
		}
		decision.TargetView = current
		decision.ChangeVisibleChild = true
		decision.PushHistory = false
		decision.WaitDone = true
		decision.RefreshChatList = current == view.ChatListView
		decision.RestartQR = current == view.QrView
	case view.ResponseReplaceView:
		decision.LastView = history.Pop()
		decision.ChangeVisibleChild = true
		decision.PushHistory = true
		decision.WaitDone = true
	case view.ResponsePushView:
		sameView := history.Len() > 0 && history.Peek() == requested
		decision.ChangeVisibleChild = true
		decision.PushHistory = !sameView
		decision.WaitDone = !sameView
	case view.ResponseOverlay:
		decision.UpdateOverlay = true
		decision.WaitDone = true
	}
	return decision
}
