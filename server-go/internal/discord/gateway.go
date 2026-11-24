package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

// The gateway: @discordjs/ws 1.2.3's WebSocketShard, one goroutine per
// shard owning its connection state, the way the shard's single JS thread
// does.

// Shard status (WebSocketShardStatus).
const (
	statusIdle       = 0
	statusConnecting = 1
	statusResuming   = 2
	statusReady      = 3
)

// Gateway opcodes.
const (
	opDispatch       = 0
	opHeartbeat      = 1
	opIdentify       = 2
	opResume         = 6
	opReconnect      = 7
	opInvalidSession = 9
	opHello          = 10
	opHeartbeatAck   = 11
)

// What destroy() does next (WebSocketShardDestroyRecovery, or none).
type recovery int

const (
	recNone recovery = iota
	recReconnect
	recResume
)

// The send rate limit: 115 non-crucial payloads a minute.
const (
	sendLimit  = 115
	sendWindow = 60 * time.Second
)

// readLimit is ws's maxPayload (100 MiB).
const readLimit = 100 << 20

// startOpts is what managerToFetchingStrategyOptions gives each shard,
// plus the shard ids and the stored sessions.
type startOpts struct {
	Token              string                      `json:"token"`
	Intents            json.RawMessage             `json:"intents"`
	LargeThreshold     json.RawMessage             `json:"largeThreshold"`
	InitialPresence    json.RawMessage             `json:"initialPresence"`
	IdentifyProperties json.RawMessage             `json:"identifyProperties"`
	Version            jsString                    `json:"version"`
	Encoding           jsString                    `json:"encoding"`
	URL                string                      `json:"url"`
	ShardCount         int                         `json:"shardCount"`
	ShardIDs           []int                       `json:"shardIds"`
	MaxConcurrency     int                         `json:"maxConcurrency"`
	HandshakeTimeout   *float64                    `json:"handshakeTimeout"`
	HelloTimeout       *float64                    `json:"helloTimeout"`
	ReadyTimeout       *float64                    `json:"readyTimeout"`
	Sessions           map[string]*json.RawMessage `json:"sessions"`
}

// jsString is an option Node passes as a string or a number (discord.js's
// ws.version is the number 10); it reads as URLSearchParams would print it.
type jsString string

func (s *jsString) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var v string
		err := json.Unmarshal(b, &v)
		*s = jsString(v)
		return err
	}
	var f float64
	if err := json.Unmarshal(b, &f); err != nil {
		return err
	}
	*s = jsString(strconv.FormatFloat(f, 'f', -1, 64))
	return nil
}

func msOpt(v *float64, def time.Duration) time.Duration {
	if v == nil {
		return def
	}
	if *v <= 0 {
		return 0 // no timeout
	}
	return time.Duration(*v * float64(time.Millisecond))
}

// session is SessionInfo.
type session struct {
	Sequence   float64 `json:"sequence"`
	SessionID  string  `json:"sessionId"`
	ShardID    int     `json:"shardId"`
	ShardCount int     `json:"shardCount"`
	ResumeURL  *string `json:"resumeURL,omitempty"`
}

// bot is one GoShardingStrategy: its shards, its identify throttle and the
// ordered event stream back to Node.
type bot struct {
	rt     *Runtime
	id     string
	opts   startOpts
	shards map[int]*shard
	thr    *throttle
	out    *outbox
}

// Start spawns and connects the shards of strategy id (a running one is
// stopped first). Events go to Node in order from here on.
func (rt *Runtime) Start(id string, o startOpts) error { return rt.startWith(id, o, nil) }

// startWith is Start with the events delivered in process, in order, to
// local (G21b: the bot Go owns, owned.go) instead of to Node.
func (rt *Runtime) startWith(id string, o startOpts, local func([][]byte)) error {
	if o.Token == "" {
		return errors.New("token required")
	}
	if len(o.ShardIDs) == 0 {
		o.ShardIDs = []int{0}
	}
	if o.ShardCount <= 0 {
		o.ShardCount = len(o.ShardIDs)
	}
	if o.MaxConcurrency <= 0 {
		o.MaxConcurrency = 1
	}
	b := &bot{rt: rt, id: id, opts: o, shards: map[int]*shard{}, thr: &throttle{rt: rt, max: o.MaxConcurrency, states: map[int]*throttleState{}}}
	b.out = newOutbox(rt, id, func() { go rt.Destroy(id, 0, "") })
	b.out.local = local
	for _, sid := range o.ShardIDs {
		s := &shard{b: b, id: sid, wake: make(chan struct{}, 1), stopCh: make(chan stopReq, 1), done: make(chan struct{})}
		if raw := o.Sessions[fmt.Sprint(sid)]; raw != nil && string(*raw) != "null" {
			var sess session
			if json.Unmarshal(*raw, &sess) == nil {
				s.session = &sess
			}
		}
		b.shards[sid] = s
	}
	rt.mu.Lock()
	if rt.closed {
		rt.mu.Unlock()
		b.out.close()
		return errors.New("discord runtime closed")
	}
	old := rt.bots[id]
	rt.bots[id] = b
	rt.mu.Unlock()
	if old != nil {
		old.stop(1000, "", true)
	}
	for _, s := range b.shards {
		go s.run()
	}
	return nil
}

// Send is strategy.send(shardId, payload).
func (rt *Runtime) Send(id string, shardID int, payload json.RawMessage) error {
	rt.mu.Lock()
	b := rt.bots[id]
	rt.mu.Unlock()
	if b == nil {
		return fmt.Errorf("Shard %d not found", shardID)
	}
	s := b.shards[shardID]
	if s == nil {
		return fmt.Errorf("Shard %d not found", shardID)
	}
	var head struct {
		Op int `json:"op"`
	}
	if err := json.Unmarshal(payload, &head); err != nil {
		return err
	}
	s.mu.Lock()
	s.inbox = append(s.inbox, outgoing{op: head.Op, data: compact(payload)})
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return nil
}

// Destroy is strategy.destroy({code, reason}): every shard closes (Node
// sees its closed event first) and stops.
func (rt *Runtime) Destroy(id string, code int, reason string) {
	rt.mu.Lock()
	b := rt.bots[id]
	if b != nil {
		delete(rt.bots, id)
	}
	rt.mu.Unlock()
	if b != nil {
		b.stop(code, reason, true)
	}
}

// Status is strategy.fetchStatus().
func (rt *Runtime) Status(id string) map[string]int {
	out := map[string]int{}
	rt.mu.Lock()
	b := rt.bots[id]
	rt.mu.Unlock()
	if b == nil {
		return out
	}
	for sid, s := range b.shards {
		s.mu.Lock()
		out[fmt.Sprint(sid)] = s.status
		s.mu.Unlock()
	}
	return out
}

func (b *bot) stop(code int, reason string, flush bool) {
	for _, s := range b.shards {
		select {
		case s.stopCh <- stopReq{code: code, reason: reason}:
		default:
		}
	}
	for _, s := range b.shards {
		select {
		case <-s.done:
		case <-time.After(10 * time.Second):
		}
	}
	if flush {
		b.out.flush(5 * time.Second)
	}
	b.out.close()
}

// emit queues one shard event for Node.
func (b *bot) emit(shardID int, t string, fields map[string]any) {
	ev := map[string]any{"shardId": shardID, "t": t}
	for k, v := range fields {
		ev[k] = v
	}
	b.out.push(marshal(ev))
}

// --- one shard ---

type stopReq struct {
	code   int
	reason string
}

type outgoing struct {
	op   int
	data []byte
}

type shard struct {
	b  *bot
	id int

	mu      sync.Mutex
	status  int
	session *session
	inbox   []outgoing

	wake   chan struct{}
	stopCh chan stopReq
	done   chan struct{}

	// Owned by run's goroutine.
	waitReady []outgoing // non-crucial sends made before the shard was ready: they wait for READY
	rlQueue   []outgoing // ready to go, under the send rate limit
	rlSent    int
	rlResetAt time.Time
}

func (s *shard) setStatus(v int) {
	s.mu.Lock()
	s.status = v
	s.mu.Unlock()
}

func (s *shard) getSession() *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session == nil {
		return nil
	}
	c := *s.session
	return &c
}

// setSession is strategy.updateSessionInfo: Node's copy follows.
func (s *shard) setSession(v *session) {
	s.mu.Lock()
	s.session = v
	s.mu.Unlock()
	if v == nil {
		s.b.emit(s.id, "session", map[string]any{"info": nil})
		return
	}
	s.b.emit(s.id, "session", map[string]any{"info": v})
}

func (s *shard) run() {
	defer close(s.done)
	for {
		rec, stopped := s.connection()
		s.setStatus(statusIdle)
		if stopped || rec == recNone {
			return
		}
		t := time.NewTimer(s.b.rt.cfg.ReconnectDelay)
		select {
		case <-t.C:
		case <-s.stopCh:
			t.Stop()
			return
		}
	}
}

// frame is one message (or the end) from the reader.
type frame struct {
	data []byte
	err  error
}

// conn is one connection's state (the shard's fields JS resets per
// connection).
type conn struct {
	s       *shard
	ws      *websocket.Conn
	open    bool
	ctx     context.Context
	session *session // the session internalConnect read

	isAck           bool
	lastHeartbeatAt int64
	replayed        int
	netFailure      bool
}

func nowMS() int64 { return time.Now().UnixMilli() }

// connection is internalConnect plus the connection's life: it returns
// what destroy() decided (or stopped when Node destroyed the shard).
func (s *shard) connection() (recovery, bool) {
	rt := s.b.rt
	o := &s.b.opts
	sess := s.getSession()
	base := o.URL
	if sess != nil && sess.ResumeURL != nil {
		base = *sess.ResumeURL
	}
	u := base + "?" + "v=" + url.QueryEscape(string(o.Version)) + "&encoding=" + url.QueryEscape(string(o.Encoding))
	s.setStatus(statusConnecting)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &conn{s: s, ctx: ctx, session: sess, isAck: true, lastHeartbeatAt: -1}

	dialCtx := ctx
	if d := msOpt(o.HandshakeTimeout, 30*time.Second); d > 0 {
		var dc context.CancelFunc
		dialCtx, dc = context.WithTimeout(ctx, d)
		defer dc()
	}
	type dialed struct {
		ws  *websocket.Conn
		err error
	}
	dch := make(chan dialed, 1)
	go func() {
		ws, resp, err := websocket.Dial(dialCtx, u, &websocket.DialOptions{HTTPClient: rt.cfg.HTTP, CompressionMode: websocket.CompressionDisabled})
		if err != nil && resp != nil && resp.StatusCode != 101 {
			err = fmt.Errorf("Unexpected server response: %d", resp.StatusCode)
		} else if err != nil && errors.Is(dialCtx.Err(), context.DeadlineExceeded) {
			err = errors.New("Opening handshake has timed out")
		}
		dch <- dialed{ws, err}
	}()
	var d dialed
	select {
	case d = <-dch:
	case st := <-s.stopCh:
		// destroy() of a connecting shard: the socket never opened.
		cancel()
		if r := <-dch; r.ws != nil {
			r.ws.CloseNow()
		}
		if st.code == 0 {
			st.code = 1000
		}
		s.setSession(nil)
		return recNone, true
	}
	if d.err != nil {
		if isNetworkError(d.err) {
			c.netFailure = true
		} else {
			s.b.emit(s.id, "error", map[string]any{"message": d.err.Error()})
		}
		return c.onClose(1006), false
	}
	c.ws = d.ws
	c.open = true
	c.ws.SetReadLimit(readLimit)
	s.rlSent, s.rlResetAt = 0, time.Now().Add(sendWindow)

	frames := make(chan frame, 16)
	go func() {
		for {
			_, data, err := c.ws.Read(ctx)
			select {
			case frames <- frame{data, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()

	var (
		helloT, readyT, firstBeatT, rlT *time.Timer
		beat                            *time.Ticker
		beatEvery                       time.Duration
		identifyCh                      = make(chan error, 1)
	)
	defer func() {
		for _, t := range []*time.Timer{helloT, readyT, firstBeatT, rlT} {
			if t != nil {
				t.Stop()
			}
		}
		if beat != nil {
			beat.Stop()
		}
	}()
	tc := func(t *time.Timer) <-chan time.Time {
		if t == nil {
			return nil
		}
		return t.C
	}
	var beatC <-chan time.Time
	if d := msOpt(o.HelloTimeout, 60*time.Second); d > 0 {
		helloT = time.NewTimer(d)
	}
	rlWaiting := false
	drain := func() {
		for !rlWaiting && len(s.rlQueue) > 0 && s.currentStatus() == statusReady && c.open {
			now := time.Now()
			if !now.Before(s.rlResetAt) {
				s.rlSent, s.rlResetAt = 0, now.Add(sendWindow)
			}
			if s.rlSent+1 >= sendLimit {
				wait := s.rlResetAt.Sub(now) + time.Duration(rt.cfg.Rand()*1500*float64(time.Millisecond))
				rlT = time.NewTimer(wait)
				rlWaiting = true
				return
			}
			p := s.rlQueue[0]
			s.rlQueue = s.rlQueue[1:]
			s.rlSent++
			c.write(p.data)
		}
	}
	takeInbox := func() {
		s.mu.Lock()
		in := s.inbox
		s.inbox = nil
		s.mu.Unlock()
		for _, p := range in {
			switch {
			case p.op == opHeartbeat || p.op == opIdentify || p.op == opResume:
				c.write(p.data)
			case s.currentStatus() != statusReady:
				s.waitReady = append(s.waitReady, p)
			default:
				s.rlQueue = append(s.rlQueue, p)
			}
		}
		drain()
	}
	takeInbox()

	for {
		select {
		case <-s.wake:
			takeInbox()
		case <-tc(rlT):
			rlT, rlWaiting = nil, false
			if len(s.rlQueue) > 0 && c.open {
				// The wait is over: it goes out without a second check.
				p := s.rlQueue[0]
				s.rlQueue = s.rlQueue[1:]
				s.rlSent++
				c.write(p.data)
			}
			drain()
		case st := <-s.stopCh:
			code := st.code
			if code == 0 {
				code = 1000
			}
			c.destroy(code, st.reason, recNone)
			return recNone, true
		case <-tc(helloT):
			helloT = nil
			return c.destroy(1000, "Something timed out or went wrong while waiting for an event", recReconnect), false
		case <-tc(readyT):
			readyT = nil
			return c.destroy(1000, "Something timed out or went wrong while waiting for an event", recReconnect), false
		case err := <-identifyCh:
			if err != nil {
				continue // the shard closed while waiting for its identify turn
			}
			c.write(c.identifyPayload())
			if d := msOpt(o.ReadyTimeout, 15*time.Second); d > 0 {
				readyT = time.NewTimer(d)
			}
		case <-tc(firstBeatT):
			firstBeatT = nil
			if rec, done := c.heartbeat(false); done {
				return rec, false
			}
			beat = time.NewTicker(beatEvery)
			beatC = beat.C
		case <-beatC:
			if rec, done := c.heartbeat(false); done {
				return rec, false
			}
		case f := <-frames:
			if f.err != nil {
				c.open = false
				code := websocket.CloseStatus(f.err)
				if code == -1 {
					code = 1006
					if isNetworkError(f.err) {
						c.netFailure = true
					}
				}
				return c.onClose(int(code)), false
			}
			var p struct {
				Op int             `json:"op"`
				T  *string         `json:"t"`
				S  *float64        `json:"s"`
				D  json.RawMessage `json:"d"`
			}
			if json.Unmarshal(f.data, &p) != nil {
				continue
			}
			switch p.Op {
			case opDispatch:
				t := ""
				if p.T != nil {
					t = *p.T
				}
				if s.currentStatus() == statusResuming {
					c.replayed++
				}
				switch t {
				case "READY":
					s.setStatus(statusReady)
					var d struct {
						SessionID string  `json:"session_id"`
						ResumeURL *string `json:"resume_gateway_url"`
					}
					json.Unmarshal(p.D, &d)
					seq := 0.0
					if p.S != nil {
						seq = *p.S
					}
					s.setSession(&session{Sequence: seq, SessionID: d.SessionID, ShardID: s.id, ShardCount: o.ShardCount, ResumeURL: d.ResumeURL})
					if readyT != nil {
						readyT.Stop()
						readyT = nil
					}
					s.b.emit(s.id, "ready", map[string]any{"data": json.RawMessage(compact(p.D))})
					// The sends that waited for "ready".
					s.rlQueue = append(s.rlQueue, s.waitReady...)
					s.waitReady = nil
				case "RESUMED":
					s.setStatus(statusReady)
					s.b.emit(s.id, "resumed", nil)
				}
				if cur := s.getSession(); cur != nil && p.S != nil && *p.S > cur.Sequence {
					cur.Sequence = *p.S
					s.setSession(cur)
				}
				s.b.emit(s.id, "dispatch", map[string]any{"data": json.RawMessage(compact(f.data))})
				drain()
			case opHeartbeat:
				c.heartbeat(true)
			case opReconnect:
				return c.destroy(4200, "Told to reconnect by Discord", recResume), false
			case opInvalidSession:
				resumable := string(bytes.TrimSpace(p.D)) == "true"
				if cur := s.getSession(); resumable && cur != nil {
					c.resume(cur)
				} else {
					return c.destroy(1000, "Invalid session", recReconnect), false
				}
			case opHello:
				var d struct {
					Interval float64 `json:"heartbeat_interval"`
				}
				json.Unmarshal(p.D, &d)
				s.b.emit(s.id, "hello", nil)
				if helloT != nil {
					helloT.Stop()
					helloT = nil
				}
				beatEvery = time.Duration(d.Interval * float64(time.Millisecond))
				if beatEvery <= 0 {
					beatEvery = time.Millisecond
				}
				first := time.Duration(math.Floor(d.Interval*rt.cfg.Rand())) * time.Millisecond
				firstBeatT = time.NewTimer(first)
				// internalConnect after the hello: resume a session made
				// for this shard count, else identify.
				if c.session != nil && c.session.ShardCount == o.ShardCount {
					c.resume(c.session)
				} else {
					go func() { identifyCh <- s.b.thr.wait(ctx, s.id) }()
				}
			case opHeartbeatAck:
				c.isAck = true
				ackAt := nowMS()
				s.b.emit(s.id, "heartbeat", map[string]any{"ackAt": ackAt, "heartbeatAt": c.lastHeartbeatAt, "latency": ackAt - c.lastHeartbeatAt})
			}
		}
	}
}

func (s *shard) currentStatus() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// write sends one text frame (ws.send on a socket that is not open drops it).
func (c *conn) write(data []byte) {
	if !c.open {
		return
	}
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	c.ws.Write(ctx, websocket.MessageText, data)
}

// heartbeat sends a beat; an unacknowledged previous beat (and not one
// Discord asked for) is a zombie connection: close 4200 and resume.
func (c *conn) heartbeat(requested bool) (recovery, bool) {
	if !c.isAck && !requested {
		return c.destroy(4200, "Zombie connection", recResume), true
	}
	seq := []byte("null")
	if sess := c.s.getSession(); sess != nil {
		seq = marshal(sess.Sequence)
	}
	c.write([]byte(`{"op":1,"d":` + string(seq) + `}`))
	c.lastHeartbeatAt = nowMS()
	c.isAck = false
	return recNone, false
}

func (c *conn) resume(sess *session) {
	c.s.setStatus(statusResuming)
	c.replayed = 0
	o := &c.s.b.opts
	c.write([]byte(`{"op":6,"d":{"token":` + string(marshal(o.Token)) + `,"seq":` + string(marshal(sess.Sequence)) + `,"session_id":` + string(marshal(sess.SessionID)) + `}}`))
}

// identifyPayload is identify()'s payload, in its key order.
func (c *conn) identifyPayload() []byte {
	o := &c.s.b.opts
	var b bytes.Buffer
	b.WriteString(`{"op":2,"d":{"token":`)
	b.Write(marshal(o.Token))
	b.WriteString(`,"properties":`)
	b.Write(rawOr(o.IdentifyProperties, "null"))
	b.WriteString(`,"intents":`)
	b.Write(rawOr(o.Intents, "null"))
	b.WriteString(`,"compress":false,"shard":[`)
	b.WriteString(fmt.Sprint(c.s.id, ",", o.ShardCount))
	b.WriteString(`]`)
	if truthy(o.LargeThreshold) {
		b.WriteString(`,"large_threshold":`)
		b.Write(compact(o.LargeThreshold))
	}
	if truthy(o.InitialPresence) {
		b.WriteString(`,"presence":`)
		b.Write(compact(o.InitialPresence))
	}
	b.WriteString(`}}`)
	return b.Bytes()
}

// destroy is WebSocketShard.destroy for an open or closed connection.
func (c *conn) destroy(code int, reason string, rec recovery) recovery {
	if rec != recResume {
		c.s.setSession(nil)
	}
	if c.open {
		c.open = false
		c.ws.Close(websocket.StatusCode(code), reason)
		c.s.b.emit(c.s.id, "closed", map[string]any{"code": code})
	}
	return rec
}

// onClose is WebSocketShard.onClose: Node hears the code first, then the
// close-code table decides.
func (c *conn) onClose(code int) recovery {
	c.open = false
	b := c.s.b
	b.emit(c.s.id, "closed", map[string]any{"code": code})
	fatal := func(msg string) recovery {
		b.emit(c.s.id, "error", map[string]any{"message": msg})
		return c.destroy(code, "", recNone)
	}
	switch code {
	case 1000:
		return c.destroy(code, "Got disconnected by Discord", recReconnect)
	case 4200:
		return recNone
	case 4000, 4001, 4002, 4009:
		return c.destroy(code, "", recResume)
	case 4003, 4005, 4007, 4008:
		return c.destroy(code, "", recReconnect)
	case 4004:
		return fatal("Authentication failed")
	case 4010:
		return fatal("Invalid shard")
	case 4011:
		return fatal("Sharding is required")
	case 4012:
		return fatal("Used an invalid API version")
	case 4013:
		return fatal("Used invalid intents")
	case 4014:
		return fatal("Used disallowed intents")
	}
	if c.netFailure {
		return c.destroy(code, "", recReconnect)
	}
	return c.destroy(code, "", recResume)
}

// isNetworkError is KnownNetworkErrorCodes: ECONNRESET, ECONNREFUSED,
// ETIMEDOUT, EAI_AGAIN.
func isNetworkError(err error) bool {
	if errnoIs(err, syscall.ECONNRESET, wsaeConnReset) || errnoIs(err, syscall.ECONNREFUSED, wsaeConnRefused) || errnoIs(err, syscall.ETIMEDOUT, wsaeTimedOut) {
		return true
	}
	var dns *net.DNSError
	if errors.As(err, &dns) && (dns.IsTemporary || dns.IsTimeout) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func compact(raw []byte) []byte {
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil {
		return raw
	}
	return b.Bytes()
}

func rawOr(raw json.RawMessage, def string) []byte {
	if len(bytes.TrimSpace(raw)) == 0 {
		return []byte(def)
	}
	return compact(raw)
}

// truthy is JS truthiness of a JSON value.
func truthy(raw json.RawMessage) bool {
	s := string(bytes.TrimSpace(raw))
	switch s {
	case "", "null", "false", "0", `""`, "-0":
		return false
	}
	return true
}

// --- SimpleIdentifyThrottler ---

type throttle struct {
	rt     *Runtime
	max    int
	mu     sync.Mutex
	states map[int]*throttleState
}

type throttleState struct {
	turn     chan struct{}
	resetsAt time.Time
}

// wait is waitForIdentify: one identify per window per
// shardId % max_concurrency, the next one after the window plus up to
// 1.5 s of jitter.
func (t *throttle) wait(ctx context.Context, shardID int) error {
	key := shardID % t.max
	t.mu.Lock()
	st := t.states[key]
	if st == nil {
		st = &throttleState{turn: make(chan struct{}, 1)}
		t.states[key] = st
	}
	t.mu.Unlock()
	select {
	case st.turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-st.turn }()
	window := t.rt.cfg.IdentifyWindow
	if !st.resetsAt.IsZero() {
		if diff := time.Until(st.resetsAt); diff > 0 && diff <= window {
			d := diff + time.Duration(t.rt.cfg.Rand()*float64(window)*0.3)
			tm := time.NewTimer(d)
			select {
			case <-tm.C:
			case <-ctx.Done():
				tm.Stop()
				st.resetsAt = time.Now().Add(window)
				return ctx.Err()
			}
		}
	}
	st.resetsAt = time.Now().Add(window)
	return nil
}

// --- the ordered event stream to Node ---

type outbox struct {
	rt    *Runtime
	id    string
	gone  func()
	local func([][]byte) // G21b: the events stay in Go (nil: Node's)

	mu       sync.Mutex
	evs      [][]byte
	inflight bool
	wake     chan struct{}
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
}

func newOutbox(rt *Runtime, id string, gone func()) *outbox {
	ctx, cancel := context.WithCancel(context.Background())
	o := &outbox{rt: rt, id: id, gone: gone, wake: make(chan struct{}, 1), ctx: ctx, cancel: cancel, done: make(chan struct{})}
	go o.loop()
	return o
}

func (o *outbox) push(ev []byte) {
	o.mu.Lock()
	o.evs = append(o.evs, ev)
	o.mu.Unlock()
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

func (o *outbox) loop() {
	defer close(o.done)
	for {
		select {
		case <-o.wake:
		case <-o.ctx.Done():
			return
		}
		for {
			o.mu.Lock()
			batch := o.evs
			o.evs = nil
			o.inflight = len(batch) > 0
			o.mu.Unlock()
			if len(batch) == 0 {
				break
			}
			if o.local != nil {
				o.local(batch)
				o.mu.Lock()
				o.inflight = false
				o.mu.Unlock()
				if o.ctx.Err() != nil {
					return
				}
				continue
			}
			body := []byte(`{"op":"events","id":` + string(marshal(o.id)) + `,"events":[` + string(bytes.Join(batch, []byte(","))) + `]}`)
			for {
				err := o.rt.cfg.RT(o.ctx, body)
				if err == nil || o.ctx.Err() != nil {
					break
				}
				if o.rt.cfg.Gone != nil && errors.Is(err, o.rt.cfg.Gone) {
					o.mu.Lock()
					o.evs, o.inflight = nil, false
					o.mu.Unlock()
					o.gone()
					return
				}
				o.rt.cfg.Logf("[DiscordBot] delivering gateway events to Node failed: %v", err)
				t := time.NewTimer(time.Second)
				select {
				case <-t.C:
				case <-o.ctx.Done():
					t.Stop()
				}
				if o.ctx.Err() != nil {
					break
				}
			}
			o.mu.Lock()
			o.inflight = false
			o.mu.Unlock()
			if o.ctx.Err() != nil {
				return
			}
		}
	}
}

// flush waits until every queued event reached Node (or d passed, or
// the stream ended).
func (o *outbox) flush(d time.Duration) {
	deadline := time.Now().Add(d)
	settled := 0
	for time.Now().Before(deadline) {
		select {
		case <-o.done:
			return
		default:
		}
		o.mu.Lock()
		idle := len(o.evs) == 0 && !o.inflight && len(o.wake) == 0
		o.mu.Unlock()
		if idle {
			// Twice in a row: a batch taken between the looks shows as
			// inflight on the second.
			if settled++; settled == 2 {
				return
			}
		} else {
			settled = 0
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (o *outbox) close() {
	o.cancel()
}
