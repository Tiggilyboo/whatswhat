package app

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/types"
)

type fakeRequestInfo struct {
	chatJID types.JID
	err     error
}

func (f fakeRequestInfo) JID() *types.JID { return &f.chatJID }
func (f fakeRequestInfo) Err() error      { return f.err }

func TestHistoryRequestRegistryResolve(t *testing.T) {
	registry := NewHistoryRequestRegistry()
	defer registry.Close()

	chatJID := types.NewJID("chat-1", types.DefaultUserServer)
	received := make(chan RequestInfo, 1)
	registry.Register(chatJID, func(info RequestInfo) {
		received <- info
	})

	registry.Resolve(chatJID, fakeRequestInfo{chatJID: chatJID})

	select {
	case info := <-received:
		if info == nil || info.JID() == nil || info.JID().String() != chatJID.String() {
			t.Fatalf("unexpected info delivered: %#v", info)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for resolved request info")
	}
}

func TestHistoryRequestRegistryCancel(t *testing.T) {
	registry := NewHistoryRequestRegistry()
	defer registry.Close()

	chatJID := types.NewJID("chat-2", types.DefaultUserServer)
	received := make(chan RequestInfo, 1)
	registry.Register(chatJID, func(info RequestInfo) {
		received <- info
	})

	registry.Cancel(chatJID)
	registry.Resolve(chatJID, fakeRequestInfo{chatJID: chatJID})

	select {
	case <-received:
		t.Fatal("did not expect callback after cancel")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestHistoryRequestRegistryConcurrentRegisterResolve(t *testing.T) {
	registry := NewHistoryRequestRegistry()
	defer registry.Close()

	const n = 20
	var wg sync.WaitGroup
	wg.Add(n)
	for i := range n {
		i := i
		go func() {
			defer wg.Done()
			chat := types.NewJID(fmt.Sprintf("chat-%d", i), types.DefaultUserServer)
			done := make(chan struct{}, 1)
			registry.Register(chat, func(info RequestInfo) {
				if info != nil {
					done <- struct{}{}
				}
			})
			registry.Resolve(chat, fakeRequestInfo{chatJID: chat})
			select {
			case <-done:
			case <-time.After(300 * time.Millisecond):
				t.Errorf("timed out waiting for resolve for %s", chat)
			}
		}()
	}
	wg.Wait()
}

func TestHistoryRequestRegistryNonBlockingDelivery(t *testing.T) {
	registry := NewHistoryRequestRegistry()
	defer registry.Close()

	chatJID := types.NewJID("chat-drop", types.DefaultUserServer)
	blocked := make(chan struct{})
	registry.Register(chatJID, func(RequestInfo) {
		<-blocked
	})
	done := make(chan struct{}, 1)
	go func() {
		registry.Resolve(chatJID, fakeRequestInfo{chatJID: chatJID})
		done <- struct{}{}
	}()
	select {
	case <-done:
	case <-time.After(300 * time.Millisecond):
		t.Fatal("resolve should not block even if delivery blocks")
	}
	close(blocked)
}
