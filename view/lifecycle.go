package view

import (
	"context"
	"sync"
	"time"
)

type Lifecycle struct {
	lock   sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
}

func NewLifecycle() *Lifecycle {
	ctx, cancel := context.WithCancel(context.Background())
	return &Lifecycle{
		ctx:    ctx,
		cancel: cancel,
	}
}

func (l *Lifecycle) Context() context.Context {
	l.lock.Lock()
	defer l.lock.Unlock()
	return l.ctx
}

func (l *Lifecycle) Done() <-chan struct{} {
	return l.Context().Done()
}

func (l *Lifecycle) Close() {
	l.lock.Lock()
	defer l.lock.Unlock()
	if l.cancel != nil {
		l.cancel()
	}
}

func (l *Lifecycle) Reset() context.Context {
	return l.ResetFrom(context.Background())
}

func (l *Lifecycle) ResetFrom(parent context.Context) context.Context {
	l.lock.Lock()
	defer l.lock.Unlock()
	if l.cancel != nil {
		l.cancel()
	}
	l.ctx, l.cancel = context.WithCancel(parent)
	return l.ctx
}

func (l *Lifecycle) ResetTimeout(d time.Duration) context.Context {
	l.lock.Lock()
	defer l.lock.Unlock()
	if l.cancel != nil {
		l.cancel()
	}
	l.ctx, l.cancel = context.WithTimeout(context.Background(), d)
	return l.ctx
}
