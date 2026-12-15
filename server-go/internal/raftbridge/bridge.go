// Package raftbridge is channels/raft-bridge.ts in Go (G284): Alma as a
// Raft (raft.build) External Agent. Raft's inbox feeds Alma threads (one
// per Raft conversation, platform 'raft' in channel_mappings), each
// finished turn's answer is posted back, and the agent's activity dot
// follows the turns. With Config.Owned (EnvOwned in the child's env)
// Node's initializeRaftBot makes no RaftBridge: Go starts the agent at
// boot when settings.raft is enabled with a credential, and restarts it
// when a settings write changes the raft section, so an enabled agent no
// longer keeps Node awake.
package raftbridge

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/chanops"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

const (
	// EnvOwned tells Node that Go owns the agent (initializeRaftBot skips).
	EnvOwned = "ALMA_GO_RAFT_OWNED"
	// EnvNodeBot keeps the agent in Node.
	EnvNodeBot = "ALMA_NODE_RAFT_BOT"

	platform      = "raft"
	turnMax       = 60 * time.Minute
	maxReplyChars = 16000
)

// OwnedEnabled is G284's kill switch.
func OwnedEnabled() bool { return os.Getenv(EnvNodeBot) != "1" }

// Config wires the bridge.
type Config struct {
	DB       func() *sql.DB
	Settings func(context.Context) (*jsonx.Object, error) // the stored settings
	DataDir  string
	WSURL    func() string // ws://127.0.0.1:<port>/ws/threads
	HTTP     *http.Client  // to the Raft Server
	Home     string        // os.homedir(): the state file's home
	Logf     func(string, ...any)
	Owned    bool
	Now      func() time.Time
	NewID    func() string // crypto.randomUUID
	// IdlePoll and Backoff are IDLE_POLL_MS and ERROR_BACKOFF_MS (0: 60 s, 30 s).
	IdlePoll, Backoff time.Duration
}

// Service is the server's RaftBridge slot.
type Service struct {
	cfg  Config
	life sync.Mutex // initialize / restart / close, one at a time
	mu   sync.Mutex
	b    *bridge
}

// New makes the service; nothing starts before Boot.
func New(cfg Config) *Service {
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.NewID == nil {
		cfg.NewID = randomUUID
	}
	if cfg.IdlePoll <= 0 {
		cfg.IdlePoll = 60 * time.Second
	}
	if cfg.Backoff <= 0 {
		cfg.Backoff = 30 * time.Second
	}
	return &Service{cfg: cfg}
}

func randomUUID() string {
	var u [16]byte
	_, _ = rand.Read(u[:])
	u[6] = u[6]&0x0f | 0x40
	u[8] = u[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])
}

// Owned is whether Go owns the agent.
func (s *Service) Owned() bool { return s != nil && s.cfg.Owned }

// Boot is the boot's initializeRaftBot.
func (s *Service) Boot() {
	if !s.Owned() {
		return
	}
	s.life.Lock()
	defer s.life.Unlock()
	s.initialize()
}

func sub(o *jsonx.Object, k string) *jsonx.Object {
	if o == nil {
		return nil
	}
	v, _ := jsonx.AsObject(o.Val(k))
	return v
}

// initialize is initializeRaftBot: the agent, when raft.enabled with a
// credential.
func (s *Service) initialize() {
	if s.cfg.Settings == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	st, err := s.cfg.Settings(ctx)
	if err != nil {
		s.cfg.Logf("[RaftBot] Init error: %v", err)
		return
	}
	raft := sub(st, "raft")
	if raft == nil || !jsonx.Truthy(raft.Val("enabled")) || !jsonx.Truthy(raft.Val("credential")) {
		return
	}
	b := newBridge(s, str(raft.Val("credential")), str(raft.Val("serverUrl")), str(raft.Val("defaultModel")))
	s.mu.Lock()
	s.b = b
	s.mu.Unlock()
	go b.start()
}

// SettingsWritten is restartSettingsDependents' Raft line: a raft section
// that is truthy and changed restarts the agent.
func (s *Service) SettingsWritten(previous, current *jsonx.Object) {
	if !s.Owned() || current == nil {
		return
	}
	var prev any
	if previous != nil {
		prev = previous.Val("raft")
	}
	cur := current.Val("raft")
	if jsonx.Truthy(cur) && jsonx.MarshalString(prev) != jsonx.MarshalString(cur) {
		s.Restart()
	}
}

// Restart is restartRaftBot (fire-and-forget, as Node's caller treats it).
func (s *Service) Restart() {
	if !s.Owned() {
		return
	}
	go func() {
		s.life.Lock()
		defer s.life.Unlock()
		s.stopBridge()
		s.initialize()
	}()
}

// Close stops the agent (server shutdown).
func (s *Service) Close() {
	if s == nil {
		return
	}
	s.stopBridge()
}

func (s *Service) stopBridge() {
	s.mu.Lock()
	b := s.b
	s.b = nil
	s.mu.Unlock()
	if b != nil {
		b.stop()
	}
}

// Status is GET /api/raft/status: the bridge's getStatus, or the stopped
// status without one.
func (s *Service) Status() *jsonx.Object {
	s.mu.Lock()
	b := s.b
	s.mu.Unlock()
	if b == nil {
		o := jsonx.NewObject()
		o.Set("running", false)
		o.Set("connected", false)
		for _, k := range []string{"agentName", "serverName", "startedAt", "lastEventTime", "lastError"} {
			o.Set(k, nil)
		}
		return o
	}
	return b.status()
}

type turn struct {
	threadID, target string
	startedAt        time.Time
	tool             string
}

// bridge is one RaftBridge.
type bridge struct {
	s                         *Service
	cred, serverURL, defModel string
	ctx                       context.Context
	cancel                    context.CancelFunc
	kick                      chan struct{}

	cl     *client // nil until started (this.raft)
	sessMu sync.Mutex
	sess   *session

	mu         sync.Mutex
	running    bool
	rep        *reporter
	agentName  string
	serverName string
	startedAt  int64 // ms, 0: null
	lastEvent  int64
	lastError  *string
	pending    map[string]*turn
	order      []string // pending's insertion order
	delivered  map[string]string

	wsMu   sync.Mutex
	wsOpen bool
	wsOut  chan []byte
}

func newBridge(s *Service, cred, serverURL, defModel string) *bridge {
	ctx, cancel := context.WithCancel(context.Background())
	return &bridge{
		s: s, cred: cred, serverURL: serverURL, defModel: defModel,
		ctx: ctx, cancel: cancel, kick: make(chan struct{}, 1),
		pending: map[string]*turn{}, delivered: map[string]string{},
		wsOut: make(chan []byte, 64),
	}
}

func (b *bridge) logf(format string, args ...any) { b.s.cfg.Logf("[RaftBridge] "+format, args...) }

func (b *bridge) nowMS() int64 { return b.s.cfg.Now().UnixMilli() }

func (b *bridge) setError(msg string) {
	b.mu.Lock()
	b.lastError = &msg
	b.mu.Unlock()
}

func (b *bridge) clearError() {
	b.mu.Lock()
	b.lastError = nil
	b.mu.Unlock()
}

func (b *bridge) status() *jsonx.Object {
	b.mu.Lock()
	defer b.mu.Unlock()
	o := jsonx.NewObject()
	o.Set("running", b.running)
	o.Set("connected", b.running && b.agentName != "")
	nullable := func(k string, v string) {
		if v == "" {
			o.Set(k, nil)
		} else {
			o.Set(k, v)
		}
	}
	nullable("agentName", b.agentName)
	nullable("serverName", b.serverName)
	ms := func(k string, v int64) {
		if v == 0 {
			o.Set(k, nil)
		} else {
			o.Set(k, float64(v))
		}
	}
	ms("startedAt", b.startedAt)
	ms("lastEventTime", b.lastEvent)
	if b.lastError != nil {
		o.Set("lastError", *b.lastError)
	} else {
		o.Set("lastError", nil)
	}
	return o
}

// start is RaftBridge.start.
func (b *bridge) start() {
	cred := trimmed(b.cred)
	if cred == "" {
		b.setError("No agent credential")
		return
	}
	serverURL := trimmed(b.serverURL)
	if serverURL == "" {
		serverURL = DefaultServerURL
	}
	b.mu.Lock()
	if b.ctx.Err() != nil {
		b.mu.Unlock()
		return
	}
	b.running = true
	b.startedAt = b.nowMS()
	b.rep = &reporter{base: serverURL, cred: cred, http: b.s.cfg.HTTP, logf: b.logf, now: b.s.cfg.Now, newID: b.s.cfg.NewID}
	b.mu.Unlock()
	// createRaftAgent: a configuration it refuses throws out of start.
	base, err := requireServerURL(serverURL)
	if err == nil {
		_, err = requireCredential(cred)
	}
	if err != nil {
		b.setError(err.Error())
		b.s.cfg.Logf("[RaftBot] Failed to start: %v", err)
		return
	}
	b.sessMu.Lock()
	b.sess = newSession(StatePath(b.s.cfg.Home, cred))
	b.sessMu.Unlock()
	cl := &client{base: base, cred: cred, http: b.s.cfg.HTTP}
	agent, server, oerr := cl.whoami(b.ctx)
	b.mu.Lock()
	b.cl = cl
	if oerr != nil {
		msg := oerr.message
		b.lastError = &msg
	} else {
		b.agentName, b.serverName, b.lastError = agent, server, nil
	}
	b.mu.Unlock()
	if oerr != nil {
		b.logf("whoami failed: %s", oerr.message)
	} else {
		b.logf("connected as %s on %s", agent, server)
		b.rep.report(report{status: "online"})
	}
	if b.ctx.Err() != nil {
		return
	}
	go b.wsLoop()
	go b.wakeLoop()
	go b.inboxLoop()
}

// stop is RaftBridge.stop.
func (b *bridge) stop() {
	b.mu.Lock()
	b.running = false
	b.cancel()
	b.pending = map[string]*turn{}
	b.order = nil
	rep := b.rep
	b.rep = nil
	b.mu.Unlock()
	if rep != nil {
		rep.report(report{status: "offline", hook: "SessionEnd"})
		rep.idle(3 * time.Second)
	}
}

// reportStatus is reportStatus: working while a turn runs a tool,
// thinking while one runs, else online. b.mu is held.
func (b *bridge) reportStatus(hook, tool string) {
	if b.rep == nil {
		return
	}
	running := ""
	for _, id := range b.order {
		if t := b.pending[id]; t != nil && t.tool != "" {
			running = t.tool
			break
		}
	}
	r := report{status: "online", hook: hook, tool: tool}
	switch {
	case running != "":
		r.status, r.detail = "working", "Running "+running
	case len(b.pending) > 0:
		r.status = "thinking"
	}
	b.rep.report(r)
}

func (b *bridge) deletePending(threadID string) bool {
	if b.pending[threadID] == nil {
		return false
	}
	delete(b.pending, threadID)
	for i, id := range b.order {
		if id == threadID {
			b.order = append(b.order[:i:i], b.order[i+1:]...)
			break
		}
	}
	return true
}

func (b *bridge) sleep(d time.Duration, wakeable bool) {
	t := time.NewTimer(d)
	defer t.Stop()
	var kick chan struct{}
	if wakeable {
		kick = b.kick
	}
	select {
	case <-b.ctx.Done():
	case <-t.C:
	case <-kick:
	}
}

// ── Raft side ──

// wakeLoop is wakeLoop: content-free wake-ups cut the idle wait short.
func (b *bridge) wakeLoop() {
	for b.ctx.Err() == nil {
		err := b.cl.wakeStream(b.ctx, func() {
			b.mu.Lock()
			b.lastEvent = b.nowMS()
			b.mu.Unlock()
			select {
			case b.kick <- struct{}{}:
			default:
			}
		}, func(ctx context.Context, d time.Duration) {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
			case <-t.C:
			}
		})
		if b.ctx.Err() != nil || err == nil {
			return
		}
		var we *wakeError
		if !errors.As(err, &we) {
			b.logf("wake stream stopped: %v", err)
			b.sleep(b.s.cfg.Backoff, false)
			continue
		}
		b.logf("wake stream stopped: %s", we.code)
		switch we.code {
		case "credential_revoked", "credential_expired":
			b.setError(we.code)
			return
		case "stream_unavailable", "invalid_request":
			return
		}
		b.sleep(b.s.cfg.Backoff, false)
	}
}

// inboxLoop is inboxLoop: commit what the previous pass handed to Alma,
// check, dispatch; poll every minute unless a wake-up comes first.
func (b *bridge) inboxLoop() {
	for b.ctx.Err() == nil {
		b.commit()
		bt, oerr := b.check()
		if b.ctx.Err() != nil {
			return
		}
		if oerr != nil {
			b.setError(oerr.message)
			b.logf("inbox check failed: %s", oerr.message)
			b.sleep(b.s.cfg.Backoff, false)
			continue
		}
		b.clearError()
		if len(bt.messages) > 0 {
			b.mu.Lock()
			b.lastEvent = b.nowMS()
			b.mu.Unlock()
			b.handleBatch(bt.messages)
		}
		if !(len(bt.messages) > 0 && bt.hasMore) {
			b.sleep(b.s.cfg.IdlePoll, true)
		}
	}
}

func (b *bridge) saveState() {
	if err := b.sess.save(); err != nil {
		b.logf("state save failed: %v", err)
	}
}

// commit is inbox.commit().
func (b *bridge) commit() {
	b.sessMu.Lock()
	defer b.sessMu.Unlock()
	b.sess.ensureLoaded()
	if b.sess.commit(nil) != nil {
		b.saveState()
	}
}

// check is inbox.check({limit: 50}) through the state session.
func (b *bridge) check() (*batch, *opError) {
	b.sessMu.Lock()
	defer b.sessMu.Unlock()
	b.sess.ensureLoaded()
	since := "latest"
	cur := b.sess.cursor
	if cur != nil {
		since = jsonx.FormatNumber(*cur)
	}
	bt, oerr := b.cl.events(b.ctx, since, 50)
	if oerr != nil {
		return nil, oerr
	}
	b.sess.recordExactSeen(bt.messages)
	b.sess.dirty = true
	if cur != nil {
		b.sess.commit(cur)
	}
	if bt.ackMode == "cursor" && len(bt.messages) > 0 {
		b.sess.setPending(bt.cursor)
	}
	b.saveState()
	return bt, nil
}

// handleBatch is handleBatch: one dispatch per conversation, the agent's
// own messages left out.
func (b *bridge) handleBatch(ms []*message) {
	b.mu.Lock()
	me := b.agentName
	b.mu.Unlock()
	by := map[string][]*message{}
	var order []string
	for _, m := range ms {
		if m.deleted {
			continue
		}
		if m.senderType == "agent" && m.senderName != "" && m.senderName == me {
			continue
		}
		if _, ok := by[m.target]; !ok {
			order = append(order, m.target)
		}
		by[m.target] = append(by[m.target], m)
	}
	for _, t := range order {
		if err := b.dispatch(t, by[t]); err != nil {
			b.logf("dispatch failed for %s %v", t, err)
		}
	}
}

// ── Alma side ──

var errNoDB = errors.New("database not open")

func (b *bridge) db() (*sql.DB, error) {
	if b.s.cfg.DB == nil {
		return nil, errNoDB
	}
	if db := b.s.cfg.DB(); db != nil {
		return db, nil
	}
	return nil, errNoDB
}

func (b *bridge) opCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(b.ctx, 10*time.Second)
}

func (b *bridge) settings() *jsonx.Object {
	if b.s.cfg.Settings == nil {
		return jsonx.NewObject()
	}
	ctx, cancel := b.opCtx()
	defer cancel()
	o, err := b.s.cfg.Settings(ctx)
	if err != nil || o == nil {
		return jsonx.NewObject()
	}
	return o
}

// or is a || b || ….
func or(vs ...any) any {
	for _, v := range vs {
		if jsonx.Truthy(v) {
			return v
		}
	}
	return vs[len(vs)-1]
}

// mapping is channelMappingService.getOrCreateMapping('raft', target,
// target, model, workspaceId).
func (b *bridge) mapping(target string, model, workspaceID any) (string, bool, error) {
	db, err := b.db()
	if err != nil {
		return "", false, err
	}
	ctx, cancel := b.opCtx()
	defer cancel()
	var threadID string
	err = db.QueryRowContext(ctx, `SELECT thread_id FROM channel_mappings WHERE platform = ? AND external_chat_id = ? AND external_user_id = ? AND is_active = 1`, platform, target, target).Scan(&threadID)
	if err == nil {
		return threadID, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}
	// channelMappingService titles a new mapping's thread "Telegram Chat";
	// dispatch renames it.
	threadID, err = chanops.CreateThread(ctx, db, "Telegram Chat", model, workspaceID, nil)
	if err != nil {
		return "", false, err
	}
	now := b.s.cfg.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	if _, err := db.ExecContext(ctx, `INSERT INTO channel_mappings (id, platform, external_chat_id, external_user_id, thread_id, is_active, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 1, ?, ?)`,
		randomUUID(), platform, target, target, threadID, now, now); err != nil {
		return "", false, err
	}
	return threadID, true, nil
}

func (b *bridge) threadModel(threadID string) any {
	db, err := b.db()
	if err != nil {
		return nil
	}
	ctx, cancel := b.opCtx()
	defer cancel()
	var m sql.NullString
	if db.QueryRowContext(ctx, `SELECT model FROM chat_threads WHERE id = ?`, threadID).Scan(&m) != nil || !m.Valid {
		return nil
	}
	return m.String
}

func obj(kv ...any) *jsonx.Object {
	o := jsonx.NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

// dispatch is dispatch: one conversation's new messages, a new turn or
// folded into the running one.
func (b *bridge) dispatch(target string, ms []*message) error {
	text := userText(ms)
	if text == "" {
		return nil
	}
	st := b.settings()
	var defModel any
	if b.defModel != "" {
		defModel = b.defModel
	}
	raftModel := or(sub(st, "raft").Val("defaultModel"), defModel)
	defaultModel := or(raftModel, sub(st, "chat").Val("defaultModel"))
	var workspaceID any
	if db, err := b.db(); err == nil {
		ctx, cancel := b.opCtx()
		if id, err := chanops.Workspace(ctx, db, st, b.s.cfg.DataDir, platform, target); err == nil && id != "" {
			workspaceID = id
		}
		cancel()
	}
	threadID, isNew, err := b.mapping(target, defaultModel, workspaceID)
	if err != nil {
		return err
	}
	if isNew {
		if db, err := b.db(); err == nil {
			ctx, cancel := b.opCtx()
			if err := chanops.UpdateThread(ctx, db, threadID, "title", "Raft "+target); err != nil {
				b.logf("thread title failed: %v", err)
			}
			cancel()
		}
	}
	model := or(raftModel, b.threadModel(threadID), defaultModel)
	if !jsonx.Truthy(model) {
		b.send(target, "No model configured. Please set a default model in Alma settings.")
		return nil
	}
	if !b.wsIsOpen() {
		b.waitForSocket()
	}
	if !b.wsIsOpen() {
		return errors.New("Alma connection not available")
	}
	userMessage := obj("role", "user", "parts", []any{obj("type", "text", "text", text)})
	b.mu.Lock()
	if b.pending[threadID] != nil {
		b.mu.Unlock()
		err := b.wsSend("steer_generation", obj("threadId", threadID, "model", model, "userMessage", userMessage, "source", platform))
		b.mu.Lock()
		b.reportStatus("UserPromptSubmit", "")
		b.mu.Unlock()
		return err
	}
	b.pending[threadID] = &turn{threadID: threadID, target: target, startedAt: b.s.cfg.Now()}
	b.order = append(b.order, threadID)
	b.reportStatus("UserPromptSubmit", "")
	agent, server := b.agentName, b.serverName
	b.mu.Unlock()
	return b.wsSend("generate_response", obj("threadId", threadID, "model", model, "userMessage", userMessage, "ephemeralContext", ephemeral(agent, server, target), "source", platform))
}

// ephemeral is dispatch's ephemeralContext.
func ephemeral(agent, server, target string) string {
	if agent == "" {
		agent = "alma"
	}
	e := "[System: This message came from Raft (raft.build), where you are the agent @" + agent
	if server != "" {
		e += ` on the server "` + server + `"`
	}
	e += ". Conversation: " + target
	if strings.HasPrefix(target, "dm:") {
		e += " (a direct message)"
	} else {
		e += " (a channel; each line starts with who said it)"
	}
	return e + ". Your text reply is posted back to this conversation automatically, as Markdown — do not post it yourself.]"
}

func (b *bridge) waitForSocket() {
	deadline := time.Now().Add(10 * time.Second)
	for !b.wsIsOpen() && time.Now().Before(deadline) && b.ctx.Err() == nil {
		select {
		case <-b.ctx.Done():
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// --- /ws/threads ---

var errWSClosed = errors.New("WebSocket is not open")

func (b *bridge) wsIsOpen() bool {
	b.wsMu.Lock()
	defer b.wsMu.Unlock()
	return b.wsOpen
}

func (b *bridge) wsSend(typ string, data *jsonx.Object) error {
	raw := jsonx.Marshal(obj("type", typ, "data", data))
	b.wsMu.Lock()
	defer b.wsMu.Unlock()
	if !b.wsOpen {
		return errWSClosed
	}
	select {
	case b.wsOut <- raw:
		return nil
	default:
		return errors.New("WebSocket send queue full")
	}
}

// wsLoop is connectWebSocket: the socket comes back after 1 s, doubling
// to at most 30 s; a connection that opens resets the delay.
func (b *bridge) wsLoop() {
	attempts := 0
	for b.ctx.Err() == nil {
		if b.wsConnectOnce() {
			attempts = 0
		}
		if b.ctx.Err() != nil {
			return
		}
		delay := time.Second << min(attempts, 5)
		if delay > 30*time.Second {
			delay = 30 * time.Second
		}
		attempts++
		select {
		case <-b.ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func (b *bridge) wsConnectOnce() bool {
	wsURL := ""
	if b.s.cfg.WSURL != nil {
		wsURL = b.s.cfg.WSURL()
	}
	if wsURL == "" {
		return false
	}
	dctx, dcancel := context.WithTimeout(b.ctx, 10*time.Second)
	conn, _, err := websocket.Dial(dctx, wsURL, nil)
	dcancel()
	if err != nil {
		b.logf("WS error: %v", err)
		return false
	}
	conn.SetReadLimit(64 << 20)
	defer conn.CloseNow()
	b.wsMu.Lock()
	b.wsOpen = true
	for len(b.wsOut) > 0 {
		<-b.wsOut
	}
	b.wsMu.Unlock()
	defer func() {
		b.wsMu.Lock()
		b.wsOpen = false
		b.wsMu.Unlock()
	}()
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-b.ctx.Done():
				return
			case <-done: // this socket is gone; the next one has its own writer
				return
			case raw := <-b.wsOut:
				wctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
				err := conn.Write(wctx, websocket.MessageText, raw)
				cancel()
				if err != nil {
					conn.CloseNow()
					return
				}
			}
		}
	}()
	for {
		_, data, err := conn.Read(b.ctx)
		if err != nil {
			return true
		}
		v, err := jsonx.Parse(data)
		if err != nil {
			b.logf("WS parse error: %v", err)
			continue
		}
		m, _ := jsonx.AsObject(v)
		b.handleWS(m)
	}
}

// handleWS is handleWsMessage.
func (b *bridge) handleWS(m *jsonx.Object) {
	if m == nil {
		return
	}
	data := sub(m, "data")
	threadID, _ := data.Val("threadId").(string)
	if threadID == "" {
		return
	}
	switch m.Val("type") {
	case "generation_completed":
		id, _ := data.Val("assistantMessageId").(string)
		go b.complete(threadID, id)
	case "generation_error":
		e := data.Val("error")
		msg := "Unknown error"
		if jsonx.Truthy(e) {
			msg = jsonx.ToString(e)
		}
		go b.fail(threadID, msg)
	case "generation_stopped":
		b.mu.Lock()
		if b.deletePending(threadID) {
			b.reportStatus("Stop", "")
		}
		b.mu.Unlock()
	case "message_delta":
		b.trackTool(threadID, data.Val("deltas"))
	}
	b.expireStale()
}

func (b *bridge) expireStale() {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.s.cfg.Now()
	expired := false
	for _, id := range append([]string(nil), b.order...) {
		if t := b.pending[id]; t != nil && now.Sub(t.startedAt) > turnMax {
			b.deletePending(id)
			expired = true
		}
	}
	if expired {
		b.reportStatus("", "")
	}
}

// trackTool is trackTool: a new tool part starts working; a new text or
// reasoning part is the model again.
func (b *bridge) trackTool(threadID string, deltas any) {
	ds, ok := deltas.([]any)
	if !ok {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.pending[threadID]
	if t == nil {
		return
	}
	for _, d := range ds {
		do, _ := jsonx.AsObject(d)
		if do == nil || do.Val("type") != "part_add" {
			continue
		}
		tool := toolName(do.Val("part"))
		if tool != "" && tool == t.tool {
			continue
		}
		t.tool = tool
		if tool != "" {
			b.reportStatus("PreToolUse", tool)
		} else {
			b.reportStatus("", "")
		}
	}
}

type storedMessage struct {
	id  string
	msg *jsonx.Object
}

func (b *bridge) threadMessages(threadID string) ([]storedMessage, error) {
	db, err := b.db()
	if err != nil {
		return nil, err
	}
	rows, err := threadshttp.ThreadMessages(db, threadID)
	if err != nil {
		return nil, err
	}
	out := make([]storedMessage, 0, len(rows))
	for _, r := range rows {
		ro, _ := jsonx.AsObject(r)
		if ro == nil || jsonx.Truthy(ro.Val("parentToolCallId")) {
			continue
		}
		msg := ro.Val("message")
		if s, ok := msg.(string); ok {
			v, err := jsonx.Parse([]byte(s))
			if err != nil {
				return nil, err
			}
			msg = v
		}
		m, _ := jsonx.AsObject(msg)
		id := jsonx.ToString(ro.Val("id"))
		out = append(out, storedMessage{id: id, msg: m})
	}
	return out, nil
}

// complete is complete: the turn's answer goes back to its conversation.
func (b *bridge) complete(threadID, assistantMessageID string) {
	b.mu.Lock()
	t := b.pending[threadID]
	if t == nil {
		b.mu.Unlock()
		return
	}
	b.deletePending(threadID)
	b.reportStatus("Stop", "")
	b.mu.Unlock()
	msgs, err := b.threadMessages(threadID)
	if err != nil {
		b.logf("complete failed: %v", err)
		return
	}
	var answer *storedMessage
	if assistantMessageID != "" {
		for i := range msgs {
			if msgs[i].id == assistantMessageID {
				answer = &msgs[i]
				break
			}
		}
	}
	if answer == nil {
		for i := len(msgs) - 1; i >= 0; i-- {
			if msgs[i].msg != nil && msgs[i].msg.Val("role") == "assistant" {
				answer = &msgs[i]
				break
			}
		}
	}
	if answer == nil {
		return
	}
	b.mu.Lock()
	if b.delivered[threadID] == answer.id {
		b.mu.Unlock()
		return
	}
	b.delivered[threadID] = answer.id
	b.mu.Unlock()
	var parts []any
	if answer.msg != nil {
		parts, _ = answer.msg.Val("parts").([]any)
	}
	text := answerText(parts)
	if text == "" {
		return
	}
	if cut := cut16(text, maxReplyChars); cut != text {
		text = cut + "\n…"
	}
	b.send(t.target, text)
}

// fail is fail: the error goes back as the turn's answer.
func (b *bridge) fail(threadID, msg string) {
	b.mu.Lock()
	t := b.pending[threadID]
	if t == nil {
		b.mu.Unlock()
		return
	}
	b.deletePending(threadID)
	if b.rep != nil {
		b.rep.report(report{status: "error", detail: msg, hook: "StopFailure"})
	}
	b.mu.Unlock()
	b.send(t.target, "⚠️ "+msg)
}

// send is send: a send held because newer messages arrived goes ahead
// with the same key (those messages reach Alma through the inbox).
func (b *bridge) send(target, content string) {
	b.mu.Lock()
	cl := b.cl
	b.mu.Unlock()
	if cl == nil {
		return
	}
	key := b.s.cfg.NewID()
	for attempt := 0; attempt < 3; attempt++ {
		h, oerr := b.sendOnce(cl, target, content, key)
		if oerr != nil {
			b.setError(oerr.message)
			b.logf("send failed: %s %s", target, oerr.message)
			return
		}
		if h == nil {
			return
		}
		b.sessMu.Lock()
		b.sess.recordHeld(target, h)
		b.sessMu.Unlock()
		if h.idempotencyKey != "" {
			key = h.idempotencyKey
		}
	}
	b.logf("send still held after retries: %s", target)
}

// sendOnce is messages.send through the state session.
func (b *bridge) sendOnce(cl *client, target, content, key string) (*held, *opError) {
	b.sessMu.Lock()
	defer b.sessMu.Unlock()
	b.sess.ensureLoaded()
	body := obj("target", target, "content", content, "idempotencyKey", key)
	b.sess.attest(body, target)
	h, oerr := cl.sendV2(b.ctx, target, jsonx.Marshal(body), key)
	if oerr != nil {
		return nil, oerr
	}
	hash := contentHash(target, content)
	if h != nil {
		b.sess.rememberContinuation(target, h.idempotencyKey, hash, b.s.cfg.Now())
	} else {
		b.sess.forgetContinuation(target, hash)
	}
	b.saveState()
	return h, nil
}
