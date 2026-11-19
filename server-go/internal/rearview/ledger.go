package rearview

// go-bridge(rearview ledger): the Go server owns the ledger — the open
// chains, the queued lines, the count and the milestone, and the only
// writer of ledger.jsonl and meta.json (RearviewLedger in
// electron/rearview.ts). Node's turns, subagents and support sessions still
// mark their chains: electron/rearview.ts forwards begin, visit and end over
// NodeBridgePath in call order, and its readers ask op sync first (Go writes
// the queue out and answers the count). Go's support sessions mark theirs
// here directly. ALMA_NODE_REARVIEW_LEDGER=1 keeps the ledger in Node, read
// through POST /__alma_go/rearview as before.

import (
	"crypto/rand"
	"encoding/json"
	"log"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// NodeBridgePath is where electron/rearview.ts sends its chain marks.
const NodeBridgePath = "/__alma_go/rearview-node"

// LedgerKillEnv keeps the ledger in Node.
const LedgerKillEnv = "ALMA_NODE_REARVIEW_LEDGER"

// LedgerEnabled says whether Go owns the ledger (the rearview group being
// Go's is checked by the caller).
func LedgerEnabled() bool { return os.Getenv(LedgerKillEnv) != "1" }

// waypoints is WAYPOINT_SET.
var waypoints = map[string]bool{
	"turn": true, "agent": true, "support": true, "provider": true, "reference": true,
	"bash": true, "read": true, "edit": true, "write": true, "glob": true, "grep": true,
	"task": true, "skill": true, "websearch": true, "webfetch": true, "run_script": true,
	"browser": true, "computer_use": true, "send_file": true, "image": true, "todo": true,
	"mail": true, "mcp": true, "plugin_tool": true, "tool": true,
}

var markRank = map[string]int{"✓": 0, "?": 1, "!": 2}

const staleChain = time.Hour

type station struct{ w, mark string }

type chain struct {
	root     string
	stations []station
	threadID string
	started  time.Time
}

// Ledger is RearviewLedger.
type Ledger struct {
	// UserData is app.getPath('userData').
	UserData string
	// Milestone shows Node's milestone notification (best effort).
	Milestone func(hit float64)

	// io serialises the files: a flush, an ack, and the Go routes' reads.
	io sync.RWMutex

	mu            sync.Mutex
	loaded        bool
	dir           string // "" while disabled
	chains        map[string]*chain
	queue         []string
	count         float64
	lastMilestone float64
	flushTimer    *time.Timer
}

func (l *Ledger) ensureLoaded() {
	if l.loaded {
		return
	}
	l.loaded = true
	l.chains = map[string]*chain{}
	dir := filepath.Join(l.UserData, "rearview")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Printf("[Rearview] init failed (ledger disabled): %v", err)
		return
	}
	meta := filepath.Join(dir, "meta.json")
	if b, err := os.ReadFile(meta); err == nil {
		v, err := jsonx.Parse([]byte(jsonx.DecodeUTF8(b)))
		if err != nil || v == nil {
			// JSON.parse throws, or null.count does: the ledger is disabled.
			log.Printf("[Rearview] init failed (ledger disabled): bad meta.json")
			return
		}
		if o, ok := jsonx.AsObject(v); ok {
			l.count = orZero(jsonx.ToNumber(o.Val("count")))
			l.lastMilestone = orZero(jsonx.ToNumber(o.Val("lastMilestone")))
		}
	} else if !os.IsNotExist(err) {
		log.Printf("[Rearview] init failed (ledger disabled): %v", err)
		return
	} else if b, err := os.ReadFile(filepath.Join(dir, "ledger.jsonl")); err == nil {
		n := 0
		for _, line := range strings.Split(jsonx.DecodeUTF8(b), "\n") {
			if jsonx.TrimJS(line) != "" {
				n++
			}
		}
		l.count = float64(n)
	}
	l.dir = dir
	go func() {
		for range time.Tick(10 * time.Minute) {
			l.sweepStale()
		}
	}()
}

// orZero is `Number(x) || 0`.
func orZero(f float64) float64 {
	if f != f {
		return 0
	}
	return f
}

// Begin opens a chain for an execution context; a previous one under the
// key closes as '?'.
func (l *Ledger) Begin(key, root, threadID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLoaded()
	if l.dir == "" {
		return
	}
	if prev := l.chains[key]; prev != nil {
		l.close(prev, "?")
	}
	l.chains[key] = &chain{root: root, threadID: threadID, started: time.Now()}
}

// Visit records a waypoint; a later visit only downgrades its mark.
func (l *Ledger) Visit(key, waypoint, mark string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLoaded()
	if l.dir == "" || !waypoints[waypoint] {
		return
	}
	c := l.chains[key]
	if c == nil {
		return
	}
	for i := range c.stations {
		if c.stations[i].w == waypoint {
			if markRank[mark] > markRank[c.stations[i].mark] {
				c.stations[i].mark = mark
			}
			return
		}
	}
	c.stations = append(c.stations, station{waypoint, mark})
}

// End closes a chain with the run's final receipt.
func (l *Ledger) End(key, mark string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLoaded()
	if l.dir == "" {
		return
	}
	c := l.chains[key]
	if c == nil {
		return
	}
	delete(l.chains, key)
	l.close(c, mark)
}

// Chain is go-bridge(rearview-chain)'s op on the ledger Go owns.
func (l *Ledger) Chain(op, key, root, waypoint, mark string) {
	switch op {
	case "begin":
		l.Begin(key, root, "")
	case "visit":
		l.Visit(key, waypoint, mark)
	case "end":
		l.End(key, mark)
	}
}

var base36 = big.NewInt(36)

// lineID is `rv_${Math.random().toString(36).slice(2, 10)}`.
func lineID() string {
	const digits = "0123456789abcdefghijklmnopqrstuvwxyz"
	b := make([]byte, 8)
	for i := range b {
		n, _ := rand.Int(rand.Reader, base36)
		b[i] = digits[n.Int64()]
	}
	return "rv_" + string(b)
}

func (l *Ledger) close(c *chain, mark string) {
	parts := []string{c.root}
	for _, s := range c.stations {
		if s.mark == "✓" {
			parts = append(parts, s.w)
		} else {
			parts = append(parts, s.w+s.mark)
		}
	}
	e := jsonx.NewObject()
	e.Set("i", lineID())
	e.Set("t", time.Now().UTC().Format("2006-01-02T15:04")+"Z")
	e.Set("c", strings.Join(parts, ">"))
	e.Set("m", mark)
	if c.threadID != "" {
		x := jsonx.NewObject()
		x.Set("threadId", c.threadID)
		e.Set("x", x)
	}
	l.queue = append(l.queue, jsonx.MarshalString(e))
	l.count++
	if l.flushTimer == nil {
		l.flushTimer = time.AfterFunc(500*time.Millisecond, func() {
			l.mu.Lock()
			l.flushTimer = nil
			l.mu.Unlock()
			l.Flush()
		})
	}
	l.maybeMilestone()
}

func (l *Ledger) maybeMilestone() {
	hit := 0.0
	for _, m := range milestones {
		if m <= l.count && m > l.lastMilestone {
			hit = m
		}
	}
	if hit == 0 {
		return
	}
	l.lastMilestone = hit
	if l.Milestone != nil {
		go l.Milestone(hit)
	}
}

// Flush writes the queued lines out, then meta.json (keeping the user's
// ackedMilestone).
func (l *Ledger) Flush() {
	l.io.Lock()
	defer l.io.Unlock()
	l.mu.Lock()
	l.ensureLoaded()
	dir, lines := l.dir, l.queue
	l.queue = nil
	count, last := l.count, l.lastMilestone
	l.mu.Unlock()
	if dir == "" || len(lines) == 0 {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, "ledger.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		_, err = f.WriteString(strings.Join(lines, "\n") + "\n")
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		log.Printf("[Rearview] append failed: %v", err)
		return
	}
	meta := jsonx.NewObject()
	meta.Set("count", count)
	meta.Set("lastMilestone", last)
	if b, err := os.ReadFile(filepath.Join(dir, "meta.json")); err == nil {
		if v, err := jsonx.Parse([]byte(jsonx.DecodeUTF8(b))); err == nil {
			if o, ok := jsonx.AsObject(v); ok {
				if acked, ok := o.Get("ackedMilestone"); ok {
					meta.Set("ackedMilestone", acked)
				}
			}
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), jsonx.Marshal(meta), 0o644); err != nil {
		log.Printf("[Rearview] append failed: %v", err)
	}
}

func (l *Ledger) sweepStale() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for key, c := range l.chains {
		if time.Since(c.started) > staleChain {
			delete(l.chains, key)
			l.close(c, "?")
		}
	}
}

// State is the ledger's directory, count and milestone, as the bridge
// answered them; the queue is not written out (Flush does that).
func (l *Ledger) State() State {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLoaded()
	return State{Enabled: l.dir != "", Dir: l.dir, Count: l.count, LastMilestone: l.lastMilestone}
}

// ServeNode answers electron/rearview.ts: { op: 'begin', key, root,
// threadId } | { op: 'visit', key, waypoint, mark } | { op: 'end', key,
// mark } | { op: 'sync' } (the queue written out; { enabled, dir, count,
// lastMilestone }) | { op: 'ack' } (ackMilestone).
func (l *Ledger) ServeNode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Op       string  `json:"op"`
		Key      string  `json:"key"`
		Root     string  `json:"root"`
		ThreadID *string `json:"threadId"`
		Waypoint string  `json:"waypoint"`
		Mark     string  `json:"mark"`
	}
	out := jsonx.NewObject()
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		out.Set("error", err.Error())
		httpx.JSON(w, r, http.StatusBadRequest, out)
		return
	}
	_, markOK := markRank[in.Mark]
	switch {
	case in.Op == "sync":
		l.Flush()
		st := l.State()
		out.Set("enabled", st.Enabled)
		if st.Enabled {
			out.Set("dir", st.Dir)
		} else {
			out.Set("dir", nil)
		}
		out.Set("count", st.Count)
		out.Set("lastMilestone", st.LastMilestone)
		httpx.JSON(w, r, http.StatusOK, out)
		return
	case in.Op == "ack":
		l.Flush()
		l.io.Lock()
		if st := l.State(); st.Enabled {
			_ = ackMeta(st)
		}
		l.io.Unlock()
	case in.Key == "":
		out.Set("error", "key is required")
		httpx.JSON(w, r, http.StatusBadRequest, out)
		return
	case in.Op == "begin" && (in.Root == "turn" || in.Root == "agent" || in.Root == "support"):
		tid := ""
		if in.ThreadID != nil {
			tid = *in.ThreadID
		}
		l.Begin(in.Key, in.Root, tid)
	case in.Op == "visit" && in.Waypoint != "" && markOK:
		l.Visit(in.Key, in.Waypoint, in.Mark)
	case in.Op == "end" && markOK:
		l.End(in.Key, in.Mark)
	default:
		out.Set("error", "bad chain op")
		httpx.JSON(w, r, http.StatusBadRequest, out)
		return
	}
	out.Set("ok", true)
	httpx.JSON(w, r, http.StatusOK, out)
}
