// Package telegram is the Go side of the Telegram bot (B19): the wire.
//
// Node keeps the bot's brain — TelegramBot.handleUpdate, MessageBridge's
// turns and commands, every state file and channel_mappings — and still
// composes each Bot API request. Go owns the network: the getUpdates long
// poll (handing each batch to Node in order), every Bot API request and
// file download Node composes (sent with networkFetch's semantics through
// the stored network settings), and the settings routes test-telegram and
// detect-telegram-users.
package telegram

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/authbase"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// Group is the kill switch: the routes, the wire and the poll.
const Group = "telegram"

// NodeBridgePath is where Node drives the poll (X-Alma-Go-Secret):
//
//	{op:'start', id, token, offset, brain?, key?} → {ok}
//	{op:'stop', id}                 → {ok}
const NodeBridgePath = "/__alma_go/telegram-node"

// WirePath is where Node sends a Bot API request for Go to make
// (X-Alma-Go-Secret, any method; see ServeWire).
const WirePath = "/__alma_go/telegram-wire"

// APIBase is the only origin the wire accepts.
const APIBase = "https://api.telegram.org/"

// The wire's headers.
const (
	hTarget     = "X-Alma-Go-Target"
	hHeaders    = "X-Alma-Go-Headers"
	hMode       = "X-Alma-Go-Mode"
	hWire       = "X-Alma-Go-Wire"
	hError      = "X-Alma-Go-Error"
	hErrorKind  = "X-Alma-Go-Error-Kind"
	hStatusText = "X-Alma-Go-Status-Text"
)

// FetchFunc sends one request: mode "net" is networkFetch, "bare" a bare
// fetch(). ctx is the caller's signal. providers.ErrUnportedFetch defers.
type FetchFunc func(ctx context.Context, mode, method, url string, headers []providers.Header, body []byte) (*providers.FetchResult, error)

// RTFunc calls Node's /__alma_go/telegram-rt (nodebridge.TelegramRT).
type RTFunc func(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error)

// Config wires a Runtime.
type Config struct {
	DB    func() *sql.DB
	RT    RTFunc
	Gone  error     // the RT error meaning "no such bot in Node" (nodebridge.ErrTelegramGone)
	Fetch FetchFunc // nil: providers.NetForward / providers.BareFetch
	// Sleep waits d or until ctx is done (tests shorten it).
	Sleep func(ctx context.Context, d time.Duration)
	// Logf logs one line (nil: discarded).
	Logf func(format string, args ...any)
	// Claim reports whether the Go brain preprocesses this update of a bot
	// whose brain is Go's (telegrambridge.Service.Claim); Handle then runs
	// it. nil: Node's handleUpdate takes every update.
	Claim  func(brain string, update any) bool
	Handle func(brain string, update any)
	// OwnedFetch is the transport of a bot Go owns outright (StartOwned,
	// G39), which has no Node poll to defer to: the system proxy resolved
	// (providers.NetRequest). nil: Fetch.
	OwnedFetch FetchFunc
	// PollFetch is OwnedFetch for getUpdates alone, a request ctx can end:
	// it is held open for 15 s, and a stop would wait for it. nil: OwnedFetch.
	PollFetch FetchFunc
}

// Runtime holds the running polls.
type Runtime struct {
	cfg Config

	mu     sync.Mutex
	polls  map[string]*poll
	states map[string]*pollState // by TelegramBot key (G13d)
	closed bool
}

// New makes a runtime with no poll.
func New(cfg Config) *Runtime {
	if cfg.Fetch == nil {
		db := cfg.DB
		cfg.Fetch = func(ctx context.Context, mode, method, u string, headers []providers.Header, body []byte) (*providers.FetchResult, error) {
			if mode == "bare" {
				return providers.BareFetch(ctx, db, method, u, headers, body)
			}
			return providers.NetForward(ctx, db, method, u, headers, body)
		}
	}
	if cfg.OwnedFetch == nil {
		cfg.OwnedFetch = cfg.Fetch
	}
	if cfg.PollFetch == nil {
		cfg.PollFetch = cfg.OwnedFetch
	}
	if cfg.Sleep == nil {
		cfg.Sleep = sleepCtx
	}
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	return &Runtime{cfg: cfg, polls: map[string]*poll{}, states: map[string]*pollState{}}
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}

// Close stops every poll.
func (rt *Runtime) Close() {
	rt.mu.Lock()
	rt.closed = true
	polls := rt.polls
	rt.polls = map[string]*poll{}
	rt.mu.Unlock()
	for _, p := range polls {
		p.halt()
	}
}

// ServeNode answers Node's start/stop.
func (rt *Runtime) ServeNode(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	v, err := jsonx.Parse(data)
	o, ok := jsonx.AsObject(v)
	if err != nil || !ok {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	id, _ := o.Val("id").(string)
	if id == "" {
		http.Error(w, "id required", http.StatusBadRequest)
		return
	}
	switch o.Val("op") {
	case "start":
		token, _ := o.Val("token").(string)
		brain, _ := o.Val("brain").(string)
		offset, has := o.Get("offset")
		if !has {
			offset = float64(0)
		}
		key, _ := o.Val("key").(string)
		if err := rt.StartKeyed(id, token, brain, offset, key); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": err.Error()})
			return
		}
	case "stop":
		rt.Stop(id)
	default:
		http.Error(w, "unknown op", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(jsonx.Marshal(v))
}

// --- the wire ---

// hopHeader are the response headers the wire does not relay: the body is
// sent decoded and whole.
var hopHeader = map[string]bool{
	"Connection": true, "Keep-Alive": true, "Transfer-Encoding": true, "Content-Length": true,
	"Content-Encoding": true, "Proxy-Connection": true, "Upgrade": true, "Te": true, "Trailer": true,
}

// ServeWire makes one Bot API request Node composed. The answer carries
// X-Alma-Go-Wire: ok (the upstream response: status, statusText, headers,
// decoded body), error (a rejection: X-Alma-Go-Error and its kind, "type"
// for undici's TypeError) or defer (Node sends it itself).
func (rt *Runtime) ServeWire(w http.ResponseWriter, r *http.Request) {
	target, err := url.PathUnescape(r.Header.Get(hTarget))
	if err != nil || !strings.HasPrefix(target, APIBase) {
		http.Error(w, "bad target", http.StatusBadRequest)
		return
	}
	var headers []providers.Header
	if raw := r.Header.Get(hHeaders); raw != "" {
		s, err := url.PathUnescape(raw)
		if err != nil {
			http.Error(w, "bad headers", http.StatusBadRequest)
			return
		}
		v, err := jsonx.Parse([]byte(s))
		list, ok := v.([]any)
		if err != nil || !ok {
			http.Error(w, "bad headers", http.StatusBadRequest)
			return
		}
		for _, e := range list {
			kv, ok := e.([]any)
			if !ok || len(kv) != 2 {
				http.Error(w, "bad headers", http.StatusBadRequest)
				return
			}
			k, _ := kv[0].(string)
			val, _ := kv[1].(string)
			headers = append(headers, providers.Header{Name: k, Value: val})
		}
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return // Node hung up
	}
	ct := r.Header.Get("Content-Type")
	if len(body) == 0 && ct == "" {
		body = nil
	} else if body == nil {
		body = []byte{}
	}
	if ct != "" && body != nil && !hasHeader(headers, "Content-Type") {
		// undici's own Content-Type for the caller's body (FormData's
		// multipart boundary, a string's text/plain).
		headers = append(headers, providers.Header{Name: "Content-Type", Value: ct})
	}
	mode := r.Header.Get(hMode)
	ctx := r.Context()
	res, err := rt.cfg.Fetch(ctx, mode, r.Method, authbase.URL(target), headers, body)
	if ctx.Err() != nil {
		return // Node aborted: nobody is listening
	}
	if errors.Is(err, providers.ErrUnportedFetch) {
		w.Header().Set(hWire, "defer")
		w.WriteHeader(http.StatusOK)
		return
	}
	if err != nil {
		w.Header().Set(hWire, "error")
		w.Header().Set(hError, url.PathEscape(err.Error()))
		kind := "error"
		if err.Error() == "fetch failed" {
			kind = "type"
		}
		w.Header().Set(hErrorKind, kind)
		w.WriteHeader(http.StatusOK)
		return
	}
	h := w.Header()
	for k, vs := range res.Header {
		if hopHeader[http.CanonicalHeaderKey(k)] {
			continue
		}
		for _, v := range vs {
			h.Add(k, v)
		}
	}
	h.Set(hWire, "ok")
	h.Set(hStatusText, url.PathEscape(res.StatusText))
	w.WriteHeader(res.Status)
	w.Write(res.Body)
}

func hasHeader(list []providers.Header, name string) bool {
	for _, kv := range list {
		if strings.EqualFold(kv.Name, name) {
			return true
		}
	}
	return false
}
