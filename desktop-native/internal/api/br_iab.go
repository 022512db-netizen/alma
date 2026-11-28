package api

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// The in-app browser host bridge (server-patches/iab-native-host.patch,
// electron/iab-native-host.ts): the app dials /ws/iab-host and the server
// forwards `alma iab` (/api/iab/*) to it while Electron has no <webview>
// bound.
//
//	server -> host : {type:'welcome', version, engine}
//	                 {type:'request', id, op, body}
//	host -> server : {type:'hello', targets} | {type:'targets', targets}
//	                 {type:'response', id, status, body}
//
// A server without the route accepts the upgrade and says nothing (the
// ws server takes every path), so the bridge counts as live only once the
// welcome arrived; until then the host keeps redialing slowly.

// BrIabHostPath is the host socket's path.
const BrIabHostPath = "/ws/iab-host"

// BrIabTarget is one bound in-app browser, as `alma iab status` lists it.
type BrIabTarget struct {
	WorkspaceID string `json:"workspaceId"`
	URL         string `json:"url"`
	Title       string `json:"title,omitempty"`
	Env         string `json:"env,omitempty"`
}

// BrIabRequest is one forwarded /api/iab/<Op> call.
type BrIabRequest struct {
	ID   string          `json:"id"`
	Op   string          `json:"op"`
	Body json.RawMessage `json:"body"`
}

// BrIabHost keeps the host socket open. OnWelcome and OnRequest run on
// the socket goroutine; OnRequest's answer is sent back as the response
// (it may block: each request runs on its own goroutine).
type BrIabHost struct {
	URL       string
	OnWelcome func(engine string)
	OnRequest func(r BrIabRequest) (status int, body any)
	OnState   func(live bool)
	K3OnLive  func(m K3LiveIn) // k3_iablive.go: the phone's live browser
	// SlRtcCodecs and SlOnRtc: sl_rtcbridge.go, the WebRTC bridge.
	SlRtcCodecs func() []string
	SlOnRtc     func(m json.RawMessage)
	// SlRtcVirtualDisplay says whether the bridge makes the display at the
	// phone's shape (app/sl_vdisplay.go); ready says so as virtualDisplay.
	SlRtcVirtualDisplay func() bool

	mu      sync.Mutex
	conn    *websocket.Conn
	live    bool
	targets []BrIabTarget
	sent    string // the targets JSON last sent
	cancel  context.CancelFunc
}

// Live reports whether the server answered with a welcome.
func (h *BrIabHost) Live() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.live
}

// Run connects until ctx is done.
func (h *BrIabHost) Run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	h.mu.Lock()
	h.cancel = cancel
	h.mu.Unlock()
	backoff := time.Second
	for ctx.Err() == nil {
		welcomed := h.session(ctx)
		h.setLive(false)
		if ctx.Err() != nil {
			return
		}
		if welcomed {
			backoff = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func (h *BrIabHost) setLive(v bool) {
	h.mu.Lock()
	changed := h.live != v
	h.live = v
	if !v {
		h.conn, h.sent = nil, ""
	}
	h.mu.Unlock()
	if changed && h.OnState != nil {
		h.OnState(v)
	}
}

// session runs one connection; it reports whether a welcome came.
func (h *BrIabHost) session(ctx context.Context) bool {
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	c, _, err := websocket.Dial(dctx, h.URL, nil)
	cancel()
	if err != nil {
		return false
	}
	defer c.CloseNow()
	c.SetReadLimit(64 << 20)
	// No welcome in 5s: the server has no host route; drop and retry later.
	wctx, wcancel := context.WithTimeout(ctx, 5*time.Second)
	_, data, err := c.Read(wctx)
	wcancel()
	if err != nil {
		return false
	}
	var w struct {
		Type   string `json:"type"`
		Engine string `json:"engine"`
	}
	if json.Unmarshal(data, &w) != nil || w.Type != "welcome" {
		return false
	}
	if h.OnWelcome != nil {
		h.OnWelcome(w.Engine)
	}
	h.mu.Lock()
	h.conn = c
	targets := h.targets
	h.mu.Unlock()
	h.setLive(true)
	h.write(ctx, c, map[string]any{"type": "hello", "targets": brIabNonNil(targets)})
	h.mu.Lock()
	if b, err := json.Marshal(brIabNonNil(targets)); err == nil {
		h.sent = string(b)
	}
	h.mu.Unlock()
	defer h.slRtcDown() // sl_rtcbridge.go
	h.slRtcHello(ctx, c)
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			return true
		}
		var r struct {
			Type string `json:"type"`
			BrIabRequest
		}
		if json.Unmarshal(data, &r) == nil && h.k3LiveIn(r.Type, data) { // k3_iablive.go
			continue
		}
		if r.Type == "rtc_bridge" {
			h.slRtcIn(data)
			continue
		}
		if json.Unmarshal(data, &r) != nil || r.Type != "request" || r.ID == "" {
			continue
		}
		go func(req BrIabRequest) {
			status, body := 500, any(map[string]any{"error": "no in-app browser host"})
			if h.OnRequest != nil {
				status, body = h.OnRequest(req)
			}
			h.write(ctx, c, map[string]any{"type": "response", "id": req.ID, "status": status, "body": body})
		}(r.BrIabRequest)
	}
}

func (h *BrIabHost) write(ctx context.Context, c *websocket.Conn, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_ = c.Write(wctx, websocket.MessageText, b)
}

// SetTargets publishes the bound browsers; it sends only on a change.
func (h *BrIabHost) SetTargets(ctx context.Context, targets []BrIabTarget) {
	targets = brIabNonNil(targets)
	b, err := json.Marshal(targets)
	if err != nil {
		return
	}
	h.mu.Lock()
	h.targets = targets
	c := h.conn
	if c == nil || h.sent == string(b) {
		h.mu.Unlock()
		return
	}
	h.sent = string(b)
	h.mu.Unlock()
	go h.write(ctx, c, map[string]any{"type": "targets", "targets": targets})
}

// Close stops the host.
func (h *BrIabHost) Close() {
	h.mu.Lock()
	if h.cancel != nil {
		h.cancel()
	}
	h.mu.Unlock()
}

func brIabNonNil(t []BrIabTarget) []BrIabTarget {
	if t == nil {
		return []BrIabTarget{}
	}
	return t
}

// BrIabHostInfo is GET /api/iab/host (the patch's probe).
func (c *Client) BrIabHostInfo(ctx context.Context) (connected bool, targets []BrIabTarget, err error) {
	var out struct {
		Connected bool          `json:"connected"`
		Targets   []BrIabTarget `json:"targets"`
	}
	err = c.do(ctx, "GET", "/api/iab/host", nil, &out)
	return out.Connected, out.Targets, err
}
