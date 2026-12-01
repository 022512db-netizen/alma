package turns

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

// noNodeBridge fails the test on any call: a Node-less turn reaches no Node.
type noNodeBridge struct{ t *testing.T }

func (b noNodeBridge) fail(what string) {
	b.t.Helper()
	b.t.Errorf("Node's %s called for a Node-less turn", what)
}
func (b noNodeBridge) TurnRow(context.Context, nodebridge.TurnRowRequest) (*nodebridge.TurnRowResponse, error) {
	b.fail("row")
	return nil, errors.New("no")
}
func (b noNodeBridge) TurnSteering(context.Context, nodebridge.TurnSteeringRequest) (*nodebridge.TurnSteeringResponse, error) {
	b.fail("steering")
	return nil, errors.New("no")
}
func (b noNodeBridge) TurnTool(context.Context, nodebridge.TurnToolRequest) (*nodebridge.TurnToolResponse, error) {
	b.fail("tool")
	return nil, errors.New("no")
}
func (b noNodeBridge) TurnToolResult(context.Context, nodebridge.TurnToolResultRequest) (*nodebridge.TurnToolResponse, error) {
	b.fail("tool-result")
	return nil, errors.New("no")
}
func (b noNodeBridge) TurnFinish(context.Context, nodebridge.TurnFinishRequest) (*nodebridge.TurnFinishResponse, error) {
	b.fail("finish")
	return nil, errors.New("no")
}
func (b noNodeBridge) TurnValidate(context.Context, nodebridge.TurnValidateRequest) (*nodebridge.TurnValidateResponse, error) {
	b.fail("validate")
	return nil, errors.New("no")
}
func (b noNodeBridge) TurnTrace(context.Context, nodebridge.TurnTraceRequest) error {
	b.fail("trace")
	return errors.New("no")
}
func (b noNodeBridge) TurnAbort(context.Context, nodebridge.TurnAbortRequest) error {
	b.fail("abort")
	return errors.New("no")
}

// countBridge counts the calls Node gets (the kill switch's path).
type countBridge struct {
	noNodeBridge
	mu    sync.Mutex
	calls []string
}

func (b *countBridge) note(s string) { b.mu.Lock(); b.calls = append(b.calls, s); b.mu.Unlock() }
func (b *countBridge) TurnSteering(context.Context, nodebridge.TurnSteeringRequest) (*nodebridge.TurnSteeringResponse, error) {
	b.note("steering")
	return &nodebridge.TurnSteeringResponse{Pending: 7}, nil
}
func (b *countBridge) TurnTrace(context.Context, nodebridge.TurnTraceRequest) error {
	b.note("trace")
	return nil
}
func (b *countBridge) TurnAbort(context.Context, nodebridge.TurnAbortRequest) error {
	b.note("abort")
	return nil
}

func nodeLessTurn(t *testing.T, db *sql.DB, dataDir string) *turn {
	t.Helper()
	r := &Runner{Bridge: noNodeBridge{t}, DataDir: dataDir}
	if db != nil {
		r.DB = func() *sql.DB { return db }
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &turn{r: r, ctx: ctx, cancel: cancel, storageID: "th--a",
		p: &nodebridge.TurnPrepareResponse{TurnID: "tu", ThreadID: "th", ModelID: "p:m", NodeLess: true, RowPush: true, FinishPush: true}}
}

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	var mu sync.Mutex
	old := log.Writer()
	log.SetOutput(writerFunc(func(p []byte) (int, error) { mu.Lock(); defer mu.Unlock(); return buf.Write(p) }))
	t.Cleanup(func() { log.SetOutput(old) })
	return &buf
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestLocalBridgeKillSwitch(t *testing.T) {
	if !localBridgeInGo() || !LocalBridgeEnabled() {
		t.Fatal("on by default")
	}
	tr := nodeLessTurn(t, nil, "")
	if _, ok := tr.bridge().(localBridge); !ok || !tr.nodeLess() || tr.rowPush() || tr.finishPush() {
		t.Fatal("a Node-less turn answers in Go and pushes nothing to Node")
	}
	tr.p.NodeLess = false
	if _, ok := tr.bridge().(noNodeBridge); !ok {
		t.Fatal("a turn Node holds keeps the runner's Bridge")
	}
	tr.p.NodeLess = true
	for _, k := range []string{"ALMA_NODE_GEN_LOCAL_BRIDGE", "ALMA_NODE_GEN_LOCAL_ROW", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, "1")
			if _, ok := tr.bridge().(noNodeBridge); !ok || tr.nodeLess() {
				t.Fatalf("%s=1: the runner's Bridge", k)
			}
		})
	}
}

// shellBridge is Node's tool shell (G7 (d) step 5): it records the calls.
type shellBridge struct {
	noNodeBridge
	mu     sync.Mutex
	shells []*nodebridge.TurnToolShell
	calls  []string
	closed []string
}

func (b *shellBridge) got(what string, s *nodebridge.TurnToolShell) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, what)
	b.shells = append(b.shells, s)
}
func (b *shellBridge) TurnTool(_ context.Context, req nodebridge.TurnToolRequest) (*nodebridge.TurnToolResponse, error) {
	b.got("tool "+req.ToolName, req.Shell)
	return &nodebridge.TurnToolResponse{Output: json.RawMessage(`"ok"`)}, nil
}
func (b *shellBridge) TurnToolResult(_ context.Context, req nodebridge.TurnToolResultRequest) (*nodebridge.TurnToolResponse, error) {
	b.got("result "+req.ToolName, req.Shell)
	return &nodebridge.TurnToolResponse{}, nil
}
func (b *shellBridge) TurnValidate(_ context.Context, req nodebridge.TurnValidateRequest) (*nodebridge.TurnValidateResponse, error) {
	b.got("validate "+req.ToolName, req.Shell)
	return &nodebridge.TurnValidateResponse{Success: true}, nil
}
func (b *shellBridge) TurnShellClose(_ context.Context, turnID string, aborted bool) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = append(b.closed, turnID+map[bool]string{true: " aborted", false: ""}[aborted])
	return true, nil
}

// Step 5 slice 1: a Node-less turn's tool calls wake Node and run on its
// tool shell; the turn's end closes it.
func TestLocalBridgeToolShell(t *testing.T) {
	tr := nodeLessTurn(t, nil, "")
	sb := &shellBridge{noNodeBridge: noNodeBridge{t}}
	tr.r.Bridge = sb
	var needs []string
	needErr := error(nil)
	tr.r.NeedNode = func(_ context.Context, why string) error { needs = append(needs, why); return needErr }
	shell := &nodebridge.TurnToolShell{ThreadID: "th", Model: "p:m", MessageStorageID: "th--a"}
	tr.p.ToolShell = shell
	b := tr.bridge()
	ctx := context.Background()

	tr.closeNodeShell()
	if len(sb.closed) != 0 {
		t.Fatal("no call reached Node: nothing to close", sb.closed)
	}
	if _, err := b.TurnValidate(ctx, nodebridge.TurnValidateRequest{TurnID: "tu", ToolName: "Bash"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.TurnTool(ctx, nodebridge.TurnToolRequest{TurnID: "tu", ToolName: "Bash"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.TurnToolResult(ctx, nodebridge.TurnToolResultRequest{TurnID: "tu", ToolName: "mcp__x"}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(sb.calls, ",") != "validate Bash,tool Bash,result mcp__x" {
		t.Fatal(sb.calls)
	}
	for i, s := range sb.shells {
		if s != shell {
			t.Fatalf("call %d carried shell %v", i, s)
		}
	}
	if strings.Join(needs, ",") != "go turn validate Bash,go turn tool Bash,go turn tool result mcp__x" {
		t.Fatal("each call wakes Node first:", needs)
	}
	tr.closeNodeShell()
	tr.closeNodeShell()
	if strings.Join(sb.closed, ",") != "tu" {
		t.Fatal("closed once at the end:", sb.closed)
	}

	// Node does not come up: the call fails, Node's shell is not asked.
	needErr = errors.New("node did not start")
	if _, err := b.TurnTool(ctx, nodebridge.TurnToolRequest{TurnID: "tu", ToolName: "Bash"}); !errors.Is(err, needErr) {
		t.Fatal(err)
	}
	if len(sb.calls) != 3 {
		t.Fatal(sb.calls)
	}
	tr.closeNodeShell()
	if len(sb.closed) != 1 {
		t.Fatal("no shell opened:", sb.closed)
	}

	// An aborted turn's close stops its tools still running.
	needErr = nil
	if _, err := b.TurnTool(ctx, nodebridge.TurnToolRequest{TurnID: "tu", ToolName: "Bash"}); err != nil {
		t.Fatal(err)
	}
	tr.abort()
	tr.closeNodeShell()
	if strings.Join(sb.closed, ",") != "tu,tu aborted" {
		t.Fatal(sb.closed)
	}

	// With no shell keys the calls are Node's alone.
	tr.p.ToolShell = nil
	if _, err := b.TurnTool(ctx, nodebridge.TurnToolRequest{}); !errors.Is(err, ErrNodeLess) {
		t.Fatal(err)
	}
}

// The calls only Node answers fail fast, so the runner's fallbacks run (a
// tool call too when Go composed no shell keys).
func TestLocalBridgeNodeOnly(t *testing.T) {
	tr := nodeLessTurn(t, nil, "")
	b := tr.bridge()
	ctx := context.Background()
	if _, err := b.TurnTool(ctx, nodebridge.TurnToolRequest{}); !errors.Is(err, ErrNodeLess) {
		t.Error("tool", err)
	}
	if _, err := b.TurnToolResult(ctx, nodebridge.TurnToolResultRequest{}); !errors.Is(err, ErrNodeLess) {
		t.Error("tool result", err)
	}
	if _, err := b.TurnValidate(ctx, nodebridge.TurnValidateRequest{}); !errors.Is(err, ErrNodeLess) {
		t.Error("validate", err)
	}
	if _, err := b.TurnFinish(ctx, nodebridge.TurnFinishRequest{}); !errors.Is(err, ErrNodeLess) {
		t.Error("finish", err)
	}
	if _, err := tr.turnEndState(ctx, nodebridge.TurnEndStateRequest{}); !errors.Is(err, ErrNodeLess) {
		t.Error("end state", err)
	}
	if _, err := b.TurnRow(ctx, nodebridge.TurnRowRequest{Op: nodebridge.RowFirst}); !errors.Is(err, ErrNodeLess) {
		t.Error("a row op Go did not run", err)
	}
	if tr.endStateByGo() {
		t.Error("no end state to hand Node")
	}
	tr.openToolContext() // no Node call
}

func TestLocalBridgeTouch(t *testing.T) {
	tr := nodeLessTurn(t, nil, "")
	ctx := context.Background()
	if resp, err := tr.turnRow(ctx, nodebridge.TurnRowRequest{Op: RowTouch}); err != nil || resp.Aborted || len(resp.InsertOptions) != 0 {
		t.Fatal(resp, err)
	}
	if _, err := tr.turnRow(ctx, nodebridge.TurnRowRequest{Op: RowTouch, Insert: true}); !errors.Is(err, ErrNodeLess) {
		t.Fatal("insert options Go does not know:", err)
	}
	opts := []byte(`{"parentId":"u","slotId":null,"depth":1,"appendToActivePath":true}`)
	tr.setInsertOptions(opts)
	if resp, err := tr.turnRow(ctx, nodebridge.TurnRowRequest{Op: RowTouch, Insert: true}); err != nil || string(resp.InsertOptions) != string(opts) {
		t.Fatal(resp, err)
	}
	tr.abort()
	if resp, err := tr.turnRow(ctx, nodebridge.TurnRowRequest{Op: RowTouch, Insert: true}); err != nil || !resp.Aborted {
		t.Fatal("an aborted turn's touch:", resp, err)
	}
}

func TestLocalBridgeSteering(t *testing.T) {
	tr := nodeLessTurn(t, nil, "")
	q := []string{"s1", "s2"}
	tr.r.SteerQueue = func(thread string) []string {
		if thread != "th" {
			t.Errorf("thread %s", thread)
		}
		return q
	}
	ctx := context.Background()
	if !tr.steeringPending() {
		t.Fatal("peek: the registry's queue")
	}
	tr.r.SteerQueue = nil
	if tr.steeringPending() {
		t.Fatal("no queue, nothing pending")
	}
	buf := captureLog(t)
	resp, err := tr.bridge().TurnSteering(ctx, nodebridge.TurnSteeringRequest{Take: true, Queue: q})
	if err != nil || resp.Pending != 2 || len(resp.Steers) != 0 || resp.MessageStorageID != "" {
		t.Fatal("a take Go's fold refused folds nothing:", resp, err)
	}
	if !strings.Contains(buf.String(), "2 steering message(s) left queued") {
		t.Fatal(buf.String())
	}
	tr.abort()
	if resp, _ := tr.bridge().TurnSteering(ctx, nodebridge.TurnSteeringRequest{}); !resp.Aborted {
		t.Fatal("aborted")
	}
}

func TestLocalBridgeTrace(t *testing.T) {
	db := traceTestDB(t)
	traceClock(t)
	dir := t.TempDir()
	tr := nodeLessTurn(t, db, dir)
	ctx := context.Background()
	tr.trace = startTrace(ctx, db, "th--a", "th", "p", "m")
	tr.p.SystemPrompt = "sys"
	b := tr.bridge()
	err := b.TurnTrace(ctx, nodebridge.TurnTraceRequest{MessageStorageID: "th--a",
		Step:       json.RawMessage(`{"stepNumber":0,"finishReason":"stop","rawFinishReason":"end_turn","usage":{"inputTokens":3}}`),
		Signatures: []string{"sig-local-1"}})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, "step", opRow(t, db, "op_th--a"), map[string]any{"step_count": int64(1), "input_tokens": int64(3)})
	goThinkingLedger.mu.Lock()
	h := goThinkingLedger.recorded["sig-local-1"]
	goThinkingLedger.mu.Unlock()
	if h != hashSystemPrompt("sys") {
		t.Fatalf("signature bound to %q", h)
	}
	_ = b.TurnTrace(ctx, nodebridge.TurnTraceRequest{MessageStorageID: "th--a", Signatures: []string{"sig-local-2"}, SystemHash: "given"})
	goThinkingLedger.mu.Lock()
	h = goThinkingLedger.recorded["sig-local-2"]
	goThinkingLedger.mu.Unlock()
	if h != "given" {
		t.Fatalf("the step's hash: %q", h)
	}

	// A context-window stream error: the op's error, and the rejection in
	// the context-limit ledger at once (no finish reaches Node).
	buf := captureLog(t)
	msg := "prompt is too long: 50000 tokens > 40000 maximum"
	if err := b.TurnTrace(ctx, nodebridge.TurnTraceRequest{MessageStorageID: "th--a", Error: &nodebridge.TurnError{Name: "AI_APICallError", Message: msg}}); err != nil {
		t.Fatal(err)
	}
	expect(t, "error", opRow(t, db, "op_th--a"), map[string]any{"error_name": "AI_APICallError", "error_message": msg})
	if r, ok := turnprep.RejectionAt(dir, "p:m"); !ok || r != 50000 {
		t.Fatalf("rejection %v %v", r, ok)
	}
	if !strings.Contains(buf.String(), "[AutoCompact] p:m rejected 50000 tokens — clamping its context window below that from now on") {
		t.Fatal(buf.String())
	}
	if tr.takeContextRejection() != 0 {
		t.Fatal("nothing held for a finish")
	}
	// A provider's error object: String() is [object Object], no rejection.
	if err := b.TurnTrace(ctx, nodebridge.TurnTraceRequest{MessageStorageID: "th--a", Error: &nodebridge.TurnError{Message: "prompt is too long: 30000 tokens > 20000 maximum"},
		RawError: json.RawMessage(`{"type":"overloaded_error","message":"prompt is too long: 30000 tokens > 20000 maximum"}`)}); err != nil {
		t.Fatal(err)
	}
	if r, _ := turnprep.RejectionAt(dir, "p:m"); r != 50000 {
		t.Fatalf("an object's rejection recorded: %v", r)
	}
	expect(t, "object error", opRow(t, db, "op_th--a"), map[string]any{"error_name": "Object"})
	// ErrorTraced: the row is Go's already.
	if _, err := db.Exec(`UPDATE agent_op_traces SET error_name = 'kept' WHERE id = 'op_th--a'`); err != nil {
		t.Fatal(err)
	}
	_ = b.TurnTrace(ctx, nodebridge.TurnTraceRequest{MessageStorageID: "th--a", Error: &nodebridge.TurnError{Message: "x"}, ErrorTraced: true})
	expect(t, "traced", opRow(t, db, "op_th--a"), map[string]any{"error_name": "kept"})

	// onStreamError on a Node-less turn reaches no Node either.
	tr.onStreamError(errors.New("prompt is too long: 45000 tokens > 40000 maximum"))
	if r, _ := turnprep.RejectionAt(dir, "p:m"); r != 45000 {
		t.Fatalf("onStreamError's rejection: %v", r)
	}
}

func TestLocalBridgeAbort(t *testing.T) {
	db := traceTestDB(t)
	traceClock(t)
	tr := nodeLessTurn(t, db, "")
	ctx := context.Background()
	tr.trace = startTrace(ctx, db, "th--a", "th", "p", "m")
	b := tr.bridge()
	if err := b.TurnAbort(ctx, nodebridge.TurnAbortRequest{Reason: "user"}); err == nil {
		t.Fatal("ABORT_REASONS only")
	}
	buf := captureLog(t)
	if err := b.TurnAbort(ctx, nodebridge.TurnAbortRequest{Reason: "max_generation_time"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "[Watchdog] Generation for thread th exceeded its limit (max_generation_time), aborting") || tr.localAbortReason != "max_generation_time" {
		t.Fatal(buf.String(), tr.localAbortReason)
	}
	if got := tr.traceAbortReason(""); got != "max_generation_time" {
		t.Fatal(got)
	}
	if got := tr.traceAbortReason("inactivity_timeout"); got != "inactivity_timeout" {
		t.Fatal("the finish's own reason first:", got)
	}
	tr.finishTrace(nil, tr.traceAbortReason(""))
	expect(t, "aborted", opRow(t, db, "op_th--a"), map[string]any{"status": "aborted", "turn_end_reason": "max_generation_time", "turn_end_reason_source": "abort"})
	tr.abort()
	if err := b.TurnAbort(ctx, nodebridge.TurnAbortRequest{Reason: "inactivity_timeout"}); err != nil || tr.localAbortReason != "max_generation_time" {
		t.Fatal("an aborted turn keeps its reason", err, tr.localAbortReason)
	}
}

// The kill switch: the same calls go to Node.
func TestLocalBridgeKillSwitchCalls(t *testing.T) {
	t.Setenv("ALMA_NODE_GEN_LOCAL_BRIDGE", "1")
	tr := nodeLessTurn(t, nil, "")
	cb := &countBridge{noNodeBridge: noNodeBridge{t}}
	tr.r.Bridge = cb
	if !tr.steeringPending() {
		t.Fatal("Node's peek")
	}
	tr.onStreamError(errors.New("boom"))
	_ = tr.bridge().TurnAbort(context.Background(), nodebridge.TurnAbortRequest{Reason: "max_generation_time"})
	if got := strings.Join(cb.calls, ","); got != "steering,trace,abort" {
		t.Fatal(got)
	}
}

// The finish shadow, for a turn Node holds: Go's recordRejection against
// the file Node's finish wrote.
func TestRejectionShadow(t *testing.T) {
	dir := t.TempDir()
	tr := nodeLessTurn(t, nil, dir)
	tr.p.NodeLess = false
	path := filepath.Join(dir, "context-limits.json")
	nodeWrites := func(body string) {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	buf := captureLog(t)
	s := tr.startRejectionShadow(30000)
	nodeWrites(`{"p:m":{"rejectedAt":30000,"updatedAt":1}}`)
	s.check(nil)
	if !strings.Contains(buf.String(), "[GoLimits] turn tu: context rejection 30000 agrees with Node (30000, changed=true)") {
		t.Fatal(buf.String())
	}
	buf.Reset()
	s = tr.startRejectionShadow(40000) // larger: Node keeps 30000
	s.check(nil)
	if !strings.Contains(buf.String(), "agrees with Node (30000, changed=false)") {
		t.Fatal(buf.String())
	}
	buf.Reset()
	s = tr.startRejectionShadow(20000)
	nodeWrites(`{"p:m":{"rejectedAt":25000,"updatedAt":1}}`) // not what recordRejection leaves
	s.check(nil)
	if !strings.Contains(buf.String(), "[GoLimits] mismatch: turn tu: context rejection 20000: Go 20000, Node 25000") {
		t.Fatal(buf.String())
	}
	if tr.startRejectionShadow(0) != nil {
		t.Fatal("no rejection, no shadow")
	}
	tr.p.NodeLess = true
	if tr.startRejectionShadow(10000) != nil {
		t.Fatal("a Node-less turn recorded it itself")
	}
}
