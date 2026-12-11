// Package discord is the Go side of the Discord bot (B20): the network.
//
// Node keeps the bot's brain — DiscordBridge, DiscordBot and the
// discord.js Client with its caches and object model. Go owns what
// discord.js would send over the network:
//
//   - the gateway WebSocket (gateway.go): a port of @discordjs/ws 1.2.3's
//     WebSocketShard — hello, identify (with SimpleIdentifyThrottler),
//     resume, heartbeat and zombie detection, the close-code table, the
//     send rate limit — driven by Node's GoShardingStrategy over
//     /__alma_go/discord-node, handing the shard events back in order on
//     /__alma_go/discord-rt;
//   - the REST requests (rest.go): every request @discordjs/rest 2.6.0
//     makes comes to /__alma_go/discord-wire, where Go keeps its
//     rate-limit buckets (SequentialHandler / BurstHandler, the global
//     per-second limit), its per-attempt timeout and its retries.
package discord

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// Group is the kill switch: the gateway and the REST wire.
const Group = "discord"

// NodeBridgePath is where Node's GoShardingStrategy drives the shards
// (X-Alma-Go-Secret):
//
//	{op:'start', id, token, intents, …, shardIds, sessions} → {ok} | {defer}
//	{op:'send', id, shardId, payload}                     → {ok} | 400 {error}
//	{op:'destroy', id, code?, reason?}                    → {ok}
//	{op:'status', id}                                     → {status:{shardId: n}}
const NodeBridgePath = "/__alma_go/discord-node"

// WirePath is where @discordjs/rest's makeRequest sends a request for Go to
// make (X-Alma-Go-Secret, any method; see ServeWire).
const WirePath = "/__alma_go/discord-wire"

// APIBase is the only origin the wire accepts (DefaultRestOptions.api).
const APIBase = "https://discord.com/api"

// The wire's headers.
const (
	hTarget     = "X-Alma-Go-Target"
	hHeaders    = "X-Alma-Go-Headers"
	hRest       = "X-Alma-Go-Rest"
	hTimeout    = "X-Alma-Go-Timeout"
	hWire       = "X-Alma-Go-Wire"
	hError      = "X-Alma-Go-Error"
	hErrorKind  = "X-Alma-Go-Error-Kind"
	hErrorCode  = "X-Alma-Go-Error-Code"
	hStatusText = "X-Alma-Go-Status-Text"
)

// RTFunc calls Node's /__alma_go/discord-rt (nodebridge.DiscordRT).
type RTFunc func(ctx context.Context, body []byte) error

// Config wires a Runtime.
type Config struct {
	DB   func() *sql.DB
	RT   RTFunc
	Gone error // the RT error meaning "no such strategy in Node" (nodebridge.ErrDiscordGone)
	// HTTP makes the REST requests and dials the gateway (nil: the
	// proxy-aware providers.GlobalTransport, no redirects, like
	// undici.request).
	HTTP *http.Client
	// Rand is Math.random (tests pin it).
	Rand func() float64
	// ReconnectDelay is the 500 ms destroy() waits before reconnecting.
	ReconnectDelay time.Duration
	// IdentifyWindow is SimpleIdentifyThrottler's 5 s.
	IdentifyWindow time.Duration
	// Logf logs one line (nil: discarded).
	Logf func(format string, args ...any)
	// Route calls Node's /__alma_go/discord-route (nodebridge.DiscordRoute):
	// the /api/discord/* routes' cache reads and writes (nil: they defer).
	Route RouteFunc
	// NodeNoBridge (G23): Node makes no DiscordBridge (the bot is Go's,
	// G21b), so its op 'state' would answer {inactive:true}; while this
	// holds (Node idle) and Go's bot is not running, the routes answer
	// that without asking, or waking, Node (nil: always ask).
	NodeNoBridge func() bool
	// Now is Date.now() for the send dedup (nil: the clock).
	Now func() float64
	// SystemProxyGo (G359): HTTP resolves network.proxy "system" itself
	// (the OS settings, read by Go), so nothing defers to Node for it.
	SystemProxyGo bool
}

// Runtime holds the running gateway strategies and REST managers.
type Runtime struct {
	cfg Config

	mu     sync.Mutex
	bots   map[string]*bot
	rests  map[string]*restManager
	closed bool

	dedupOnce sync.Once
	sends     *sendDedup // dedup.go

	owned atomic.Pointer[Owned] // G21b: the bot Go owns (owned.go)
}

// New makes a runtime with nothing running.
func New(cfg Config) *Runtime {
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{
			Transport:     providers.GlobalTransport{DB: cfg.DB},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	if cfg.Rand == nil {
		cfg.Rand = rand.Float64
	}
	if cfg.ReconnectDelay == 0 {
		cfg.ReconnectDelay = 500 * time.Millisecond
	}
	if cfg.IdentifyWindow == 0 {
		cfg.IdentifyWindow = 5 * time.Second
	}
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	return &Runtime{cfg: cfg, bots: map[string]*bot{}, rests: map[string]*restManager{}}
}

// Close stops every shard.
func (rt *Runtime) Close() {
	rt.mu.Lock()
	rt.closed = true
	bots := rt.bots
	rt.bots = map[string]*bot{}
	rt.mu.Unlock()
	for _, b := range bots {
		b.stop(1000, "", false)
	}
}

// Running reports whether strategy id has shards (tests).
func (rt *Runtime) Running(id string) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.bots[id] != nil
}

// ServeNode answers GoShardingStrategy's ops.
func (rt *Runtime) ServeNode(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var req struct {
		Op      string          `json:"op"`
		ID      string          `json:"id"`
		ShardID int             `json:"shardId"`
		Payload json.RawMessage `json:"payload"`
		Code    int             `json:"code"`
		Reason  string          `json:"reason"`
	}
	if err := json.Unmarshal(data, &req); err != nil || req.ID == "" {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	switch req.Op {
	case "start":
		var o startOpts
		if err := json.Unmarshal(data, &o); err != nil {
			http.Error(w, "bad start", http.StatusBadRequest)
			return
		}
		if rt.defers(r.Context(), o.URL) {
			writeJSON(w, http.StatusOK, map[string]any{"defer": true})
			return
		}
		if err := rt.Start(req.ID, o); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": err.Error()})
			return
		}
	case "send":
		if err := rt.Send(req.ID, req.ShardID, req.Payload); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
	case "destroy":
		rt.Destroy(req.ID, req.Code, req.Reason)
	case "status":
		writeJSON(w, http.StatusOK, map[string]any{"status": rt.Status(req.ID)})
		return
	default:
		http.Error(w, "unknown op", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// defers: the "system" proxy is Chromium's, so Node keeps the socket.
func (rt *Runtime) defers(ctx context.Context, gateway string) bool {
	u, err := url.Parse(gateway)
	if err != nil {
		return false
	}
	return rt.systemProxyNode(ctx, u.Hostname())
}

// systemProxyNode: host goes through the "system" proxy and only Node
// resolves it (not when Go reads the OS settings, G359).
func (rt *Runtime) systemProxyNode(ctx context.Context, host string) bool {
	return !rt.cfg.SystemProxyGo && providers.SystemProxy(ctx, rt.cfg.DB, host)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(jsonx.Marshal(v))
}

// --- the REST wire ---

// dropHeader are the response headers the wire does not relay: hop-by-hop
// ones (the body goes whole), and the rate-limit headers Go has already
// acted on — Node's own SequentialHandler must not wait a second time.
func dropHeader(k string) bool {
	switch http.CanonicalHeaderKey(k) {
	case "Connection", "Keep-Alive", "Transfer-Encoding", "Content-Length", "Proxy-Connection",
		"Upgrade", "Te", "Trailer", "Retry-After":
		return true
	}
	return strings.HasPrefix(strings.ToLower(k), "x-ratelimit-")
}

// ServeWire makes one REST request @discordjs/rest composed, through the
// rate-limit handler its route maps to, with the per-attempt timeout and
// the retries discord.js would apply. The answer carries X-Alma-Go-Wire:
// ok (the final response: status, headers, body), error (the rejection
// discord.js would have thrown after its retries: X-Alma-Go-Error, its
// kind "abort" or "net", and X-Alma-Go-Error-Code) or defer (Node sends it
// itself: the "system" proxy).
func (rt *Runtime) ServeWire(w http.ResponseWriter, r *http.Request) {
	target, err := url.PathUnescape(r.Header.Get(hTarget))
	if err != nil || !strings.HasPrefix(target, APIBase+"/") {
		http.Error(w, "bad target", http.StatusBadRequest)
		return
	}
	u, err := url.Parse(target)
	if err != nil {
		http.Error(w, "bad target", http.StatusBadRequest)
		return
	}
	if rt.systemProxyNode(r.Context(), u.Hostname()) {
		w.Header().Set(hWire, "defer")
		w.WriteHeader(http.StatusOK)
		return
	}
	var headers [][2]string
	if raw := r.Header.Get(hHeaders); raw != "" {
		s, err := url.PathUnescape(raw)
		if err != nil {
			http.Error(w, "bad headers", http.StatusBadRequest)
			return
		}
		if err := json.Unmarshal([]byte(s), &headers); err != nil {
			http.Error(w, "bad headers", http.StatusBadRequest)
			return
		}
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return // Node hung up
	}
	if len(body) == 0 && r.Header.Get("Content-Type") == "" {
		body = nil
	}
	if ct := r.Header.Get("Content-Type"); ct != "" && body != nil && !hasHeader(headers, "Content-Type") {
		// undici's own Content-Type for a FormData body (the boundary).
		headers = append(headers, [2]string{"Content-Type", ct})
	}
	timeout := 15 * time.Second
	if v, err := strconv.Atoi(r.Header.Get(hTimeout)); err == nil && v > 0 {
		timeout = time.Duration(v) * time.Millisecond
	}
	req := &restRequest{method: r.Method, url: target, headers: headers, body: body, timeout: timeout}
	req.fullRoute = fullRoute(u)
	ctx := r.Context()
	res, err := rt.rest(r.Header.Get(hRest)).queue(ctx, req)
	if ctx.Err() != nil {
		return // Node aborted: nobody is listening
	}
	if err != nil {
		var re *restError
		kind, code := "net", ""
		if errors.As(err, &re) {
			kind, code = re.kind, re.code
		}
		w.Header().Set(hWire, "error")
		w.Header().Set(hError, url.PathEscape(err.Error()))
		w.Header().Set(hErrorKind, kind)
		w.Header().Set(hErrorCode, code)
		w.WriteHeader(http.StatusOK)
		return
	}
	h := w.Header()
	for k, vs := range res.header {
		if dropHeader(k) {
			continue
		}
		for _, v := range vs {
			h.Add(k, v)
		}
	}
	h.Set(hWire, "ok")
	h.Set(hStatusText, url.PathEscape(http.StatusText(res.status)))
	w.WriteHeader(res.status)
	w.Write(res.body)
}

// fullRoute is the request's route below the versioned API root.
func fullRoute(u *url.URL) string {
	p := u.EscapedPath()
	p = strings.TrimPrefix(p, "/api")
	if strings.HasPrefix(p, "/v") {
		if i := strings.IndexByte(p[1:], '/'); i >= 0 {
			if _, err := strconv.Atoi(p[2 : i+1]); err == nil {
				p = p[i+1:]
			}
		}
	}
	return p
}

func (rt *Runtime) rest(id string) *restManager {
	if id == "" {
		id = "default"
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	m := rt.rests[id]
	if m == nil {
		m = newRestManager(rt)
		rt.rests[id] = m
	}
	return m
}

// ForgetRest drops a REST manager's buckets (Node's client is gone).
func (rt *Runtime) ForgetRest(id string) {
	rt.mu.Lock()
	delete(rt.rests, id)
	rt.mu.Unlock()
}

func hasHeader(list [][2]string, name string) bool {
	for _, kv := range list {
		if strings.EqualFold(kv[0], name) {
			return true
		}
	}
	return false
}

// marshal is JSON.stringify for Go values (no HTML escaping).
func marshal(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
	return bytes.TrimRight(buf.Bytes(), "\n")
}
