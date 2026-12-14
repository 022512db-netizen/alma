package turns

// A running subagent can be told something or stopped (Discord: SongRenShuo):
// `alma subagent send <id> <text>` lands in its conversation before its next
// step, without interrupting the step it is on, and `alma subagent stop <id>`
// ends it. Node holds the runs its own loop drives (subagentControl.ts);
// this holds the loops Go drives, keyed by the task id (the run id), and
// Node asks it on SubagentControlPath. The message reads as Node's
// (SUBAGENT_STEER_PREFIX).

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/ai"
)

// SubagentControlPath is Node's way into the runs Go drives.
const SubagentControlPath = "/__alma_go/subagent/control"

// subagentSteerPrefix is subagentControl.ts SUBAGENT_STEER_PREFIX.
const subagentSteerPrefix = "A new message for you, sent while you were working on this task (from the agent that started you, or the user). Take it into account from here on; it does not end the task:\n\n"

type subagentSteer struct {
	at   int // where it went in: the step's message count when it arrived
	text string
}

type subagentLive struct {
	thread         string // the conversation that started it
	cancel         context.CancelFunc
	startedAt      time.Time
	mu             sync.Mutex
	lastActivityAt time.Time
	pending        []string
	delivered      []subagentSteer
}

// SubagentLiveMeta carries the live start and last-activity timestamps of a
// running subagent (exposed by /api/subagents and `alma subagent list`).
type SubagentLiveMeta struct {
	StartedAt      string `json:"startedAt"`
	LastActivityAt string `json:"lastActivityAt"`
}

var subagentControlNow = time.Now

const subagentISOFormat = "2006-01-02T15:04:05.000Z"

var subagentLives = struct {
	sync.Mutex
	m map[string]*subagentLive
}{m: map[string]*subagentLive{}}

// beginSubagentLive registers a run; end unregisters it.
func beginSubagentLive(id, thread string, cancel context.CancelFunc) (live *subagentLive, end func()) {
	now := subagentControlNow().UTC()
	live = &subagentLive{thread: thread, cancel: cancel, startedAt: now, lastActivityAt: now}
	if id == "" {
		return live, func() {}
	}
	subagentLives.Lock()
	subagentLives.m[id] = live
	subagentLives.Unlock()
	return live, func() {
		subagentLives.Lock()
		if subagentLives.m[id] == live {
			delete(subagentLives.m, id)
		}
		subagentLives.Unlock()
	}
}

// NoteSubagentActivity records live activity (stream delta, bash output, tool
// event, SSE byte) for a running subagent so `alma subagent list` can report
// an accurate lastActivityAt without rewriting tasks.json on every chunk.
func NoteSubagentActivity(id string) {
	if id == "" {
		return
	}
	l := subagentLiveOf(id)
	if l == nil {
		return
	}
	now := subagentControlNow().UTC()
	l.mu.Lock()
	if now.After(l.lastActivityAt) {
		l.lastActivityAt = now
	}
	l.mu.Unlock()
}

func subagentLiveOf(id string) *subagentLive {
	subagentLives.Lock()
	defer subagentLives.Unlock()
	return subagentLives.m[id]
}

// apply puts the messages sent so far into a step's messages, each where it
// arrived: the step's messages are the prompt and every step's response, so
// a count taken at one step still points between the same two messages at
// the next.
func (l *subagentLive) apply(msgs []ai.ModelMessage) ([]ai.ModelMessage, bool) {
	if l == nil {
		return msgs, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, t := range l.pending {
		l.delivered = append(l.delivered, subagentSteer{at: len(msgs), text: t})
	}
	l.pending = nil
	if len(l.delivered) == 0 {
		return msgs, false
	}
	out := make([]ai.ModelMessage, 0, len(msgs)+len(l.delivered))
	j := 0
	for i := 0; i <= len(msgs); i++ {
		for j < len(l.delivered) && min(l.delivered[j].at, len(msgs)) == i {
			out = append(out, ai.UserMessage(subagentSteerPrefix+l.delivered[j].text))
			j++
		}
		if i < len(msgs) {
			out = append(out, msgs[i])
		}
	}
	return out, true
}

// ControlSubagent is one control op on a run Go drives: "send" queues text,
// "stop" cancels it. held is false when Go drives no run with that id.
func ControlSubagent(op, id, text string) (held bool) {
	l := subagentLiveOf(id)
	if l == nil {
		return false
	}
	switch op {
	case "send":
		l.mu.Lock()
		l.pending = append(l.pending, text)
		l.mu.Unlock()
	case "stop":
		if l.cancel != nil {
			l.cancel()
		}
	}
	return true
}

// StopThreadSubagents cancels every run Go drives that the thread started,
// background ones included: a user's Stop of a conversation ends them too
// (they ran on after it, Discord: 周一凡). It is the ids it stopped.
func StopThreadSubagents(threadID string) []string {
	if threadID == "" {
		return nil
	}
	var ids []string
	var cancels []context.CancelFunc
	subagentLives.Lock()
	for id, l := range subagentLives.m {
		if l.thread == threadID && l.cancel != nil {
			ids = append(ids, id)
			cancels = append(cancels, l.cancel)
		}
	}
	subagentLives.Unlock()
	for _, c := range cancels {
		c()
	}
	sort.Strings(ids)
	return ids
}

// LiveSubagents is the ids of the runs Go drives now.
func LiveSubagents() []string {
	subagentLives.Lock()
	ids := make([]string, 0, len(subagentLives.m))
	for id := range subagentLives.m {
		ids = append(ids, id)
	}
	subagentLives.Unlock()
	sort.Strings(ids)
	return ids
}

// LiveSubagentMeta returns startedAt and lastActivityAt for each live run Go
// drives now.
func LiveSubagentMeta() map[string]SubagentLiveMeta {
	subagentLives.Lock()
	out := make(map[string]SubagentLiveMeta, len(subagentLives.m))
	for id, l := range subagentLives.m {
		l.mu.Lock()
		last := l.lastActivityAt
		l.mu.Unlock()
		out[id] = SubagentLiveMeta{
			StartedAt:      l.startedAt.UTC().Format(subagentISOFormat),
			LastActivityAt: last.UTC().Format(subagentISOFormat),
		}
	}
	subagentLives.Unlock()
	return out
}

// ServeSubagentControl answers SubagentControlPath:
// {op: "send"|"stop"|"list", runId, text} → {held} or {ids, activity}.
func ServeSubagentControl(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Op    string `json:"op"`
		RunID string `json:"runId"`
		Text  string `json:"text"`
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "bad request"})
		return
	}
	if req.Op == "list" {
		_ = json.NewEncoder(w).Encode(map[string]any{"ids": LiveSubagents(), "activity": LiveSubagentMeta()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"held": ControlSubagent(req.Op, req.RunID, req.Text)})
}
