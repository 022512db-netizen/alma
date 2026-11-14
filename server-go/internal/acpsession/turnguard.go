package acpsession

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// acp-turn-guard.ts: Stop means stop. An aborted turn sends ACP
// session/cancel for its prompt in flight; an agent that has not ended the
// prompt within a grace is reported (the owner kills it); the owner learns
// when prompts start and settle (the idle reaper keys on it).

// DefaultCancelGrace is DEFAULT_CANCEL_GRACE_MS.
const DefaultCancelGrace = 10 * time.Second

// TurnHooks is AcpTurnHooks.
type TurnHooks struct {
	OnPromptStart   func()
	OnPromptSettled func()
	// OnCancel: Stop was pressed on a prompt in flight, after session/cancel
	// went out (the owner kills the running command).
	OnCancel func()
	// OnCancelIgnored: the agent kept the cancelled prompt open past the grace.
	OnCancelIgnored func()
	Log             func(string)
}

type inflightPrompt struct {
	sessionID string
	cancel    func(sessionID string)
	settled   bool
}

// TurnGuard is guardAcpModel's state for one language model.
type TurnGuard struct {
	mu       sync.Mutex
	hooks    TurnHooks
	grace    time.Duration
	inflight *inflightPrompt
}

// NewTurnGuard: grace 0 means DefaultCancelGrace, negative means none.
func NewTurnGuard(hooks TurnHooks, grace time.Duration) *TurnGuard {
	g := &TurnGuard{}
	g.SetHooks(hooks, grace)
	return g
}

// SetHooks replaces the hooks (a later guardAcpModel call on the same model).
func (g *TurnGuard) SetHooks(hooks TurnHooks, grace time.Duration) {
	if grace == 0 {
		grace = DefaultCancelGrace
	}
	g.mu.Lock()
	g.hooks, g.grace = hooks, grace
	g.mu.Unlock()
}

// HasInflight is hasInflightAcpPrompt.
func (g *TurnGuard) HasInflight() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.inflight != nil && !g.inflight.settled
}

func safe(f func()) {
	if f == nil {
		return
	}
	defer func() { _ = recover() }()
	f()
}

// Cancel is cancelAcpPrompt: session/cancel for the prompt in flight, then
// the grace timer. False when nothing was in flight.
func (g *TurnGuard) Cancel() bool {
	g.mu.Lock()
	in := g.inflight
	hooks, grace := g.hooks, g.grace
	if in == nil || in.settled {
		g.mu.Unlock()
		return false
	}
	g.mu.Unlock()
	if in.sessionID != "" && in.cancel != nil {
		if hooks.Log != nil {
			hooks.Log("[ACP] Abort → session/cancel " + in.sessionID)
		}
		safe(func() { in.cancel(in.sessionID) })
	}
	safe(hooks.OnCancel)
	if grace > 0 {
		time.AfterFunc(grace, func() {
			g.mu.Lock()
			settled := in.settled
			g.mu.Unlock()
			if !settled {
				if hooks.Log != nil {
					hooks.Log(fmt.Sprintf("[ACP] Agent did not end the cancelled prompt within %dms", grace.Milliseconds()))
				}
				safe(hooks.OnCancelIgnored)
			}
		})
	}
	return true
}

// Prompt runs one session/prompt under the guard: ctx's end (the turn's
// abort) sends cancel(sessionID) while the prompt is in flight; an abort
// after it settled cancels nothing. prompt should itself return once the
// agent ends the turn, whatever ctx does.
func (g *TurnGuard) Prompt(ctx context.Context, sessionID string, cancel func(sessionID string), prompt func() (any, error)) (any, error) {
	entry := &inflightPrompt{sessionID: sessionID, cancel: cancel}
	g.mu.Lock()
	g.inflight = entry
	hooks := g.hooks
	g.mu.Unlock()
	done := make(chan struct{})
	stopWatch := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-ctx.Done():
			g.mu.Lock()
			mine := g.inflight == entry && !entry.settled
			g.mu.Unlock()
			if mine {
				g.Cancel()
			}
		case <-stopWatch:
		}
	}()
	safe(hooks.OnPromptStart)
	res, err := prompt()
	g.mu.Lock()
	entry.settled = true
	if g.inflight == entry {
		g.inflight = nil
	}
	settledHook := g.hooks.OnPromptSettled
	g.mu.Unlock()
	close(stopWatch)
	<-done
	safe(settledHook)
	return res, err
}
