package api

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/coder/websocket"
)

// The phone's live browser over the host socket
// (server-patches/iab-live-host.patch, electron/iab-live-host.ts): while
// the host is connected the server relays each phone's /ws/iab/<threadId>
// socket here instead of to Electron's iab-live.ts.
//
//	server -> host : {type:'live_open', sid, threadId, workspaceId}
//	                 {type:'live', sid, msg}   // phone -> mac
//	                 {type:'live_close', sid}
//	host -> server : {type:'live', sid, msg}   // mac -> phone

// K3LiveIn is one live_* message from the server.
type K3LiveIn struct {
	Type        string          `json:"type"`
	Sid         string          `json:"sid"`
	ThreadID    string          `json:"threadId"`
	WorkspaceID string          `json:"workspaceId"`
	Msg         json.RawMessage `json:"msg"`
}

// k3LiveIn hands a live_* message to K3OnLive (from session's read loop,
// in order); it reports whether the message was one.
func (h *BrIabHost) k3LiveIn(typ string, data []byte) bool {
	switch typ {
	case "live_open", "live", "live_close":
	default:
		return false
	}
	var m K3LiveIn
	if h.K3OnLive == nil || json.Unmarshal(data, &m) != nil || m.Sid == "" {
		return true
	}
	h.K3OnLive(m)
	return true
}

// K3SendLive sends one mac -> phone message to the phone socket sid. It
// blocks until written, so a caller sending frames paces itself.
func (h *BrIabHost) K3SendLive(ctx context.Context, sid string, msg any) error {
	h.mu.Lock()
	c := h.conn
	h.mu.Unlock()
	if c == nil {
		return errors.New("host not connected")
	}
	b, err := json.Marshal(map[string]any{"type": "live", "sid": sid, "msg": msg})
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return c.Write(wctx, websocket.MessageText, b)
}
