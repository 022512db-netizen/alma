package server

// G50: thread loops run in Go while Node is idle, so a launch with an
// active loop no longer starts Node (G22's "thread loops" boot need).
// Ported from electron/server.ts restoreLoops / ensureLoopTimer /
// stopLoopTimerIfIdle / tickLoops / setLoop / listLoopsApi and
// electron/loop.ts decideLoopTick / markFired / stopLoop:
//
//   - at an idle launch, restoreLoops' scan (getThreadListItems' threads
//     and order) fills the looping set; the 20 s timer runs while the set
//     has a thread;
//   - a tick walks the set: a thread gone, or its loop stopped or without
//     a text prompt, leaves the set; decideLoopTick's stop (7 days, 200
//     iterations) and a thread without a model stop the loop; a fire marks
//     it (markFired) and starts a `loop` turn ({almaLoopTurn: true}) through
//     the idle driver. Each write is setLoop's: metadata.loop, updatedAt
//     bumped, loop_updated {threadId, loop};
//   - threads-rt loop-written (PUT/DELETE /api/threads/:id/loop) keeps the
//     set and starts the timer here (threadshttp g23rt.go IdleLoopWritten);
//   - GET /api/loops lists the set as listLoopsApi does.
//
// When Node is asked for, Go's timer ends and Node's restoreLoops reads the
// loops back (G208: not when Go took them, g208_loopsown.go). A fire the idle driver cannot start puts the loop back as it
// was and asks for Node, which fires it on its own timer. Kill switch
// ALMA_NODE_LOOPS=1: Node's timer, started at launch for an active loop.

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"math"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

// electron/loop.ts.
const (
	loopTickEvery     = 20 * time.Second
	loopExpiryMs      = 7 * 24 * 60 * 60_000
	loopMaxIterations = 200
)

// loopsInGo: Go holds the loops of a launch that leaves Node idle.
func (s *Server) loopsInGo() bool {
	return os.Getenv("ALMA_NODE_LOOPS") != "1" && lazyIdleOn("LOOPS") && s.Child != nil && s.Threads != nil && s.Threads.Controls()
}

// loopTimer is Go's loopingThreadIds and loopTimer while Node is idle.
type loopTimer struct {
	kick  chan struct{}
	mu    sync.Mutex
	dead  bool
	ids   []string           // the Set, in insertion order
	grace map[string]float64 // G208: a loop write Node answered, kept until (ms)
}

func newLoopTimer(ids []string) *loopTimer {
	return &loopTimer{kick: make(chan struct{}, 1), ids: ids}
}

func (t *loopTimer) list() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.ids...)
}

func (t *loopTimer) size() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.ids)
}

func (t *loopTimer) setLocked(id string, in bool) {
	for i, x := range t.ids {
		if x == id {
			if !in {
				t.ids = append(t.ids[:i:i], t.ids[i+1:]...)
			}
			return
		}
	}
	if in {
		t.ids = append(t.ids, id)
	}
}

func (t *loopTimer) set(id string, in bool) {
	t.mu.Lock()
	t.setLocked(id, in)
	t.mu.Unlock()
}

// written is threads-rt loop-written's half: the set (written), then
// ensureLoopTimer (start) or stopLoopTimerIfIdle. False when the timer has
// ended (Node's has the loops).
func (t *loopTimer) written(id string, active, written bool) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.dead {
		return false
	}
	if written {
		t.setLocked(id, active)
	}
	select {
	case t.kick <- struct{}{}:
	default:
	}
	return true
}

// watch (G208) keeps a thread whose loop write Node answered in the set
// until the deadline (ms): a tick before Node's write lands finds no
// active loop yet and must not drop it.
func (t *loopTimer) watch(id string, until float64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.dead {
		return false
	}
	t.setLocked(id, true)
	if t.grace == nil {
		t.grace = map[string]float64{}
	}
	t.grace[id] = until
	select {
	case t.kick <- struct{}{}:
	default:
	}
	return true
}

// settle is the tick's verdict on a thread: active ends its watch; an
// inactive one leaves the set unless watched until after now.
func (t *loopTimer) settle(id string, active bool, now float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	until, watched := t.grace[id]
	if active || !watched || now >= until {
		delete(t.grace, id)
	}
	if !active && (!watched || now >= until) {
		t.setLocked(id, false)
	}
}

func (t *loopTimer) alive() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return !t.dead
}

func (t *loopTimer) stop() {
	t.mu.Lock()
	t.dead = true
	t.mu.Unlock()
}

// loopState is a loop decideLoopTick can read: its numbers are numbers.
type loopState struct {
	obj                               *jsonx.Object
	prompt                            string
	intervalMs, startedAt, iterations float64
	lastFiredAt                       float64
	fired                             bool // lastFiredAt set (not undefined or null)
}

// loopActiveIn is restoreLoops' test: metadata.loop truthy and not stopped.
func loopActiveIn(metadata any) bool {
	meta, ok := jsonx.AsObject(metadata)
	if !ok {
		return false
	}
	l := meta.Val("loop")
	if !jsonx.Truthy(l) {
		return false
	}
	o, ok := jsonx.AsObject(l)
	return !ok || !jsonx.Truthy(o.Val("stoppedAt"))
}

// readLoop is getLoop (a loop with a text prompt) and isLoopActive. sure =
// false: an active loop whose numbers Go would not read as JS does.
func readLoop(metadata any) (l loopState, active, sure bool) {
	meta, ok := jsonx.AsObject(metadata)
	if !ok {
		return l, false, true
	}
	o, ok := jsonx.AsObject(meta.Val("loop"))
	if !ok {
		return l, false, true
	}
	p, ok := o.Val("prompt").(string)
	if !ok || jsonx.Truthy(o.Val("stoppedAt")) {
		return l, false, true
	}
	num := func(k string) (float64, bool) {
		f, ok := o.Val(k).(float64)
		return f, ok && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	l = loopState{obj: o, prompt: p}
	var ok1, ok2, ok3 bool
	l.intervalMs, ok1 = num("intervalMs")
	l.startedAt, ok2 = num("startedAt")
	l.iterations, ok3 = num("iterations")
	if !ok1 || !ok2 || !ok3 {
		return l, true, false
	}
	if v := o.Val("lastFiredAt"); v != nil {
		if l.lastFiredAt, ok = num("lastFiredAt"); !ok {
			return l, true, false
		}
		l.fired = true
	}
	return l, true, true
}

// nextAt is (lastFiredAt ?? startedAt) + intervalMs.
func (l loopState) nextAt() float64 {
	if l.fired {
		return l.lastFiredAt + l.intervalMs
	}
	return l.startedAt + l.intervalMs
}

// decide is decideLoopTick for an active loop: "fire", "wait", or "stop"
// with its reason.
func (l loopState) decide(now float64, busy bool) (action, reason string) {
	if now-l.startedAt >= loopExpiryMs {
		return "stop", "Loop expired after 7 days (" + jsonx.FormatNumber(l.iterations) + " iterations)."
	}
	if l.iterations >= loopMaxIterations {
		return "stop", "Loop stopped after 200 iterations."
	}
	if now < l.nextAt() || busy {
		return "wait", ""
	}
	return "fire", ""
}

// describeLoopInterval is electron/loop.ts describeInterval.
func describeLoopInterval(ms float64) string {
	switch {
	case math.Mod(ms, 86_400_000) == 0:
		return jsonx.FormatNumber(ms/86_400_000) + "d"
	case math.Mod(ms, 3_600_000) == 0:
		return jsonx.FormatNumber(ms/3_600_000) + "h"
	}
	return jsonx.FormatNumber(jsRoundF(ms/60_000)) + "m"
}

// loopDeps is what a tick reaches outside the database (tests fake it).
type loopDeps struct {
	db        func() *sql.DB
	busy      func(threadID string) bool
	startTurn func(threadID string, frame []byte) (claim string, sent, busy bool)
	broadcast func(ctx context.Context, threadID string, loop *jsonx.Object)
	need      func(reason string)
	now       func() float64
	owned     bool // G208: Go holds the loops whether Node runs or not
}

func (s *Server) loopDeps() loopDeps {
	d := s.schedDeps()
	return loopDeps{
		db: d.db, busy: d.busy, startTurn: d.startTurn, need: d.need, now: d.now,
		broadcast: func(ctx context.Context, threadID string, loop *jsonx.Object) {
			ev := jsonx.NewRecord(2)
			ev.Set("threadId", threadID)
			ev.Set("loop", loop)
			if err := s.Bridge.ThreadSync(ctx, "loop_updated", ev); err != nil {
				log.Printf("[Loop] loop_updated: %v", err)
			}
		},
	}
}

// restoreLoopIDs is restoreLoops' scan: getThreadListItems' threads (no
// prompt app) in its order, those with an active loop.
func restoreLoopIDs(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, metadata FROM chat_threads WHERE prompt_app_id IS NULL AND metadata IS NOT NULL AND instr(metadata, 'loop') > 0
		ORDER BY is_favorited DESC, is_favorite_pinned DESC, favorite_pinned_order DESC, updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		var raw sql.NullString
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		v, err := jsonx.Parse([]byte(raw.String))
		if err != nil {
			return nil, err
		}
		if loopActiveIn(v) {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

// loopTimerIdle starts Go's loops on an idle launch; they end when Node is
// asked for (Node's restoreLoops then has them).
func (s *Server) loopTimerIdle(ctx context.Context) {
	if !s.loopsInGo() || s.Bridge == nil {
		return
	}
	db := s.DB()
	if db == nil {
		return
	}
	owned := s.loopsTake() // G208: g208_loopsown.go
	ids, err := restoreLoopIDs(ctx, db)
	switch {
	case err != nil && owned:
		// restoreLoops' catch: warned, no loops.
		log.Printf("[Loop] could not restore loops in Go: %v", err)
	case err != nil:
		log.Printf("[Loop] could not restore loops in Go: %v", err)
		s.need("thread loops unreadable")
		return
	case len(ids) > 0 && owned:
		log.Printf("[Loop] restored %d loop(s) from disk (Go holds the loops)", len(ids))
	case len(ids) > 0:
		log.Printf("[Loop] restored %d loop(s) from disk (Go, Node idle)", len(ids))
	}
	t := newLoopTimer(ids)
	s.loopMu.Lock()
	s.loops = t
	s.loopMu.Unlock()
	d := s.loopDeps()
	d.owned = owned
	if owned {
		go loopRun(ctx, t, d, loopTickEvery)
		return
	}
	wctx, cancel := context.WithCancel(ctx)
	go func() {
		_ = s.Child.WaitDemanded(wctx)
		t.stop()
		cancel()
	}()
	go loopRun(wctx, t, d, loopTickEvery)
}

// liveLoops is Go's loop timer while it runs; nil = Node's.
func (s *Server) liveLoops() *loopTimer {
	s.loopMu.Lock()
	t := s.loops
	s.loopMu.Unlock()
	if t == nil || !t.alive() {
		return nil
	}
	return t
}

// loopWrittenGo is threadshttp's IdleLoopWritten: false when Go's timer is
// not running.
func (s *Server) loopWrittenGo(threadID string, active, written bool) bool {
	s.loopMu.Lock()
	t := s.loops
	s.loopMu.Unlock()
	return t != nil && t.written(threadID, active, written)
}

// loopRun is the timer: setInterval(tickLoops, 20 s) while the set has a
// thread, none while it is empty.
func loopRun(ctx context.Context, t *loopTimer, d loopDeps, every time.Duration) {
	var tk *time.Ticker
	defer func() {
		if tk != nil {
			tk.Stop()
		}
	}()
	for {
		n := t.size()
		switch {
		case n > 0 && tk == nil:
			tk = time.NewTicker(every)
		case n == 0 && tk != nil:
			tk.Stop()
			tk = nil
		}
		var fire <-chan time.Time
		if tk != nil {
			fire = tk.C
		}
		select {
		case <-ctx.Done():
			return
		case <-t.kick:
			continue
		case <-fire:
		}
		if loopTick(ctx, t, d) {
			t.stop()
			return
		}
	}
}

var errLoopUnreadable = errors.New("loop unreadable")

// loopStep is what one thread's tick wrote and does next.
type loopStep struct {
	write *jsonx.Object // setLoop's loop, broadcast
	drop  bool          // leaves the set
	fire  bool
	live  bool          // an active loop was read
	prev  *jsonx.Object // the loop before markFired
	model string
	l     loopState
	// unreadable: an active loop Go would not read as JS does (writeTx
	// gives every error back as its own).
	unreadable bool
}

// loopTick is tickLoops over Go's set. stop: Node was asked for and has
// the loops now (never while Go holds them: G208).
func loopTick(ctx context.Context, t *loopTimer, d loopDeps) (stop bool) {
	db := d.db()
	if db == nil {
		return !d.owned
	}
	for _, id := range t.list() {
		var st loopStep
		err := threadshttp.WriteTx(ctx, db, func(tx *sql.Tx) error {
			st = loopStep{}
			row, err := threadshttp.ThreadRow(tx, id)
			if err != nil {
				return err
			}
			if row == nil {
				st.drop = true
				return nil
			}
			l, active, sure := readLoop(row.Val("metadata"))
			if !active {
				st.drop = true
				return nil
			}
			st.live = true
			if !sure {
				st.unreadable = true
				return errLoopUnreadable
			}
			now := d.now()
			action, reason := l.decide(now, d.busy(id))
			var next *jsonx.Object
			switch action {
			case "wait":
				return nil
			case "stop":
				log.Printf("[Loop] thread %s: %s", id, reason)
			case "fire":
				if m, _ := row.Val("model").(string); m != "" {
					st.fire, st.prev, st.model, st.l = true, l.obj, m, l
					next = l.obj.Clone()
					next.Set("lastFiredAt", now)
					next.Set("iterations", l.iterations+1)
					break
				}
				log.Printf("[Loop] thread %s has no model — stopping the loop", id)
				reason = "thread has no model"
			}
			if next == nil {
				next = l.obj.Clone()
				next.Set("stoppedAt", now)
				next.Set("stoppedReason", reason)
				st.drop = true
			}
			if _, err := loopWrite(tx, id, next); err != nil {
				return err
			}
			st.write = next
			return nil
		})
		if err != nil && d.owned {
			if st.unreadable {
				// Node's timer is off: tickLoops would not fire it either
				// (decideLoopTick over numbers that are not numbers).
				log.Printf("[Loop] thread %s: a loop Go cannot read is left alone: %v", id, err)
				t.set(id, false)
			} else {
				log.Printf("[Loop] thread %s: tick in Go: %v (next tick tries again)", id, err)
			}
			continue
		}
		if err != nil {
			log.Printf("[Loop] thread %s: tick in Go: %v", id, err)
			d.need("thread loops unreadable")
			return true
		}
		if st.drop && st.write == nil {
			t.settle(id, false, d.now())
		} else if st.drop {
			t.set(id, false)
		} else if st.live {
			t.settle(id, true, d.now())
		}
		if st.write != nil {
			d.broadcast(ctx, id, st.write)
		}
		if !st.fire {
			continue
		}
		log.Printf("[Loop] thread %s: firing iteration %s every %s", id, jsonx.FormatNumber(st.l.iterations+1), describeLoopInterval(st.l.intervalMs))
		claim, sent, busy := d.startTurn(id, automatedFrame(id, st.model, st.l.prompt, "loop", "almaLoopTurn"))
		if sent {
			log.Printf("[Loop] thread %s: turn started from Go (claim %s)", id, claim)
			continue
		}
		// Not started: the loop goes back as it was, to fire on a later tick
		// (busy) or on Node's timer.
		if err := threadshttp.WriteTx(ctx, db, func(tx *sql.Tx) error {
			_, err := loopWrite(tx, id, st.prev)
			return err
		}); err != nil {
			log.Printf("[Loop] thread %s: restore in Go: %v", id, err)
		} else {
			d.broadcast(ctx, id, st.prev)
		}
		if !busy && d.owned {
			// G208: Node, asked for, takes the turn on a later tick.
			d.need("thread loop")
			continue
		}
		if !busy {
			d.need("thread loop")
			return true
		}
	}
	return false
}

// loopWrite is setLoop's write: metadata.loop, updatedAt bumped.
func loopWrite(tx *sql.Tx, threadID string, loop *jsonx.Object) (*jsonx.Object, error) {
	meta := jsonx.NewObject()
	meta.Set("loop", loop)
	up := jsonx.NewObject()
	up.Set("metadata", meta)
	return threadshttp.UpdateThread(tx, threadID, up, false)
}

// automatedFrame is the generate_response of generateChatResponse(threadId,
// model, {role:'user', parts:[text]}, {source, userMessageMetadata:{[mark]:
// true}}).
func automatedFrame(threadID, model, text, source, mark string) []byte {
	part := jsonx.NewObject()
	part.Set("type", "text")
	part.Set("text", text)
	um := jsonx.NewObject()
	um.Set("role", "user")
	um.Set("parts", []any{part})
	meta := jsonx.NewObject()
	meta.Set(mark, true)
	data := jsonx.NewObject()
	data.Set("threadId", threadID)
	data.Set("model", model)
	data.Set("userMessage", um)
	data.Set("source", source)
	data.Set("userMessageMetadata", meta)
	frame := jsonx.NewObject()
	frame.Set("type", "generate_response")
	frame.Set("data", data)
	return jsonx.Marshal(frame)
}

// loopsList is listLoopsApi over Go's set; ok=false: a loop Go would not
// list as Node does.
func loopsList(ctx context.Context, db *sql.DB, ids []string) (out []any, ok bool) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, false
	}
	defer tx.Rollback()
	out = []any{}
	for _, id := range ids {
		row, err := threadshttp.ThreadRow(tx, id)
		if err != nil {
			return nil, false
		}
		if row == nil {
			continue
		}
		l, active, sure := readLoop(row.Val("metadata"))
		if !active {
			continue
		}
		if !sure {
			return nil, false
		}
		e := jsonx.NewRecord(l.obj.Len() + 3)
		e.Set("threadId", id)
		title, _ := row.Val("title").(string)
		e.Set("title", title)
		for _, k := range l.obj.Keys() {
			e.Set(k, l.obj.Val(k))
		}
		e.Set("nextAt", l.nextAt())
		out = append(out, e)
	}
	return out, true
}

// loopsListIdle answers GET /api/loops from Go's timer; false: not running.
func (s *Server) loopsListIdle(w http.ResponseWriter, r *http.Request, db *sql.DB) (bool, error) {
	t := s.liveLoops()
	if t == nil {
		return false, nil
	}
	list, ok := loopsList(r.Context(), db, t.list())
	if !ok {
		return true, httpx.ErrDefer
	}
	o := jsonx.NewRecord(1)
	o.Set("loops", list)
	httpx.JSON(w, r, http.StatusOK, o)
	return true, nil
}
