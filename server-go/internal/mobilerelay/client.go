package mobilerelay

// Client is the Go port of electron/mobile-relay-client.ts (B17): the
// desktop side of the Alma mobile relay tunnel. It dials out to the relay
// (alma-relay, docs/PROTOCOL.md) and registers with the pairing's token
// hash; the relay then forwards the phone's HTTP requests and WebSockets
// through this one socket, and the client replays them against the local
// server (127.0.0.1:<public port>: this Go server, which routes each one to
// whichever side owns it). Frames are byte-identical to Node's.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/relaye2e"
)

const (
	// E2ETunnelPath is the single bridged socket the phone uses for the E2E tunnel.
	E2ETunnelPath = "/__alma_e2e__"
	// E2EOnlyMessage refuses plaintext traffic on an E2E pairing.
	E2EOnlyMessage = "This desktop only accepts end-to-end encrypted connections"
	// RegisterTimeoutMessage is the error of a dial the relay never registered.
	RegisterTimeoutMessage = "The relay did not answer within 20 s; check this computer's network or proxy"
	// ReplacedMessage is the error of a pairing another desktop took over.
	ReplacedMessage = "Another Alma desktop took over this pairing"

	relayCloseReplaced = 4000
	unknownTunnelClose = 4404
	relayProtocol      = 3
	// minStreamWindow is the least per-stream window protocol 3 takes from
	// the relay's `registered`.
	minStreamWindow   = 64 * 1024
	relayReadLimit    = 256 * 1024 * 1024
	backpressureLimit = 16 * 1024 * 1024
	// e2eBackpressureLimit: E2E body chunks wait until this little is
	// buffered, so other responses' frames slip between.
	e2eBackpressureLimit = 256 * 1024
)

// Binary frame kinds: [kind u8][idLen u8][id][payload].
const (
	binHChunk = 1
	binHBody  = 2
	binWBin   = 3
	binWText  = 4
)

// timing holds the client's timers; tests shorten them.
type timing struct {
	reconnectMin, reconnectMax time.Duration
	heartbeat                  time.Duration
	registerTimeout            time.Duration
	dialStuck                  time.Duration
	watchdog                   time.Duration
	drainPoll                  time.Duration
}

var defaultTiming = timing{
	reconnectMin:    time.Second,
	reconnectMax:    30 * time.Second,
	heartbeat:       15 * time.Second,
	registerTimeout: 20 * time.Second,
	dialStuck:       (20 + 30 + 15) * time.Second,
	watchdog:        15 * time.Second,
	drainPoll:       50 * time.Millisecond,
}

// Host is what the tunnels answer from Node's memory: the LAN-direct
// candidates and the handoff endpoints (pending tool approvals and
// AskUserQuestion requests are live turn state in Node).
type Host interface {
	// LAN is JSON.stringify(lanDirect.candidates() ?? null).
	LAN(ctx context.Context) (string, error)
	// Handoff runs handleHandoff{Approval,Question}Request; body nil is undefined.
	Handoff(ctx context.Context, path, method string, body []byte) (status int, text string, err error)
	// HandoffWS opens Node's subscription for a /ws/handoff/* path.
	HandoffWS(ctx context.Context, path string) (*websocket.Conn, *http.Response, error)
}

// ClientConfig is MobileRelayConfig.
type ClientConfig struct {
	ServerURL       string
	ConnectCode     string
	RegistrationKey string
	DeviceName      string
	E2E             bool
	Retired         bool
	// LocalAddr is 127.0.0.1:<port> of the local server.
	LocalAddr string
	Host      Host
	// Phone: the tunnels are a paired phone's (the mobile relay, not the
	// team host's), so their requests carry PhoneProofHeader.
	Phone bool
	// RelayHTTP dials the relay (the network settings' proxy).
	RelayHTTP     *http.Client
	OnStateChange func()
	OnPushResult  func(frame *jsonx.Object)
	Log           *Logger
}

// Status is MobileRelayStatus.
type Status struct {
	State               string
	LastError           *string
	ConnectedAt         *int64
	ActiveTunnels       int
	LastPhoneActivityAt *int64
}

// JSON is the status as Node's getStatus() object.
func (s Status) JSON() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("state", s.State)
	if s.LastError != nil {
		o.Set("lastError", *s.LastError)
	} else {
		o.Set("lastError", nil)
	}
	o.Set("connectedAt", msOrNil(s.ConnectedAt))
	o.Set("activeTunnels", float64(s.ActiveTunnels))
	o.Set("lastPhoneActivityAt", msOrNil(s.LastPhoneActivityAt))
	return o
}

func msOrNil(p *int64) any {
	if p == nil {
		return nil
	}
	return float64(*p)
}

// StoppedStatus is the status without a client.
func StoppedStatus() Status { return Status{State: "stopped"} }

// relayConn is one dial of the relay socket.
type relayConn struct {
	ctx      context.Context
	cancel   context.CancelFunc
	ws       *websocket.Conn
	out      *wsWriter
	open     atomic.Bool
	timedOut bool
	hbStop   chan struct{}
	hbOnce   sync.Once
	// missed counts heartbeats since the last ping went unanswered; -1 is no
	// ping out. Any frame from the relay, like a pong, sets it back to -1.
	missed atomic.Int32
}

func (rc *relayConn) stopHeartbeat() { rc.hbOnce.Do(func() { close(rc.hbStop) }) }

// terminate is ws.terminate(): the socket is dropped, 'close' says 1006.
func (rc *relayConn) terminate() {
	rc.cancel()
	if rc.ws != nil {
		_ = rc.ws.CloseNow()
	}
}

type inflight struct{ cancel context.CancelFunc }

// Client is MobileRelayClient.
type Client struct {
	cfg ClientConfig
	t   timing

	mu             sync.Mutex
	conn           *relayConn
	state          string
	lastError      *string
	connectedAt    *int64
	lastPhone      *int64
	stopped        bool
	reconnectTimer *time.Timer
	registerTimer  *time.Timer
	reconnectDelay time.Duration
	watchdogStop   chan struct{}
	dialStartedAt  *time.Time
	proto          int
	// Protocol 3 (alma-relay >= 1.4.0): per-stream credit. The relay's
	// `registered` carries `window` and it acks what reached the phone with
	// {t:'ack', id, n}; response bodies and socket messages stop at the
	// window on their own stream, so one phone that stops reading holds back
	// only its stream. streamWindow is +Inf below protocol 3.
	streamWindow float64
	unacked      map[string]float64
	creditWake   map[string]chan struct{}
	httpAborts   map[string]*inflight
	localSockets map[string]*localSocket
	responders   map[string]*Responder
	// When each phone's E2E tunnel opened, for its lifetime in the log.
	tunnelOpened map[string]time.Time
	bodies       map[string]*streamedBody
	traffic      *trafficMeter
}

// NewClient returns a stopped client.
func NewClient(cfg ClientConfig) *Client {
	return newClient(cfg, defaultTiming)
}

func newClient(cfg ClientConfig, t timing) *Client {
	c := &Client{
		cfg: cfg, t: t, state: "stopped", stopped: true, reconnectDelay: t.reconnectMin, proto: 1,
		streamWindow: math.Inf(1), unacked: map[string]float64{}, creditWake: map[string]chan struct{}{},
		httpAborts: map[string]*inflight{}, localSockets: map[string]*localSocket{},
		responders: map[string]*Responder{}, bodies: map[string]*streamedBody{}, tunnelOpened: map[string]time.Time{},
	}
	c.traffic = newTrafficMeter(c.log)
	return c
}

func nowMs() int64 { return time.Now().UnixMilli() }

func (c *Client) log(level string, parts ...string) { c.cfg.Log.Log(level, parts...) }

// Status is getStatus().
func (c *Client) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.statusLocked()
}

func (c *Client) statusLocked() Status {
	return Status{State: c.state, LastError: c.lastError, ConnectedAt: c.connectedAt,
		ActiveTunnels: len(c.responders) + len(c.localSockets), LastPhoneActivityAt: c.lastPhone}
}

// Protocol is the relay protocol the current socket speaks.
func (c *Client) Protocol() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.proto
}

func (c *Client) setStateLocked(state string) {
	if c.state == state {
		return
	}
	c.state = state
	// The retired codes' clients would only repeat the main one's story.
	if !c.cfg.Retired {
		level := "log"
		if state == "error" {
			level = "warn"
		}
		msg := "state " + state
		if c.lastError != nil && *c.lastError != "" {
			msg += " (" + *c.lastError + ")"
		}
		c.log(level, msg)
	}
	if c.cfg.OnStateChange != nil {
		c.cfg.OnStateChange()
	}
}

func (c *Client) setError(msg string) { c.lastError = &msg }

// Start dials in.
func (c *Client) Start() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopped = false
	c.startWatchdogLocked()
	c.connectLocked()
}

func (c *Client) startWatchdogLocked() {
	if c.watchdogStop != nil {
		return
	}
	stop := make(chan struct{})
	c.watchdogStop = stop
	go func() {
		tick := time.NewTicker(c.t.watchdog)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
			}
			c.mu.Lock()
			if !c.stopped && c.state != "connected" && c.state != "replaced" && c.dialStartedAt != nil {
				if age := time.Since(*c.dialStartedAt); age >= c.t.dialStuck {
					c.log("warn", fmt.Sprintf("Still not registered after %d s; dialing again", int(math.Round(age.Seconds()))))
					c.reconnectLocked()
				}
			}
			c.mu.Unlock()
		}
	}()
}

// Reconnect dials in again now: the only way out of `replaced`, and a
// manual retry for `error`.
func (c *Client) Reconnect() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reconnectLocked()
}

func (c *Client) reconnectLocked() {
	if c.reconnectTimer != nil {
		c.reconnectTimer.Stop()
		c.reconnectTimer = nil
	}
	c.reconnectDelay = c.t.reconnectMin
	c.stopped = false
	c.startWatchdogLocked()
	if rc := c.conn; rc != nil {
		c.conn = nil
		c.dropConn(rc, websocket.StatusNormalClosure, "Reconnecting")
	}
	c.teardownLocked()
	c.connectedAt = nil
	c.connectLocked()
}

// Stop closes the socket and stays down.
func (c *Client) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopped = true
	c.clearRegisterTimerLocked()
	if c.watchdogStop != nil {
		close(c.watchdogStop)
		c.watchdogStop = nil
	}
	c.dialStartedAt = nil
	if c.reconnectTimer != nil {
		c.reconnectTimer.Stop()
		c.reconnectTimer = nil
	}
	c.teardownLocked()
	if rc := c.conn; rc != nil {
		c.conn = nil
		c.dropConn(rc, websocket.StatusNormalClosure, "Relay disabled")
	}
	c.setStateLocked("stopped")
	c.connectedAt = nil
}

// dropConn closes a socket this client no longer listens to.
func (c *Client) dropConn(rc *relayConn, code websocket.StatusCode, reason string) {
	rc.stopHeartbeat()
	rc.open.Store(false)
	rc.out.close()
	ws := rc.ws
	go func() {
		if ws != nil {
			_ = ws.Close(code, reason)
		}
		rc.cancel()
	}()
}

func (c *Client) tokenHash() string {
	src := c.cfg.ConnectCode
	if c.cfg.E2E {
		src = relaye2e.DeriveRoutingToken(c.cfg.ConnectCode)
	}
	sum := sha256.Sum256([]byte(src))
	return hex.EncodeToString(sum[:])
}

var trailingSlashes = regexp.MustCompile(`/+$`)

func (c *Client) connectLocked() {
	if c.stopped {
		return
	}
	now := time.Now()
	c.dialStartedAt = &now
	// A retry after a failure keeps showing that failure until the relay
	// registers us.
	if c.state != "error" {
		c.setStateLocked("connecting")
	}
	tokenHash := c.tokenHash()
	base := trailingSlashes.ReplaceAllString(c.cfg.ServerURL, "")
	if strings.HasPrefix(base, "http") {
		base = "ws" + strings.TrimPrefix(base, "http")
	}
	target := base + "/agent?th=" + tokenHash
	if u, err := url.Parse(target); err != nil || (u.Scheme != "ws" && u.Scheme != "wss") || u.Host == "" {
		c.onDisconnectLocked(ptr("Invalid URL: " + target))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	rc := &relayConn{ctx: ctx, cancel: cancel, out: newWSWriter(), hbStop: make(chan struct{})}
	c.conn = rc
	c.proto = 1
	c.streamWindow = math.Inf(1)
	c.clearRegisterTimerLocked()
	var tm *time.Timer
	tm = time.AfterFunc(c.t.registerTimeout, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.registerTimer == tm {
			c.registerTimer = nil
		}
		if c.conn != rc {
			return
		}
		rc.timedOut = true
		c.log("warn", RegisterTimeoutMessage)
		rc.terminate() // the reader sees the close and schedules the reconnect
	})
	c.registerTimer = tm
	go c.run(rc, target, tokenHash)
}

func ptr(s string) *string { return &s }

func (c *Client) clearRegisterTimerLocked() {
	if c.registerTimer != nil {
		c.registerTimer.Stop()
		c.registerTimer = nil
	}
}

// run dials, registers and reads one relay socket.
func (c *Client) run(rc *relayConn, target, tokenHash string) {
	ws, _, err := websocket.Dial(rc.ctx, target, &websocket.DialOptions{HTTPClient: c.cfg.RelayHTTP})
	if err != nil {
		c.onClose(rc, 1006, "")
		return
	}
	ws.SetReadLimit(relayReadLimit)
	c.mu.Lock()
	if c.conn != rc {
		c.mu.Unlock()
		_ = ws.CloseNow()
		return
	}
	rc.ws = ws
	rc.open.Store(true)
	c.startHeartbeatLocked(rc)
	c.mu.Unlock()
	go rc.out.run(rc.ctx, ws)

	reg := jsonx.NewObject()
	reg.Set("t", "register")
	reg.Set("tokenHash", tokenHash)
	name := c.cfg.DeviceName
	if name == "" {
		name = "Alma Desktop"
	}
	reg.Set("name", name)
	if c.cfg.RegistrationKey != "" {
		reg.Set("key", c.cfg.RegistrationKey)
	}
	reg.Set("proto", float64(relayProtocol))
	rc.out.enqueue(websocket.MessageText, jsonx.Marshal(reg))

	for {
		typ, data, err := ws.Read(rc.ctx)
		if err != nil {
			code, reason := closeOf(err)
			c.onClose(rc, code, reason)
			return
		}
		rc.missed.Store(-1) // the relay is reading and writing: alive
		if typ == websocket.MessageBinary {
			c.handleBinaryFrame(data)
			continue
		}
		v, perr := jsonx.Parse([]byte(jsonx.DecodeUTF8(data)))
		if perr != nil {
			continue
		}
		if frame, ok := jsonx.AsObject(v); ok {
			c.handleFrame(frame)
		}
	}
}

// backedUpMissedBeats is how many heartbeats a relay may leave unanswered
// while our own sends are stuck before we give up on it: 6 x 15 s is past the
// relay's 60 s stall cut-off. A relay that stops reading this socket because a
// phone is slow can't answer pings either; dropping it after one beat redials,
// every herdr viewer resends its screens, the relay pushes back again, and
// the phones show "Reconnecting" in a loop (electron/mobile-relay-client.ts,
// #486).
const backedUpMissedBeats = 6

func (c *Client) startHeartbeatLocked(rc *relayConn) {
	rc.missed.Store(-1)
	go func() {
		tick := time.NewTicker(c.t.heartbeat)
		defer tick.Stop()
		for {
			select {
			case <-rc.hbStop:
				return
			case <-tick.C:
			}
			c.mu.Lock()
			current := c.conn == rc && rc.open.Load()
			if !current {
				c.mu.Unlock()
				continue
			}
			if missed := rc.missed.Load(); missed >= 0 {
				missed = rc.missed.Add(1)
				waiting := rc.out.buffered()
				if waiting == 0 || missed >= backedUpMissedBeats {
					if waiting > 0 {
						c.log("warn", fmt.Sprintf("Relay stopped answering pings with %d bytes stuck; reconnecting", waiting))
					} else {
						c.log("warn", "Relay stopped answering pings; reconnecting")
					}
					rc.terminate() // 'close' (1006) schedules the reconnect
					c.mu.Unlock()
					return
				}
				if missed == 1 {
					c.log("warn", fmt.Sprintf("Relay is not reading (%d bytes waiting); holding on", waiting))
				}
				c.mu.Unlock()
				continue
			}
			c.mu.Unlock()
			rc.missed.Store(0)
			go func() {
				if rc.ws.Ping(rc.ctx) == nil {
					rc.missed.Store(-1)
				}
			}()
		}
	}()
}

// onClose is the socket's 'close' event.
func (c *Client) onClose(rc *relayConn, code int, reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != rc {
		return
	}
	c.conn = nil
	rc.open.Store(false)
	rc.out.close()
	rc.stopHeartbeat()
	rc.cancel()
	c.clearRegisterTimerLocked()
	switch {
	case code == relayCloseReplaced:
		c.onReplacedLocked()
	case rc.timedOut:
		c.onDisconnectLocked(ptr(RegisterTimeoutMessage))
	case code == 1000:
		c.onDisconnectLocked(nil)
	default:
		msg := fmt.Sprintf("Relay connection closed (%d", code)
		if reason != "" {
			msg += ": " + reason
		}
		c.onDisconnectLocked(ptr(msg + ")"))
	}
}

// onReplacedLocked: another desktop registered this pairing; stand down.
func (c *Client) onReplacedLocked() {
	c.teardownLocked()
	c.connectedAt = nil
	if c.stopped {
		c.setStateLocked("stopped")
		return
	}
	c.setError(ReplacedMessage)
	c.log("warn", ReplacedMessage+"; staying disconnected until reconnect()")
	c.setStateLocked("replaced")
}

func (c *Client) onDisconnectLocked(errMsg *string) {
	c.teardownLocked()
	c.connectedAt = nil
	if errMsg != nil {
		c.lastError = errMsg
		c.setStateLocked("error")
	}
	if c.stopped {
		c.setStateLocked("stopped")
		return
	}
	if c.state != "error" {
		c.setStateLocked("connecting")
	}
	var tm *time.Timer
	tm = time.AfterFunc(c.reconnectDelay, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.reconnectTimer != tm {
			return
		}
		c.reconnectTimer = nil
		c.connectLocked()
	})
	c.reconnectTimer = tm
	c.reconnectDelay = min(c.reconnectDelay*2, c.t.reconnectMax)
}

func (c *Client) teardownLocked() {
	for _, f := range c.httpAborts {
		f.cancel()
	}
	clear(c.httpAborts)
	for _, s := range c.localSockets {
		s.close()
	}
	clear(c.localSockets)
	if n := len(c.responders); n > 0 {
		c.log("warn", fmt.Sprintf("relay: %d phone tunnel(s) end with this relay link (%s)", n, c.tunnelAgesLocked()))
	}
	for _, r := range c.responders {
		go r.Destroy()
	}
	clear(c.responders)
	clear(c.tunnelOpened)
	for _, b := range c.bodies {
		b.fail("Relay connection lost")
	}
	clear(c.bodies)
	clear(c.unacked)
	for id := range c.creditWake {
		c.wakeLocked(id)
	}
}

// ---- protocol 3 credit ---------------------------------------------------------

// spendLocked: n payload bytes went out on stream id.
func (c *Client) spendLocked(id string, n int) {
	if math.IsInf(c.streamWindow, 1) || n <= 0 {
		return
	}
	c.unacked[id] += float64(n)
}

// hasCreditLocked is whether stream id may send more (always below 3).
func (c *Client) hasCreditLocked(id string) bool { return c.unacked[id] < c.streamWindow }

func (c *Client) wakeLocked(id string) {
	if ch := c.creditWake[id]; ch != nil {
		close(ch)
		delete(c.creditWake, id)
	}
}

// waitForCredit returns once stream id may send more, the stream or the
// connection is gone, or ctx ends.
func (c *Client) waitForCredit(ctx context.Context, id string) {
	c.mu.Lock()
	if c.hasCreditLocked(id) {
		c.mu.Unlock()
		return
	}
	ch := c.creditWake[id]
	if ch == nil {
		ch = make(chan struct{})
		c.creditWake[id] = ch
	}
	c.mu.Unlock()
	select {
	case <-ch:
	case <-ctx.Done():
	}
}

func (c *Client) onAckLocked(id string, n float64) {
	unacked, ok := c.unacked[id]
	if !ok || !(n > 0) {
		return
	}
	c.unacked[id] = max(0, unacked-n)
	if c.hasCreditLocked(id) {
		c.wakeLocked(id)
	}
}

// forgetStreamLocked: a stream ended; forget its credit, let its waiters go.
func (c *Client) forgetStreamLocked(id string) {
	delete(c.unacked, id)
	c.wakeLocked(id)
}

func (c *Client) forgetStream(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.forgetStreamLocked(id)
}

// ---- sending ------------------------------------------------------------------

// sendLocked is send(): JSON to the current socket while it is open.
func (c *Client) sendLocked(frame *jsonx.Object) {
	if rc := c.conn; rc != nil && rc.open.Load() {
		rc.out.enqueue(websocket.MessageText, jsonx.Marshal(frame))
	}
}

func (c *Client) send(frame *jsonx.Object) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sendLocked(frame)
}

func (c *Client) sendBinaryLocked(kind byte, id string, payload []byte) {
	rc := c.conn
	if rc == nil || !rc.open.Load() {
		return
	}
	if len(id) > 255 {
		return // encodeRelayBinaryFrame throws
	}
	frame := make([]byte, 0, 2+len(id)+len(payload))
	frame = append(frame, kind, byte(len(id)))
	frame = append(frame, id...)
	frame = append(frame, payload...)
	rc.out.enqueue(websocket.MessageBinary, frame)
}

// sendHTTPChunk is one piece of a tunneled response body.
func (c *Client) sendHTTPChunk(id any, b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sendHTTPChunkLocked(id, b)
}

func (c *Client) sendHTTPChunkLocked(id any, b []byte) {
	c.spendLocked(jsonx.ToString(id), len(b))
	if c.proto >= 2 {
		c.sendBinaryLocked(binHChunk, jsonx.ToString(id), b)
		return
	}
	c.sendLocked(frameOf("t", "hchunk", "id", id, "b", base64.StdEncoding.EncodeToString(b)))
}

// sendSocketMessage is one message to the phone on bridged socket id.
func (c *Client) sendSocketMessage(id string, data []byte, text bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if text {
		c.spendLocked(id, len(jsonx.DecodeUTF8(data)))
	} else {
		c.spendLocked(id, len(data))
	}
	switch {
	case c.proto >= 2 && text:
		c.sendBinaryLocked(binWText, id, data)
	case c.proto >= 2:
		c.sendBinaryLocked(binWBin, id, data)
	case text:
		c.sendLocked(frameOf("t", "wmsg", "id", id, "s", jsonx.DecodeUTF8(data)))
	default:
		c.sendLocked(frameOf("t", "wmsg", "id", id, "b", base64.StdEncoding.EncodeToString(data)))
	}
}

func frameOf(kv ...any) *jsonx.Object {
	o := jsonx.NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

// Push asks the relay to deliver a push notification; false while the
// tunnel is down (the caller must not queue).
func (c *Client) Push(frame *jsonx.Object) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	rc := c.conn
	if c.state != "connected" || rc == nil || !rc.open.Load() {
		return false
	}
	rc.out.enqueue(websocket.MessageText, jsonx.Marshal(frame))
	return true
}

// waitForDrain waits while more than limit bytes are queued on the socket.
func (c *Client) waitForDrain(ctx context.Context, limit int) {
	for {
		c.mu.Lock()
		rc := c.conn
		c.mu.Unlock()
		if rc == nil || !rc.open.Load() || rc.out.buffered() <= limit {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(c.t.drainPoll):
		}
	}
}

// ---- receiving -------------------------------------------------------------------

func (c *Client) touchLocked() {
	n := nowMs()
	c.lastPhone = &n
}

func (c *Client) handleBinaryFrame(b []byte) {
	if len(b) < 2 || len(b) < 2+int(b[1]) {
		return
	}
	idEnd := 2 + int(b[1])
	id := jsonx.DecodeUTF8(b[2:idEnd])
	data := append([]byte(nil), b[idEnd:]...)
	switch b[0] {
	case binHBody:
		c.mu.Lock()
		body := c.bodies[id]
		if body == nil || !body.usable() {
			c.mu.Unlock()
			return
		}
		c.touchLocked()
		c.mu.Unlock()
		body.push(data)
	case binWBin:
		c.onPhoneSocketMessage(id, data, false)
	case binWText:
		c.onPhoneSocketMessage(id, data, true)
	}
}

func (c *Client) handleFrame(frame *jsonx.Object) {
	t, _ := frame.Val("t").(string)
	switch t {
	case "registered":
		c.mu.Lock()
		if proto := math.Floor(jsonx.ToNumber(frame.Val("proto"))); proto >= 2 {
			c.proto = int(min(proto, relayProtocol))
		} else {
			c.proto = 1
		}
		c.streamWindow = math.Inf(1)
		if w := jsonx.ToNumber(frame.Val("window")); c.proto >= 3 && !math.IsInf(w, 0) && !math.IsNaN(w) && w > 0 {
			c.streamWindow = max(minStreamWindow, w)
		}
		c.clearRegisterTimerLocked()
		c.dialStartedAt = nil
		c.lastError = nil
		n := nowMs()
		c.connectedAt = &n
		c.setStateLocked("connected")
		c.reconnectDelay = c.t.reconnectMin
		c.log("log", "Connected to relay server")
		c.mu.Unlock()
	case "ack":
		c.mu.Lock()
		c.onAckLocked(jsField(frame, "id"), jsonx.ToNumber(frame.Val("n")))
		c.mu.Unlock()
	case "error":
		c.mu.Lock()
		c.clearRegisterTimerLocked()
		msg := orDefault(frame, "message", "Relay error")
		c.setError(msg)
		c.setStateLocked("error")
		c.log("error", "Relay rejected connection:", msg)
		c.mu.Unlock()
	case "hreq":
		if c.cfg.E2E {
			// Only the relay itself can send a plaintext request on an
			// E2E pairing; serving it would defeat the encryption.
			id := jsField(frame, "id")
			c.mu.Lock()
			h := jsonx.NewObject()
			h.Set("content-type", "text/plain; charset=utf-8")
			c.sendLocked(frameOf("t", "hres", "id", id, "status", 403.0, "headers", h))
			c.sendHTTPChunkLocked(id, []byte(E2EOnlyMessage))
			c.sendLocked(frameOf("t", "hend", "id", id))
			c.forgetStreamLocked(id)
			c.mu.Unlock()
			return
		}
		c.mu.Lock()
		c.touchLocked()
		start := c.openHTTPRequestLocked(frame)
		c.mu.Unlock()
		go start()
	case "hreqend":
		c.mu.Lock()
		body := c.bodies[jsField(frame, "id")]
		c.mu.Unlock()
		if body != nil {
			body.end()
		}
	case "pushed":
		if c.cfg.OnPushResult != nil {
			c.cfg.OnPushResult(frame)
		}
	case "hcancel":
		id := jsField(frame, "id")
		c.mu.Lock()
		body := c.bodies[id]
		delete(c.bodies, id)
		f := c.httpAborts[id]
		delete(c.httpAborts, id)
		c.forgetStreamLocked(id)
		c.mu.Unlock()
		if body != nil {
			body.fail("Request cancelled by the phone")
		}
		if f != nil {
			f.cancel()
		}
	case "wopen":
		id := jsField(frame, "id")
		path := orDefault(frame, "path", "/")
		c.mu.Lock()
		c.touchLocked()
		switch {
		case path == E2ETunnelPath || strings.HasPrefix(path, E2ETunnelPath+"?"):
			c.openE2EResponderLocked(id)
		case c.cfg.E2E:
			c.sendLocked(frameOf("t", "werr", "id", id, "message", E2EOnlyMessage))
		default:
			c.openSocketLocked(id, path)
		}
		c.mu.Unlock()
	case "wmsg":
		id := jsField(frame, "id")
		if s, ok := frame.Val("s").(string); ok {
			c.onPhoneSocketMessage(id, []byte(s), true)
		} else if b, ok := frame.Val("b").(string); ok {
			c.onPhoneSocketMessage(id, b64Decode(b), false)
		}
	case "wclose":
		id := jsField(frame, "id")
		c.mu.Lock()
		c.forgetStreamLocked(id)
		if r := c.responders[id]; r != nil {
			delete(c.responders, id)
			// The phone's side of a drop is in its own report (link-drops);
			// this is when the relay told the Mac, and how long it had lived.
			code, _ := frame.Val("code").(float64)
			reason, _ := frame.Val("reason").(string)
			c.log("log", fmt.Sprintf("relay: phone tunnel %s closed after %s (code %.0f%s); %d open", shortID(id), c.tunnelAgeLocked(id), code, prefixed(" ", reason), len(c.responders)))
			delete(c.tunnelOpened, id)
			c.mu.Unlock()
			r.Destroy()
			return
		}
		if s := c.localSockets[id]; s != nil {
			delete(c.localSockets, id)
			s.close()
		}
		c.mu.Unlock()
	}
}

// onPhoneSocketMessage is a phone's WebSocket message.
func (c *Client) onPhoneSocketMessage(id string, data []byte, text bool) {
	c.mu.Lock()
	c.touchLocked()
	if r := c.responders[id]; r != nil {
		c.mu.Unlock()
		// The text/binary split tells handshake JSON from AEAD frames.
		r.OnMessage(data, text)
		return
	}
	s := c.localSockets[id]
	if s == nil {
		// A phone socket bridged to an earlier connection of ours: closing
		// it makes the phone redial now instead of timing out.
		c.sendLocked(frameOf("t", "wclose", "id", id, "code", float64(unknownTunnelClose), "reason", "Unknown tunnel; reconnect"))
		c.mu.Unlock()
		return
	}
	s.send(text, data)
	c.mu.Unlock()
}

func (c *Client) openE2EResponderLocked(id string) {
	if !c.cfg.E2E {
		// A plain pairing must never expose a decrypting endpoint.
		c.sendLocked(frameOf("t", "werr", "id", id, "message", "E2E not enabled on this desktop"))
		return
	}
	r := NewResponder(ResponderConfig{
		Code:      c.cfg.ConnectCode,
		LocalAddr: c.cfg.LocalAddr,
		Host:      c.cfg.Host,
		Phone:     c.cfg.Phone,
		Retired:   c.cfg.Retired,
		Send:      func(data []byte, text bool) { c.sendSocketMessage(id, data, text) },
		Drain: func(ctx context.Context) {
			c.waitForDrain(ctx, e2eBackpressureLimit)
			c.waitForCredit(ctx, id)
		},
		// A tunneled socket is not read while the tunnel's stream is out of credit.
		Hold:    func(ctx context.Context) { c.waitForCredit(ctx, id) },
		OnError: func(msg string) { c.log("error", "E2E tunnel error:", msg) },
		Traffic: c.traffic,
	})
	c.responders[id] = r
	c.tunnelOpened[id] = time.Now()
	c.log("log", fmt.Sprintf("relay: phone tunnel %s opened; %d open", shortID(id), len(c.responders)))
	// The tunnel is ready at once: the relay then flushes the phone's
	// queued handshake.
	c.sendLocked(frameOf("t", "wopened", "id", id))
}

// openHTTPRequestLocked registers a tunneled request (its abort and its
// streamed body, before anything waits: body frames follow `hreq` at once)
// and returns the work that answers it.
func (c *Client) openHTTPRequestLocked(req *jsonx.Object) func() {
	rawID := req.Val("id")
	id := jsonx.ToString(rawID)
	ctx, cancel := context.WithCancel(context.Background())
	me := &inflight{cancel: cancel}
	c.httpAborts[id] = me
	method := strings.ToUpper(orDefault(req, "method", "GET"))
	hasBody := method != "GET" && method != "HEAD"
	var streamed *streamedBody
	if jsonx.Truthy(req.Val("stream")) && hasBody {
		streamed = c.openStreamedBodyLocked(id)
	}
	path := jsField(req, "path")
	headers := requestHeaders(req.Val("headers"))
	var whole []byte
	if b, ok := req.Val("b").(string); ok && b != "" && hasBody && streamed == nil {
		whole = b64Decode(b)
	}
	return func() {
		defer func() {
			c.mu.Lock()
			if c.httpAborts[id] == me {
				delete(c.httpAborts, id)
			}
			c.forgetStreamLocked(id)
			var body *streamedBody
			if streamed != nil {
				body = c.bodies[id]
				delete(c.bodies, id)
			}
			c.mu.Unlock()
			cancel()
			// Answered before reading it all: the relay discards the rest.
			if body != nil {
				body.fail("Request finished")
			}
		}()
		var body io.Reader
		switch {
		case streamed != nil:
			body = streamed
		case whole != nil:
			body = bytes.NewReader(whole)
		}
		aborted := func() bool { return ctx.Err() != nil }
		herr := func(msg string) {
			if !aborted() {
				c.send(frameOf("t", "herr", "id", rawID, "message", msg))
			}
		}
		hreq, err := http.NewRequestWithContext(ctx, method, "http://"+c.cfg.LocalAddr+path, body)
		if err != nil {
			herr(fetchFailed)
			return
		}
		hreq.Header = headers
		markPhone(hreq.Header, c.cfg.Phone)
		resp, err := localHTTP.Do(hreq)
		if err != nil {
			herr(fetchFailed)
			return
		}
		defer resp.Body.Close()
		c.send(frameOf("t", "hres", "id", rawID, "status", float64(resp.StatusCode), "headers", responseHeaders(resp.Header)))
		buf := make([]byte, chunkSize)
		for {
			n, rerr := resp.Body.Read(buf)
			if n > 0 {
				c.mu.Lock()
				live := c.httpAborts[id] == me
				c.mu.Unlock()
				if !live {
					return // cancelled mid-stream
				}
				c.waitForDrain(ctx, backpressureLimit)
				c.waitForCredit(ctx, id)
				c.mu.Lock()
				live = c.httpAborts[id] == me
				if live {
					c.sendHTTPChunkLocked(rawID, append([]byte(nil), buf[:n]...))
				}
				c.traffic.http(method, path, n)
				c.mu.Unlock()
				if !live {
					return
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				herr(terminated)
				return
			}
		}
		c.send(frameOf("t", "hend", "id", rawID))
	}
}

func (c *Client) openStreamedBodyLocked(id string) *streamedBody {
	var body *streamedBody
	body = newStreamedBody(func(n int) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.bodies[id] == body {
			c.sendLocked(frameOf("t", "hack", "id", id, "n", float64(n)))
		}
	}, func(b *streamedBody) {
		b.fail("Request body cancelled")
	})
	c.bodies[id] = body
	return body
}

// openSocketLocked bridges a phone socket to a local WebSocket.
func (c *Client) openSocketLocked(id, path string) {
	if msg := wsURLError(path); msg != "" {
		c.sendLocked(frameOf("t", "werr", "id", id, "message", msg))
		return
	}
	s := newLocalSocket()
	c.localSockets[id] = s
	go func() {
		ws, _, err := websocket.Dial(s.ctx, "ws://"+c.cfg.LocalAddr+path, nil)
		c.mu.Lock()
		if c.localSockets[id] != s {
			c.mu.Unlock()
			if ws != nil {
				_ = ws.CloseNow()
			}
			return
		}
		if err != nil {
			delete(c.localSockets, id)
			c.sendLocked(frameOf("t", "wclose", "id", id, "code", float64(1006), "reason", ""))
			c.mu.Unlock()
			return
		}
		ws.SetReadLimit(localReadLimit)
		s.ws = ws
		s.out = newWSWriter()
		go s.out.run(s.ctx, ws)
		c.sendLocked(frameOf("t", "wopened", "id", id))
		c.mu.Unlock()
		for {
			typ, data, err := ws.Read(s.ctx)
			if err != nil {
				code, reason := closeOf(err)
				c.mu.Lock()
				c.forgetStreamLocked(id)
				if c.localSockets[id] == s {
					delete(c.localSockets, id)
					c.sendLocked(frameOf("t", "wclose", "id", id, "code", float64(code), "reason", reason))
				}
				c.mu.Unlock()
				s.end()
				return
			}
			c.sendSocketMessage(id, data, typ == websocket.MessageText)
			c.traffic.socket(path, data, typ == websocket.MessageText)
			// Not read again while this stream is out of credit (protocol 3).
			c.waitForCredit(s.ctx, id)
		}
	}()
}

// tunnelAgeLocked is how long phone tunnel id has been open ("312s").
func (c *Client) tunnelAgeLocked(id string) string {
	at, ok := c.tunnelOpened[id]
	if !ok {
		return "?"
	}
	return fmt.Sprintf("%.0fs", time.Since(at).Seconds())
}

// tunnelAgesLocked lists the open phone tunnels' ages ("a1b2 312s, c3d4 5s").
func (c *Client) tunnelAgesLocked() string {
	parts := make([]string, 0, len(c.responders))
	for id := range c.responders {
		parts = append(parts, shortID(id)+" "+c.tunnelAgeLocked(id))
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func prefixed(p, s string) string {
	if s == "" {
		return ""
	}
	return p + s
}
