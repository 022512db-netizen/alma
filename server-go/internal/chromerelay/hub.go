// Package chromerelay is the Go side of the Chrome Relay
// (electron/tools/chromeRelayManager.ts and its routes in
// electron/server.ts, B37): the extension's WebSocket at /ws/browser-relay,
// the request/response bookkeeping on it, the relay token, the extension
// folder under ~/alma, and the /api/chrome-relay/* routes that drive a tab.
//
// The Go server is the only owner of the extension's socket and the token.
// Node keeps its element-level tools (click, type, read, read-dom and the
// agent's browser tools), which send their requests through
// NodeBridgePath, and a mirror of the connection state Go pushes to it.
package chromerelay

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Group is the kill-switch name.
const Group = "chrome-relay"

// WSPath is the extension's socket.
const WSPath = "/ws/browser-relay"

// NodeBridgePath is where Node's chromeRelayManager asks Go (go mode).
const NodeBridgePath = "/__alma_go/chrome-relay-node"

// RequestTimeout is REQUEST_TIMEOUT_MS.
const RequestTimeout = 30 * time.Second

// tokenKey is the settings key the token is stored under.
const tokenKey = "chromeRelayAuthToken"

// Settings is the settings row (settings.Service).
type Settings interface {
	Stored(ctx context.Context) (*jsonx.Object, error)
	Mutate(ctx context.Context, fn func(settings *jsonx.Object) error) (*jsonx.Object, error)
}

// Config is what the hub needs.
type Config struct {
	Settings Settings
	// PushState tells Node's mirror {op:'state', seq, connected, attachedTabs}.
	PushState func(ctx context.Context, state *jsonx.Object) error
	// ExtensionSource is Node's getBundledExtensionPath() (it depends on
	// Electron's app paths).
	ExtensionSource func(ctx context.Context) (string, error)
	PublicPort      int
	WaitReady       func(ctx context.Context) error
	Revoked         func(r *http.Request) bool // mobilePush.isRevoked
	IsPhone         func(r *http.Request) bool // isPhoneRequest
	Logf            func(format string, args ...any)
	Timeout         time.Duration // RequestTimeout when zero
	// Launch starts a browser (exec, detached); tests replace it.
	Launch func(path string, args ...string) error
	// Home is os.homedir(); tests replace it.
	Home func() (string, error)
	// DataDir is app.getPath('userData'): the extension's folder off macOS
	// and Windows.
	DataDir string
	// Markdown is Node's Turndown and Readability, for read (B71).
	Markdown *Markdown
}

// Hub is chromeRelayManager's connection half.
type Hub struct {
	*hubCore
	// idPrefix starts the ids of the requests this view sends: "req_" (as
	// Node's) when empty; a Go turn's tools send "treq_" (tools.go).
	idPrefix string
}

// hubCore is the hub's state, shared by its views.
type hubCore struct {
	cfg Config

	mu       sync.Mutex
	cur      *client
	pending  map[string]*pendingReq
	counter  int
	attached any // the last status's attachedTabs array
	phones   map[*client]bool
	seq      float64

	stateCh chan struct{}
	done    chan struct{}
	once    sync.Once

	tokenMu sync.Mutex
	token   any // nil: not loaded (authToken === null)

	evMu         sync.Mutex
	evNext       int
	ev           map[string][]cdpSub // OnCDPEvent's listeners, oldest first
	phoneClosers []func(int, string) // OnClosePhones

	refs     refStore // readDom's refs per tab (B71)
	bundleMu sync.Mutex
	bundle   string // the Readability bundle, once fetched
}

type reply struct {
	result any
	err    error
}

type pendingReq struct {
	ch    chan reply
	timer *time.Timer
}

// errHung is a request whose answer threw in Node's handleMessage after it
// had left the pending map: its promise never settles.
var errHung = errors.New("chromerelay: the request never settles")

// New returns a hub and starts its state pusher.
func New(cfg Config) *Hub {
	if cfg.Timeout == 0 {
		cfg.Timeout = RequestTimeout
	}
	if cfg.Logf == nil {
		cfg.Logf = log.Printf
	}
	h := &Hub{hubCore: &hubCore{
		cfg:      cfg,
		pending:  map[string]*pendingReq{},
		attached: []any{},
		phones:   map[*client]bool{},
		stateCh:  make(chan struct{}, 1),
		done:     make(chan struct{}),
	}}
	go h.pushLoop()
	return h
}

// Close stops the state pusher and closes the socket.
func (h *Hub) Close() {
	h.once.Do(func() { close(h.done) })
	h.mu.Lock()
	c := h.cur
	h.mu.Unlock()
	if c != nil {
		c.closeAfterQueued(websocket.StatusGoingAway, "")
	}
}

// ---- connection state --------------------------------------------------

// Connected is isConnected(): a socket, and it is open.
func (h *Hub) Connected() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cur != nil && h.cur.open()
}

// AttachedTabs is getAttachedTabs().
func (h *Hub) AttachedTabs() any {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.attached
}

// state is the mirror Node keeps (h.mu held).
func (h *Hub) state() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("seq", h.seq)
	o.Set("connected", h.cur != nil && h.cur.open())
	o.Set("attachedTabs", h.attached)
	return o
}

// changed bumps the state's sequence and wakes the pusher (h.mu held).
func (h *Hub) changed() {
	h.seq++
	select {
	case h.stateCh <- struct{}{}:
	default:
	}
}

// State is the mirror's current value.
func (h *Hub) State() *jsonx.Object {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.state()
}

func (h *Hub) pushLoop() {
	for {
		select {
		case <-h.done:
			return
		case <-h.stateCh:
		}
		if h.cfg.PushState == nil {
			continue
		}
		st := h.State()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := h.cfg.PushState(ctx, st); err != nil {
			h.cfg.Logf("[ChromeRelay] state to Node: %v", err)
		}
		cancel()
	}
}

// connect is handleConnection: a newer socket replaces the current one,
// whose requests can no longer be answered.
func (h *Hub) connect(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if prev := h.cur; prev != nil && prev != c {
		h.rejectPending("Chrome extension reconnected")
		prev.closeAfterQueued(websocket.StatusNoStatusRcvd, "")
	}
	h.cur = c
	h.attached = []any{}
	h.changed()
}

// disconnect is handleDisconnect(ws): a replaced socket's late close
// changes nothing.
func (h *Hub) disconnect(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if c != h.cur {
		return
	}
	h.cur = nil
	h.attached = []any{}
	h.rejectPending("Chrome extension disconnected")
	h.changed()
}

// rejectPending fails every request in flight (h.mu held).
func (h *Hub) rejectPending(reason string) {
	for id, p := range h.pending {
		p.timer.Stop()
		p.ch <- reply{err: errors.New(reason)}
		delete(h.pending, id)
	}
}

// message is handleMessage(data, from) for one parsed frame.
func (h *Hub) message(c *client, data any) {
	o, ok := jsonx.AsObject(data)
	if !ok {
		if data == nil {
			h.cfg.Logf("Chrome Relay message error: TypeError: Cannot read properties of null (reading 'id')")
		}
		return // a primitive or an array: no id, no type
	}
	var emit func()
	h.mu.Lock()
	defer func() {
		h.mu.Unlock()
		if emit != nil {
			emit()
		}
	}()
	if c != h.cur {
		return
	}
	if id, ok := o.Val("id").(string); ok && id != "" {
		if p := h.pending[id]; p != nil {
			delete(h.pending, id)
			p.timer.Stop()
			if e := field(o, "error"); truthy(e) {
				msg, ok := errorMessage(e)
				if !ok {
					// new Error(msg) threw: the promise is left unsettled.
					h.cfg.Logf("Chrome Relay message error: TypeError: %v", errNoPrimitive)
					p.ch <- reply{err: errHung}
					return
				}
				p.ch <- reply{err: errors.New(msg)}
			} else {
				p.ch <- reply{result: field(o, "result")}
			}
			return
		}
	}
	typ := o.Val("type")
	if typ == "status" {
		if tabs, ok := o.Val("attachedTabs").([]any); ok {
			h.attached = tabs
			h.changed()
			return
		}
	}
	if typ == "ping" {
		if c.open() {
			c.send([]byte(`{"type":"pong"}`))
		}
		return
	}
	// cdp_event: to the Go listeners (G198), once the lock is let go.
	if typ == "cdp_event" {
		if method, ok := o.Val("method").(string); ok && method != "" {
			params := field(o, "params")
			tab, hasTab := o.Val("tabId").(float64)
			emit = func() { h.emit(method, params, tab, hasTab) }
		}
	}
}

// Request is sendRequest(method, params): the extension's result
// (undefinedV when it sent none), or its error.
func (h *Hub) Request(method string, params *jsonx.Object) (any, error) {
	h.mu.Lock()
	c := h.cur
	if c == nil || !c.open() {
		h.mu.Unlock()
		return nil, errors.New("Chrome extension is not connected")
	}
	h.counter++
	prefix := h.idPrefix
	if prefix == "" {
		prefix = "req_"
	}
	id := fmt.Sprintf("%s%d_%d", prefix, h.counter, time.Now().UnixMilli())
	p := &pendingReq{ch: make(chan reply, 1)}
	timeout := h.cfg.Timeout
	p.timer = time.AfterFunc(timeout, func() {
		h.mu.Lock()
		if h.pending[id] == p {
			delete(h.pending, id)
			p.ch <- reply{err: fmt.Errorf("Request timed out after %dms: %s", timeout.Milliseconds(), method)}
		}
		h.mu.Unlock()
	})
	h.pending[id] = p
	if params == nil {
		params = jsonx.NewObject()
	}
	msg := jsonx.NewObject()
	msg.Set("id", id)
	msg.Set("method", method)
	msg.Set("params", params)
	c.send(jsonx.Marshal(msg))
	h.mu.Unlock()
	r := <-p.ch
	return r.result, r.err
}

// pendingCount is for tests.
func (h *Hub) pendingCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.pending)
}

// ---- phones ---------------------------------------------------------------

func (h *Hub) addPhone(c *client) {
	h.mu.Lock()
	h.phones[c] = true
	h.mu.Unlock()
}

func (h *Hub) dropPhone(c *client) {
	h.mu.Lock()
	delete(h.phones, c)
	h.mu.Unlock()
}

// ClosePhones closes every phone's relay socket (a paired phone was
// removed: Node closes all of its phone sockets).
func (h *Hub) ClosePhones(code int, reason string) {
	h.mu.Lock()
	list := make([]*client, 0, len(h.phones))
	for c := range h.phones {
		list = append(list, c)
	}
	h.mu.Unlock()
	for _, c := range list {
		c.closeAfterQueued(websocket.StatusCode(code), reason)
	}
	h.evMu.Lock()
	closers := append([]func(int, string){}, h.phoneClosers...)
	h.evMu.Unlock()
	for _, fn := range closers {
		fn(code, reason)
	}
}

// ---- token ----------------------------------------------------------------

// loadToken is loadToken(): a truthy stored token (h.tokenMu held).
func (h *Hub) loadToken(ctx context.Context) {
	if h.cfg.Settings == nil {
		return
	}
	o, err := h.cfg.Settings.Stored(ctx)
	if err != nil || o == nil {
		return
	}
	if v := o.Val(tokenKey); jsonx.Truthy(v) {
		h.token = v
	}
}

// generate is generateToken(): 32 random bytes in hex, saved to settings
// (a failed save is ignored; the token still holds for this run).
func (h *Hub) generate(ctx context.Context) string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	t := hex.EncodeToString(b)
	h.token = t
	if h.cfg.Settings != nil {
		_, _ = h.cfg.Settings.Mutate(ctx, func(o *jsonx.Object) error {
			o.Set(tokenKey, t)
			return nil
		})
	}
	return t
}

// Token is getToken(): loaded, else generated. A stored token that is not a
// string is answered as it is.
func (h *Hub) Token(ctx context.Context) any {
	h.tokenMu.Lock()
	defer h.tokenMu.Unlock()
	if h.token == nil {
		h.loadToken(ctx)
	}
	if h.token == nil {
		h.generate(ctx)
	}
	return h.token
}

// Regenerate is generateToken().
func (h *Hub) Regenerate(ctx context.Context) string {
	h.tokenMu.Lock()
	defer h.tokenMu.Unlock()
	return h.generate(ctx)
}

// Validate is validateToken(token): it loads but never generates.
func (h *Hub) Validate(ctx context.Context, token string) bool {
	h.tokenMu.Lock()
	defer h.tokenMu.Unlock()
	if h.token == nil {
		h.loadToken(ctx)
	}
	if h.token == nil {
		return false
	}
	s, ok := h.token.(string)
	return ok && s == token
}
