// Package heartbeat is the Go side of heartbeatService.ts (B12): the
// heartbeat config (settings.heartbeat, kept in memory as the Node service
// did), its interval timer and the 3 /api/heartbeat routes. A tick is still
// Node's: the timer asks Node (POST /__alma_go/heartbeat {op:"tick"}) to run
// HeartbeatService.tick, which owns the socket, the heartbeat thread, group
// patrol and Telegram delivery.
package heartbeat

import (
	"context"
	"io"
	"log"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "heartbeat"

// NodeBridgePath is where Node tells Go its HeartbeatService started.
const NodeBridgePath = "/__alma_go/heartbeat-node"

// Settings is the part of settings.Service the heartbeat needs.
type Settings interface {
	Stored(ctx context.Context) (*jsonx.Object, error)
	Mutate(ctx context.Context, fn func(settings *jsonx.Object) error) (*jsonx.Object, error)
}

// Service is the heartbeat timer and config. The zero value is Node's
// heartbeatService === null.
type Service struct {
	Settings Settings
	// Node runs an op of Node's HeartbeatService (configure, tick, status).
	Node func(ctx context.Context, body any) (any, error)
	// BodyFunc is req.body for the PUT route (the cron package's ReqBody).
	BodyFunc func(r *http.Request, body []byte, over bool) (any, error)
	// Idle (G22) reports a lazy Node child that has not started; nil:
	// never. Node starts its HeartbeatService at every boot (and a lazy
	// launch with the heartbeat on starts Node at once), so while it is
	// idle the reads answer what that start would leave: the loaded config,
	// running, no heartbeat yet.
	Idle func() bool
	// Go (G36) runs the ticks of SelfStart's timer itself; nil: they wake
	// Node.
	Go *GoTick
	// Owned (G211) reports that Go holds the heartbeat for the whole run,
	// Node up or not: its ticks are Go's and Node's HeartbeatService does
	// not start. nil: never.
	Owned func() bool
	// Release (G211) hands a held heartbeat to Node (a tick Go cannot run);
	// false: it was not Go's.
	Release func() bool

	mu      sync.Mutex
	started bool
	config  *jsonx.Object
	stopT   chan struct{}
	waking  bool // G22: a tick of SelfStart's timer is waiting for Node

	gmu sync.Mutex // G36: the state of the ticks Go runs
	g   goState
}

// G22: how long a tick of SelfStart's timer waits for Node's start, and
// how often it asks again.
var (
	wakeWindow = 2 * time.Minute
	wakeEvery  = 500 * time.Millisecond
)

func defaultConfig() *jsonx.Object {
	gp := jsonx.NewObject()
	gp.Set("enabled", true)
	gp.Set("cooldownMinutes", float64(30))
	gp.Set("quietMinutes", float64(5))
	gp.Set("maxGroupsPerTick", float64(3))
	c := jsonx.NewObject()
	c.Set("enabled", false)
	c.Set("intervalMinutes", float64(30))
	c.Set("activeHoursStart", float64(8))
	c.Set("activeHoursEnd", float64(23))
	c.Set("groupPatrol", gp)
	return c
}

// spread is {...v} for a JSON value.
func spread(dst *jsonx.Object, v any) {
	switch x := v.(type) {
	case *jsonx.Object:
		for _, k := range x.Keys() {
			dst.Set(k, x.Val(k))
		}
	case []any:
		for i, e := range x {
			dst.Set(jsonx.FormatNumber(float64(i)), e)
		}
	case string:
		for i, r := range []rune(x) { // BMP; astral chars split in JS
			dst.Set(jsonx.FormatNumber(float64(i)), string(r))
		}
	}
}

func ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Second)
}

// loadConfig: {...DEFAULT, ...settings.heartbeat} when that is truthy.
func (s *Service) loadConfig() {
	if next := s.storedConfig(); next != nil {
		s.config = next
	}
}

// storedConfig is loadConfig's new config, nil when it keeps the old one.
func (s *Service) storedConfig() *jsonx.Object {
	c, cancel := ctx()
	defer cancel()
	st, err := s.Settings.Stored(c)
	if err != nil {
		log.Printf("[Heartbeat] Failed to load config: %v", err)
		return nil
	}
	if st == nil {
		return nil
	}
	hb, ok := st.Get("heartbeat")
	if !ok || !jsonx.Truthy(hb) {
		return nil
	}
	next := defaultConfig()
	spread(next, hb)
	return next
}

// idleConfig is the config a Node started now would load: nil when Node
// is not idle.
func (s *Service) idleConfig() *jsonx.Object {
	if !s.owned() && (s.Idle == nil || !s.Idle()) {
		return nil
	}
	if c := s.storedConfig(); c != nil {
		return c
	}
	return defaultConfig()
}

// EnabledIn reports whether settings st turn the heartbeat on
// ({...DEFAULT, ...settings.heartbeat}.enabled).
func EnabledIn(st *jsonx.Object) bool {
	if st == nil {
		return false
	}
	hb := st.Val("heartbeat")
	if !jsonx.Truthy(hb) {
		return false
	}
	c := defaultConfig()
	spread(c, hb)
	return jsonx.Truthy(c.Val("enabled"))
}

// saveConfig: settings.heartbeat = {...config, ...patch}.
func (s *Service) saveConfig(patch any) {
	c, cancel := ctx()
	defer cancel()
	var hb *jsonx.Object
	_, err := s.Settings.Mutate(c, func(st *jsonx.Object) error {
		hb = s.config.Clone()
		spread(hb, patch)
		st.Set("heartbeat", hb)
		return nil
	})
	if err != nil {
		log.Printf("[Heartbeat] Failed to save config: %v", err)
		return
	}
	s.config = hb
}

func (s *Service) stopTimer() {
	if s.stopT != nil {
		close(s.stopT)
		s.stopT = nil
	}
}

// startTimer is start() without the Node half: loadConfig, then the
// interval when enabled.
func (s *Service) startTimer() {
	s.loadConfig()
	if !jsonx.Truthy(s.config.Val("enabled")) {
		return
	}
	ms := jsonx.ToNumber(s.config.Val("intervalMinutes")) * 60 * 1000
	// setInterval: NaN, < 1 or > 2^31-1 ms is 1 ms.
	if !(ms >= 1) || ms > math.MaxInt32 {
		ms = 1
	}
	d := time.Duration(ms * float64(time.Millisecond))
	stop := make(chan struct{})
	s.stopT = stop
	go func() {
		tk := time.NewTicker(d)
		defer tk.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tk.C:
				go s.tick()
			}
		}
	}()
}

func (s *Service) tick() {
	s.mu.Lock()
	self := !s.started
	if self && s.waking {
		s.mu.Unlock()
		return
	}
	s.waking = self
	s.mu.Unlock()
	if self {
		if s.goTick() || (s.owned() && !s.adopt()) { // G36, G211
			s.mu.Lock()
			s.waking = false
			s.mu.Unlock()
			return
		}
		s.wakeTick()
		return
	}
	b := jsonx.NewObject()
	b.Set("op", "tick")
	c, cancel := ctx()
	defer cancel()
	if _, err := s.Node(c, b); err != nil {
		log.Printf("[Heartbeat] tick: %v", err)
	}
}

// SelfStart (G22) starts the interval for a lazy launch with the heartbeat
// on, Node idle: Node's start() at boot would have, and the launch no
// longer starts Node for it. A no-op once Node's service started.
func (s *Service) SelfStart() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started || s.stopT != nil {
		return
	}
	s.config = defaultConfig()
	s.startTimer()
	if s.Go.on() && s.stopT != nil { // G36: start()'s ensureHeartbeatMd
		s.Go.ensureHeartbeatMd()
	}
}

// wakeTick is a tick of SelfStart's timer: the op wakes Node, whose start
// (op start) restarts the interval; the tick is then Node's, sent again
// until Node took it (tick() returns early while its socket is not open,
// before it sets lastHeartbeatTime).
func (s *Service) wakeTick() {
	defer func() {
		s.mu.Lock()
		s.waking = false
		s.mu.Unlock()
	}()
	op := func(name string) any {
		b := jsonx.NewObject()
		b.Set("op", name)
		c, cancel := ctx()
		defer cancel()
		v, err := s.Node(c, b)
		if err != nil {
			log.Printf("[Heartbeat] %s: %v", name, err)
		}
		return v
	}
	end := time.Now().Add(wakeWindow)
	op("status") // starts Node
	for !s.Started() {
		s.mu.Lock()
		gone := s.stopT == nil
		s.mu.Unlock()
		if gone || time.Now().After(end) {
			return
		}
		time.Sleep(wakeEvery)
	}
	for time.Now().Before(end) && s.Started() {
		op("tick")
		if o, ok := jsonx.AsObject(op("status")); ok && jsonx.Truthy(o.Val("lastHeartbeat")) {
			return
		}
		time.Sleep(wakeEvery)
	}
}

// Start is Node's initializeHeartbeatService in Go mode (Node already ran
// its own start(): config, HEARTBEAT.md, socket).
func (s *Service) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopTimer()
	s.started = true
	s.config = defaultConfig()
	s.startTimer()
}

// Started reports whether Node's HeartbeatService has started (op start).
func (s *Service) Started() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.started
}

// Stop is heartbeatService.stop() + null (the Node child gone).
func (s *Service) Stop() {
	s.mu.Lock()
	s.stopTimer()
	s.started = false
	s.config = nil
	s.mu.Unlock()
	// Turning Heartbeat off and on again starts clean: a reply still
	// awaited no longer skips every tick after (Discord: lantian_x).
	s.gmu.Lock()
	s.g.active = ""
	s.gmu.Unlock()
}

// Register adds the 3 routes.
func Register(r *router.Registry, s *Service) {
	r.Handle(http.MethodGet, "/api/heartbeat/config", Group, false, s.getConfig)
	r.Handle(http.MethodPut, "/api/heartbeat/config", Group, true, s.putConfig)
	r.Handle(http.MethodGet, "/api/heartbeat/status", Group, false, s.status)
}

func (s *Service) getConfig(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	s.mu.Lock()
	var out *jsonx.Object
	if s.started {
		out = s.config.Clone()
	}
	s.mu.Unlock()
	if out == nil {
		if out = s.idleConfig(); out == nil {
			out = jsonx.NewObject()
			out.Set("enabled", false)
		}
	}
	httpx.JSON(w, r, http.StatusOK, out)
	return nil
}

func (s *Service) putConfig(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	b, err := s.BodyFunc(r, body, over)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owned() { // G211
		s.putOwned(b)
		httpx.JSON(w, r, http.StatusOK, s.config.Clone())
		return nil
	}
	if !s.started {
		s.started = true
		s.config = defaultConfig()
	}
	s.saveConfig(b)
	// restart(): stop + start, the timer here and the rest in Node.
	s.stopTimer()
	s.startTimer()
	op := jsonx.NewObject()
	op.Set("op", "configure")
	c, cancel := ctx()
	defer cancel()
	if _, err := s.Node(c, op); err != nil {
		log.Printf("[Heartbeat] configure: %v", err)
	}
	httpx.JSON(w, r, http.StatusOK, s.config.Clone())
	return nil
}

func (s *Service) status(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	s.mu.Lock()
	started := s.started
	var cfg any
	if started {
		cfg = s.config.Clone()
	}
	s.mu.Unlock()
	if !started {
		if c := s.idleConfig(); c != nil { // G22: Node's start, no heartbeat yet
			out := jsonx.NewObject()
			out.Set("running", true)
			out.Set("lastHeartbeat", s.lastGoTick())
			out.Set("config", c)
			httpx.JSON(w, r, http.StatusOK, out)
			return nil
		}
	}
	var last any
	if started {
		op := jsonx.NewObject()
		op.Set("op", "status")
		c, cancel := ctx()
		v, err := s.Node(c, op)
		cancel()
		if err != nil {
			return err
		}
		if o, ok := jsonx.AsObject(v); ok {
			last = o.Val("lastHeartbeat")
		}
	}
	if !jsonx.Truthy(last) {
		last = nil
	}
	out := jsonx.NewObject()
	out.Set("running", started)
	out.Set("lastHeartbeat", last)
	out.Set("config", cfg)
	httpx.JSON(w, r, http.StatusOK, out)
	return nil
}

// ServeNode answers Node (secret already checked): {op:"start"} after
// Node's HeartbeatService started, {op:"stop"} when it stopped.
func (s *Service) ServeNode(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	v, _ := jsonx.Parse(data)
	op := ""
	if o, ok := jsonx.AsObject(v); ok {
		op, _ = o.Val("op").(string)
	}
	switch op {
	case "start":
		s.Start()
	case "stop":
		s.Stop()
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte("{}"))
}
