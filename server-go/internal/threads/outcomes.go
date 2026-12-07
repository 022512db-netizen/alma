package threads

// The turn outcome log of Go's hub (G7d step 3): threadFanout.ts
// TurnOutcomeLog, fed by the thread-sync broadcasts Go's hub sends while
// Node is idle, which Node's log never sees. GET .../run-status answers
// from it while Node is idle (Server.runStatusIdle).

import (
	"container/list"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/htmlmd"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// outcomeLogMax is OUTCOME_LOG_MAX.
const outcomeLogMax = 2000

// TurnOutcome is how a thread's last turn ended. Unsure: its error is a
// cut JS would leave a lone surrogate in (the reader defers to Node).
type TurnOutcome struct {
	Status             string // done | error | stopped
	At                 int64  // ms epoch
	Error              string
	AssistantMessageID string
	Unsure             bool
}

type outcomeEntry struct {
	id string
	o  TurnOutcome
}

// outcomeLog is a Map in insertion order: record moves an id to the end,
// and past outcomeLogMax the oldest goes.
type outcomeLog struct {
	mu sync.Mutex
	l  *list.List
	m  map[string]*list.Element
}

func (g *outcomeLog) onThreadEvent(typ string, d *jsonx.Object, now time.Time) {
	if d == nil {
		d = jsonx.NewObject() // data && typeof data === 'object' ? data : {}
	}
	if typ == "thread_deleted" {
		if id, ok := d.Val("id").(string); ok {
			g.forget(id)
		}
		return
	}
	threadID, _ := d.Val("threadId").(string)
	if threadID == "" {
		return
	}
	at := now.UnixMilli()
	switch typ {
	case "generation_completed":
		o := TurnOutcome{Status: "done", At: at}
		o.AssistantMessageID, _ = d.Val("assistantMessageId").(string)
		g.record(threadID, o)
	case "generation_error":
		o := TurnOutcome{Status: "error", At: at}
		e, ok := d.Val("error").(string)
		if !ok {
			e, _ = d.Val("message").(string)
		}
		if e != "" {
			cut, sure := htmlmd.UTF16Prefix(e, 2000)
			o.Error, o.Unsure = cut, !sure
		}
		g.record(threadID, o)
	case "generation_stopped":
		g.record(threadID, TurnOutcome{Status: "stopped", At: at})
	}
}

func (g *outcomeLog) record(threadID string, o TurnOutcome) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.l == nil {
		g.l, g.m = list.New(), map[string]*list.Element{}
	}
	if e, ok := g.m[threadID]; ok {
		g.l.Remove(e)
	}
	g.m[threadID] = g.l.PushBack(outcomeEntry{threadID, o})
	if g.l.Len() > outcomeLogMax {
		old := g.l.Front()
		g.l.Remove(old)
		delete(g.m, old.Value.(outcomeEntry).id)
	}
}

func (g *outcomeLog) get(threadID string) (TurnOutcome, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if e, ok := g.m[threadID]; ok {
		return e.Value.(outcomeEntry).o, true
	}
	return TurnOutcome{}, false
}

func (g *outcomeLog) forget(threadID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if e, ok := g.m[threadID]; ok {
		g.l.Remove(e)
		delete(g.m, threadID)
	}
}

// TurnOutcome is how threadID's last turn Go's hub announced ended.
func (s *Service) TurnOutcome(threadID string) (TurnOutcome, bool) {
	return s.outcomes.get(threadID)
}

// ForgetOutcome is turnOutcomes.forget(threadId): a turn the server starts
// (G27 slice 5, `alma thread send`) clears the last one's outcome.
func (s *Service) ForgetOutcome(threadID string) { s.outcomes.forget(threadID) }
