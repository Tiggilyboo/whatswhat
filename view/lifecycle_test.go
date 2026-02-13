package view

import (
	"context"
	"testing"
	"time"
)

func TestLifecycleStartsAlive(t *testing.T) {
	l := NewLifecycle()
	select {
	case <-l.Done():
		t.Fatal("lifecycle should be alive")
	default:
	}
}

func TestLifecycleCloseCancels(t *testing.T) {
	l := NewLifecycle()
	l.Close()
	select {
	case <-l.Done():
	default:
		t.Fatal("expected lifecycle to be closed")
	}

	// idempotent
	l.Close()
}

func TestLifecycleResetTimeoutReplacesPrevious(t *testing.T) {
	l := NewLifecycle()

	oldCtx := l.ResetTimeout(10 * time.Millisecond)
	newCtx := l.ResetTimeout(100 * time.Millisecond)

	if oldCtx.Err() == nil {
		t.Fatal("expected previous context to be canceled")
	}
	if newCtx.Err() != nil {
		t.Fatalf("expected latest context to be active, got %v", newCtx.Err())
	}
}

func TestLifecycleResetFromParent(t *testing.T) {
	l := NewLifecycle()
	parent, cancel := context.WithCancel(context.Background())
	l.ResetFrom(parent)
	cancel()

	select {
	case <-l.Done():
	case <-time.After(200 * time.Millisecond):
		t.Fatal("expected lifecycle to close when parent closes")
	}
}
