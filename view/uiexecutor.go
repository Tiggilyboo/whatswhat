package view

import "github.com/diamondburned/gotk4/pkg/glib/v2"

type UIExecutor interface {
	Post(func())
}

type GLibUIExecutor struct{}

func NewGLibUIExecutor() UIExecutor {
	return GLibUIExecutor{}
}

func (GLibUIExecutor) Post(fn func()) {
	glib.IdleAdd(fn)
}

type SyncUIExecutor struct{}

func NewSyncUIExecutor() UIExecutor {
	return SyncUIExecutor{}
}

func (SyncUIExecutor) Post(fn func()) {
	fn()
}
