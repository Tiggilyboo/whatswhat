package app

import (
	"go.mau.fi/whatsmeow/types"
)

type RequestInfo interface {
	JID() *types.JID
	Err() error
}

type registryCmd interface{}

type registerCmd struct {
	chatJID types.JID
	deliver func(RequestInfo)
}

type resolveCmd struct {
	chatJID types.JID
	info    RequestInfo
}

type cancelCmd struct {
	chatJID types.JID
}

type closeCmd struct{}

// HistoryRequestRegistry owns on-demand history request feedback channels.
// It is actor-owned to avoid shared map races between request and sync handlers.
type HistoryRequestRegistry struct {
	cmds chan registryCmd
}

func NewHistoryRequestRegistry() *HistoryRequestRegistry {
	r := &HistoryRequestRegistry{
		cmds: make(chan registryCmd),
	}
	go r.run()
	return r
}

func (r *HistoryRequestRegistry) Register(chatJID types.JID, deliver func(RequestInfo)) {
	if r == nil {
		return
	}
	r.cmds <- registerCmd{
		chatJID: chatJID,
		deliver: deliver,
	}
}

func (r *HistoryRequestRegistry) Resolve(chatJID types.JID, info RequestInfo) {
	if r == nil {
		return
	}
	r.cmds <- resolveCmd{chatJID: chatJID, info: info}
}

func (r *HistoryRequestRegistry) Cancel(chatJID types.JID) {
	if r == nil {
		return
	}
	r.cmds <- cancelCmd{chatJID: chatJID}
}

func (r *HistoryRequestRegistry) Close() {
	if r == nil {
		return
	}
	r.cmds <- closeCmd{}
}

func (r *HistoryRequestRegistry) run() {
	requests := make(map[types.JID]func(RequestInfo))
	for cmd := range r.cmds {
		switch msg := cmd.(type) {
		case registerCmd:
			requests[msg.chatJID] = msg.deliver
		case resolveCmd:
			deliver := requests[msg.chatJID]
			delete(requests, msg.chatJID)
			if deliver == nil || msg.info == nil {
				continue
			}
			go deliver(msg.info)
		case cancelCmd:
			delete(requests, msg.chatJID)
		case closeCmd:
			return
		}
	}
}
