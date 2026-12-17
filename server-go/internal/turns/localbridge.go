// G7 (d) step 2, part 3 (PLAN.md "(d) handoff", "Step 2, a local Bridge"):
// the turns.Bridge answers a turn Node holds no side of (an idle-Node turn,
// TurnPrepareResponse.NodeLess) gets in Go.
//
// Parts 1 and 2 moved the row ops' work into Go; what each Bridge call left
// in Node was then an answer about Node's memory of the turn (its abort
// flag, its insert options, its steering queue) or a write into Node's
// in-memory services (the thinking-binding ledger, the context-limit
// ledger, the tracing service's op state). For a Node-less turn Go holds all
// of that, so the calls are answered here:
//
//   - TurnRow: the touch (Go's abort flag; with Insert, the insert options
//     Go tracks). Every other op Go runs itself (rowlocal.go, streamrow.go);
//     one that falls through is ErrNodeLess.
//   - TurnSteering: the peek (the registry's queue); a take Go's fold
//     refused leaves the steers queued (Node's take would have folded them;
//     the turn's end hands a queue to the next turn, step 4).
//   - TurnTrace: the step (Go's op), the signatures (Go's ledger), the
//     stream error (recordError, and the rejection: recordRejection on
//     <DataDir>/context-limits.json, turnprep.RecordRejection).
//   - TurnAbort: the watchdog's — the reason checked as Node's handler
//     checks it, the [Watchdog] line, and releaseStoppedTurn's trace
//     finalize (aborted, fallback source abort); the runner aborts the turn.
//
// TurnTool, TurnToolResult and TurnValidate past nativeValidate (step 5,
// slice 1) wake Node (Runner.NeedNode) and run on its tool shell
// (go-turn-bridge.ts shellOf: the turn's keys, TurnPrepareResponse.ToolShell,
// ride each call; Node builds the tool set and the turn context once); the
// turn's end closes the shell. With no ToolShell they are ErrNodeLess.
// TurnFinish and the end state are localfinish.go's (step 4).
//
// Kill switch: ALMA_NODE_GEN_LOCAL_BRIDGE=1 (also ALMA_NODE_GEN_LOCAL_ROW,
// ALMA_NODE_GEN_OWNER, ALMA_NODE_GEN_REGISTRY): the runner's Bridge.
package turns

import (
	"context"
	"errors"
	"log"
	"os"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

// localBridgeInGo: G7 (d) step 2 part 3 is on.
func localBridgeInGo() bool {
	return os.Getenv("ALMA_NODE_GEN_LOCAL_BRIDGE") != "1" && localRowInGo()
}

// LocalBridgeEnabled reports whether a Node-less turn's Bridge calls are
// answered in Go (the idle entry composes one only then).
func LocalBridgeEnabled() bool { return localBridgeInGo() }

// ErrNodeLess: a Bridge call only Node answers, on a turn Node does not hold.
var ErrNodeLess = errors.New("turns: Node holds no side of this turn")

// abortReasons is go-turn-bridge.ts's ABORT_REASONS.
var abortReasons = map[string]bool{"inactivity_timeout": true, "tool_execution_timeout": true, "max_generation_time": true}

// nodeLess: Node holds no side of this turn and Go answers its Bridge.
func (t *turn) nodeLess() bool { return t.p != nil && t.p.NodeLess && localBridgeInGo() }

// bridge is the turn's Bridge: Go's for a Node-less turn, else the runner's.
func (t *turn) bridge() Bridge {
	if t.nodeLess() {
		return localBridge{t}
	}
	return t.r.Bridge
}

// localBridge answers a Node-less turn's Bridge calls.
type localBridge struct{ t *turn }

var _ Bridge = localBridge{}

func (b localBridge) dropPresend(raw []byte) {
	if len(raw) > 0 {
		// Node's tables are not there to take it; the idle entry composed it.
		log.Printf("[local-bridge] turn %s: pre-send state not handed to Node (Node-less turn)", b.t.p.TurnID)
	}
}

// TurnRow is GoTurnBridge.row's touch.
func (b localBridge) TurnRow(_ context.Context, req nodebridge.TurnRowRequest) (*nodebridge.TurnRowResponse, error) {
	t := b.t
	b.dropPresend(req.Presend)
	if req.Op != RowTouch {
		return nil, ErrNodeLess
	}
	if t.isAborted() {
		return &nodebridge.TurnRowResponse{Aborted: true}, nil
	}
	resp := &nodebridge.TurnRowResponse{}
	if req.Insert {
		t.mu.Lock()
		opts := t.insertOpts
		t.mu.Unlock()
		if opts == nil {
			return nil, ErrNodeLess // only Node's recompute knew them
		}
		resp.InsertOptions = opts
	}
	return resp, nil
}

// TurnSteering is GoTurnBridge.steering: aborted, the peek, the take.
func (b localBridge) TurnSteering(_ context.Context, req nodebridge.TurnSteeringRequest) (*nodebridge.TurnSteeringResponse, error) {
	t := b.t
	if t.isAborted() {
		return &nodebridge.TurnSteeringResponse{Aborted: true}, nil
	}
	n := 0
	if q := t.r.SteerQueue; q != nil {
		n = len(q(t.p.ThreadID))
	} else {
		n = len(req.Queue)
	}
	if req.Take && n > 0 {
		log.Printf("[local-bridge] turn %s: %d steering message(s) left queued (Node-less turn)", t.p.TurnID, n)
	}
	return &nodebridge.TurnSteeringResponse{Pending: n}, nil
}

// TurnTrace is GoTurnBridge.trace: recordTraceSteps, recordStepSignatures,
// recordStreamError.
func (b localBridge) TurnTrace(ctx context.Context, req nodebridge.TurnTraceRequest) error {
	t := b.t
	b.dropPresend(req.Presend)
	if len(req.Step) > 0 {
		if t.trace != nil && t.trace.messageID == req.MessageStorageID {
			t.trace.recordStep(ctx, req.Step)
		} else {
			// Node's recordStep for an id with no op state records nothing.
			log.Printf("[local-bridge] turn %s: trace step for %s has no op", t.p.TurnID, req.MessageStorageID)
		}
	}
	if len(req.Signatures) > 0 {
		hash := req.SystemHash
		if hash == "" {
			hash = t.systemHash()
		}
		for _, sig := range req.Signatures {
			goThinkingLedger.record(sig, hash)
		}
	}
	if te := req.Error; te != nil {
		var raw any
		if len(req.RawError) > 0 {
			if v, err := jsjson.Decode(req.RawError); err == nil {
				raw = v
			}
		}
		if raw == nil {
			// Node read String(error) of the rebuilt Error.
			t.noteContextRejection(streamRejection(te.Message))
			raw = errors.New(te.Message)
		}
		if !req.ErrorTraced && t.r.DB != nil {
			if db := t.r.DB(); db != nil {
				op := t.trace
				if op == nil || op.id != traceOpID(req.MessageStorageID) {
					op = &opTrace{db: db, id: traceOpID(req.MessageStorageID)}
				}
				if !op.recordError(ctx, raw, te) {
					log.Printf("[local-bridge] turn %s: stream error not traced (%s)", t.p.TurnID, te.Message)
				}
			}
		}
	}
	return nil
}

// TurnAbort is GoTurnBridge.abort for the watchdog: the reason, then (the
// runner's t.abort) the controller. onTurnAborted's releaseStoppedTurn
// finalize of the trace (aborted, the reason) is finishTrace's, on the
// turn's own goroutine once the stream ended (traceAbortReason): the
// watchdog's goroutine may not read the bubble a fold moves.
func (b localBridge) TurnAbort(_ context.Context, req nodebridge.TurnAbortRequest) error {
	t := b.t
	if !abortReasons[req.Reason] {
		return errors.New("bad abort reason " + req.Reason)
	}
	if t.isAborted() {
		return nil // Node's bt is gone: { ok: false }
	}
	t.mu.Lock()
	t.localAbortReason = req.Reason
	t.mu.Unlock()
	log.Printf("[Watchdog] Generation for thread %s exceeded its limit (%s), aborting", t.p.ThreadID, req.Reason)
	return nil
}

// traceAbortReason is the abort reason finishTrace finalizes the op with:
// the finish's, else a Node-less turn's watchdog reason.
func (t *turn) traceAbortReason(finish string) string {
	if finish != "" || !t.nodeLess() {
		return finish
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.localAbortReason
}

type turnShellSteerer interface {
	TurnShellSteer(ctx context.Context, turnID, toolCallID string) (active bool, promoted int, err error)
}

// watchNodeShellSteer polls the turn's steer queue while a Node-less turn's
// tool call executes on Node's tool shell (mirroring task_run.go's
// taskSteerPoll). Once a steer is queued, it asks Node to promote any
// foreground wait (Task, Bash, etc.) to the background so the steer is
// delivered without waiting for the tool call to finish (Discord: SongRenShuo).
func (t *turn) watchNodeShellSteer(ctx context.Context, toolCallID string) func() {
	steered := t.steerPending()
	steerer, ok := t.r.Bridge.(turnShellSteerer)
	if steered == nil || !ok {
		return func() {}
	}
	watchCtx, watchCancel := context.WithCancel(ctx)
	turnID := t.p.TurnID
	go func() {
		tick := time.NewTicker(taskSteerPoll)
		defer tick.Stop()
		errs := 0
		for {
			select {
			case <-watchCtx.Done():
				return
			case <-tick.C:
				if t.isAborted() || !steered() {
					continue
				}
				sctx, scancel := context.WithTimeout(watchCtx, bridgeCallTimeout)
				active, _, err := steerer.TurnShellSteer(sctx, turnID, toolCallID)
				scancel()
				if err != nil {
					if watchCtx.Err() != nil {
						return
					}
					if errs == 0 {
						log.Printf("[local-bridge] turn %s: steer promote on Node's tool shell: %v", turnID, err)
					}
					errs++
					if errs >= 3 {
						return
					}
					continue
				}
				if active {
					return
				}
			}
		}
	}()
	return watchCancel
}

// TurnTool is GoTurnBridge.tool on the turn's tool shell.
func (b localBridge) TurnTool(ctx context.Context, req nodebridge.TurnToolRequest) (*nodebridge.TurnToolResponse, error) {
	shell, err := b.t.nodeShell(ctx, "tool "+req.ToolName+b.t.takeNodeWhy(req.ToolCallID))
	if err != nil {
		return nil, err
	}
	req.Shell = shell
	stop := b.t.watchNodeShellSteer(ctx, req.ToolCallID)
	defer stop()
	return b.t.r.Bridge.TurnTool(ctx, req)
}

// TurnToolResult is GoTurnBridge.toolResult on the turn's tool shell.
func (b localBridge) TurnToolResult(ctx context.Context, req nodebridge.TurnToolResultRequest) (*nodebridge.TurnToolResponse, error) {
	shell, err := b.t.nodeShell(ctx, "tool result "+req.ToolName)
	if err != nil {
		return nil, err
	}
	req.Shell = shell
	return b.t.r.Bridge.TurnToolResult(ctx, req)
}

// nodeShell wakes Node for one of the turn's tool calls and returns the
// shell keys the call carries.
func (t *turn) nodeShell(ctx context.Context, what string) (*nodebridge.TurnToolShell, error) {
	shell := t.p.ToolShell
	if shell == nil || t.r.Bridge == nil {
		return nil, ErrNodeLess
	}
	if need := t.r.NeedNode; need != nil {
		if err := need(ctx, "go turn "+what); err != nil {
			return nil, err
		}
	}
	t.mu.Lock()
	if !t.shellOpen {
		log.Printf("[local-bridge] turn %s: %s runs on Node's tool shell", t.p.TurnID, what)
	}
	t.shellOpen = true
	t.mu.Unlock()
	return shell, nil
}

// closeNodeShell drops the turn's tool shell in Node at its end (an
// aborted turn's tools still running stop).
func (t *turn) closeNodeShell() {
	t.mu.Lock()
	open := t.shellOpen
	t.shellOpen = false
	t.mu.Unlock()
	if !open {
		return
	}
	c, ok := t.r.Bridge.(interface {
		TurnShellClose(ctx context.Context, turnID string, aborted bool) (bool, error)
	})
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), bridgeCallTimeout)
	defer cancel()
	if _, err := c.TurnShellClose(ctx, t.p.TurnID, t.isAborted()); err != nil {
		// Node drops an idle shell after 30 min itself.
		log.Printf("[local-bridge] turn %s: closing Node's tool shell: %v", t.p.TurnID, err)
	}
}

// TurnFinish is finishTurn and finalizeTurn's tail (localfinish.go).
func (b localBridge) TurnFinish(ctx context.Context, req nodebridge.TurnFinishRequest) (*nodebridge.TurnFinishResponse, error) {
	if !b.t.localFinish() {
		return nil, ErrNodeLess
	}
	return b.t.localTurnFinish(ctx, b, req), nil
}

// TurnValidate is GoTurnBridge.validate on the turn's tool shell.
func (b localBridge) TurnValidate(ctx context.Context, req nodebridge.TurnValidateRequest) (*nodebridge.TurnValidateResponse, error) {
	shell, err := b.t.nodeShell(ctx, "validate "+req.ToolName)
	if err != nil {
		return nil, err
	}
	req.Shell = shell
	return b.t.r.Bridge.TurnValidate(ctx, req)
}

// recordRejectionLocal is recordStreamError's recordRejection for a
// Node-less turn (Node's ran at onError, before the finish): Go writes the
// context-limit ledger.
func (t *turn) recordRejectionLocal(rejected float64) {
	changed, err := turnprep.RecordRejection(t.r.DataDir, turnprep.LimitKey(t.p.ProviderID, t.p.ModelID), rejected, time.Now().UnixMilli())
	switch {
	case err != nil:
		log.Printf("[local-bridge] turn %s: context-limits.json: %v", t.p.TurnID, err)
	case changed:
		log.Printf("[AutoCompact] %s rejected %s tokens — clamping its context window below that from now on", t.p.ModelID, jsjson.FormatNumber(rejected))
	}
}

// rejectionShadow (G7 (d) step 2 part 3) compares, for a turn Node holds,
// the ledger entry Go's recordRejection would leave with the one Node's
// finish wrote: before the finish it reads the file and applies Go's
// rejection; after it, it reads the file again.
type rejectionShadow struct {
	t        *turn
	rejected float64
	want     float64
	changes  bool
}

func (t *turn) startRejectionShadow(rejected float64) *rejectionShadow {
	if rejected <= 0 || t.nodeLess() || !localBridgeInGo() || t.r.DataDir == "" || t.p.ModelID == "" {
		return nil
	}
	want, changes := turnprep.ExpectRejection(t.r.DataDir, turnprep.LimitKey(t.p.ProviderID, t.p.ModelID), rejected)
	return &rejectionShadow{t: t, rejected: rejected, want: want, changes: changes}
}

func (s *rejectionShadow) check(err error) {
	if s == nil || err != nil {
		return
	}
	got, _ := turnprep.RejectionAt(s.t.r.DataDir, turnprep.LimitKey(s.t.p.ProviderID, s.t.p.ModelID))
	if got == s.want {
		log.Printf("[GoLimits] turn %s: context rejection %s agrees with Node (%s, changed=%v)", s.t.p.TurnID,
			jsjson.FormatNumber(s.rejected), jsjson.FormatNumber(got), s.changes)
		return
	}
	log.Printf("[GoLimits] mismatch: turn %s: context rejection %s: Go %s, Node %s", s.t.p.TurnID,
		jsjson.FormatNumber(s.rejected), jsjson.FormatNumber(s.want), jsjson.FormatNumber(got))
}
