package turns

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func f64ptr(v float64) *float64 { return &v }

// Case (a): A reasoning model emits preamble text (`data:`) and then thinks
// quietly for longer than chattyMs (without any keepalives on the wire).
// Receiving normal model data lines must NEVER slash streamMs down to chattyMs.
func TestWatchdogReasoningPreambleThenSilentThinkingKeepsStreamBudget(t *testing.T) {
	var cancelled atomic.Bool
	wd := newWatchdog(&nodebridge.TurnPrepareResponse{
		StreamTimeoutMs: 320,
		ToolTimeoutMs:   600,
		ChattyTimeoutMs: f64ptr(80),
	}, func() { cancelled.Store(true) }, nil)
	defer wd.stop()

	body := "data: {\"choices\":[{\"delta\":{\"content\":\"正在生成 Excel...\"}}]}\n\n"
	base := func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": {"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	}
	var activityCalls, keepaliveCalls atomic.Int32
	resp, err := withSSECallbacks(base, func() {
		activityCalls.Add(1)
		wd.reset()
	}, func() {
		keepaliveCalls.Add(1)
		wd.keepalive()
	}, nil)(&http.Request{})
	if err != nil {
		t.Fatal(err)
	}
	io.ReadAll(resp.Body)

	if activityCalls.Load() == 0 {
		t.Fatal("expected normal data line to invoke onActivity")
	}
	if keepaliveCalls.Load() != 0 {
		t.Fatalf("normal data line must not invoke onKeepalive, got %d", keepaliveCalls.Load())
	}

	// Quiet thinking longer than chattyMs (80ms) but well under streamMs (320ms).
	time.Sleep(160 * time.Millisecond)
	if cancelled.Load() || wd.hasFired() {
		_, e := wd.result()
		t.Fatalf("watchdog fired prematurely during silent thinking: %+v", e)
	}

	// Model resumes emitting data: resets full streamMs again.
	wd.reset()
	time.Sleep(120 * time.Millisecond)
	if cancelled.Load() || wd.hasFired() {
		_, e := wd.result()
		t.Fatalf("watchdog fired after model resumed: %+v", e)
	}
}

// Case (b): Behind Magpie, the reasoning model emits preamble text (`data:`)
// and Magpie sends `: keepalive` while upstream thinks longer than chattyMs
// (must NOT time out at chattyMs); if upstream hangs forever (> streamMs) while
// `: keepalive` keeps arriving, it MUST still time out at streamMs (0140dcd95).
func TestWatchdogMagpieKeepalivesPreserveStreamMsAndBoundHungUpstream(t *testing.T) {
	// Subcase (b1): preamble + periodic keepalives past chattyMs (< streamMs) stays alive.
	var cancelled atomic.Bool
	wd := newWatchdog(&nodebridge.TurnPrepareResponse{
		StreamTimeoutMs: 360,
		ToolTimeoutMs:   600,
		ChattyTimeoutMs: f64ptr(80),
	}, func() { cancelled.Store(true) }, nil)
	defer wd.stop()

	wd.reset() // preamble data line
	for i := 0; i < 6; i++ {
		time.Sleep(25 * time.Millisecond)
		wd.keepalive()
	}
	if cancelled.Load() || wd.hasFired() {
		_, e := wd.result()
		t.Fatalf("watchdog fired during active keepalives within streamMs: %+v", e)
	}

	// Subcase (b2): upstream hangs past streamMs while keepalives keep arriving -> still times out at streamMs.
	var hungCancelled atomic.Bool
	hung := newWatchdog(&nodebridge.TurnPrepareResponse{
		StreamTimeoutMs: 180,
		ToolTimeoutMs:   600,
		ChattyTimeoutMs: f64ptr(60),
	}, func() { hungCancelled.Store(true) }, nil)
	defer hung.stop()

	hung.reset()
	done := make(chan struct{})
	go func() {
		defer close(done)
		tk := time.NewTicker(20 * time.Millisecond)
		defer tk.Stop()
		deadline := time.Now().Add(600 * time.Millisecond)
		for !hung.hasFired() && time.Now().Before(deadline) {
			<-tk.C
			hung.keepalive()
		}
	}()
	<-done
	if !hung.hasFired() || !hungCancelled.Load() {
		t.Fatal("hung upstream behind keepalives never timed out at streamMs")
	}
	fired, e := hung.result()
	if !fired || e == nil || e.ThresholdMs == nil || *e.ThresholdMs != 180 {
		t.Fatalf("expected streamMs=180 timeout, got fired=%v err=%+v", fired, e)
	}
	if !strings.Contains(e.Reason, "No LLM streaming data for 180ms") {
		t.Fatalf("unexpected reason: %q", e.Reason)
	}
}

// Case (c): A transport that WAS emitting `: keepalive` suddenly goes completely
// dead (neither data nor keepalives for chattyMs) -> detects dead socket at chattyMs.
func TestWatchdogDeadKeepaliveTransportFiresAtChattyMs(t *testing.T) {
	var cancelled atomic.Bool
	wd := newWatchdog(&nodebridge.TurnPrepareResponse{
		StreamTimeoutMs: 500,
		ToolTimeoutMs:   600,
		ChattyTimeoutMs: f64ptr(70),
	}, func() { cancelled.Store(true) }, nil)
	defer wd.stop()

	wd.reset()
	wd.keepalive()
	start := time.Now()
	deadline := start.Add(350 * time.Millisecond)
	for !wd.hasFired() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	elapsed := time.Since(start)
	if !wd.hasFired() || !cancelled.Load() {
		t.Fatalf("dead keepalive transport did not fire at chattyMs within %v", elapsed)
	}
	fired, e := wd.result()
	if !fired || e == nil || e.ThresholdMs == nil || *e.ThresholdMs != 70 {
		t.Fatalf("expected chattyMs=70 timeout, got fired=%v err=%+v", fired, e)
	}
	if e.DuringTool == nil || *e.DuringTool {
		t.Fatalf("expected DuringTool=false, got %+v", e.DuringTool)
	}
	if !strings.Contains(e.Reason, "had been sending keepalives") {
		t.Fatalf("unexpected reason: %q", e.Reason)
	}
}

// Responses API opening lifecycle events (`response.created` + single
// `response.in_progress`) invoke neither onActivity nor onKeepalive; repeated
// `response.in_progress` invokes onKeepalive only; explicit `: keepalive` and
// `ping` invoke onKeepalive only.
func TestSSECallbacksClassifyDataKeepaliveAndLifecycle(t *testing.T) {
	run := func(body string) (act, ka int) {
		base := func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: 200,
				Header:     http.Header{"Content-Type": {"text/event-stream"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		}
		resp, err := withSSECallbacks(base, func() { act++ }, func() { ka++ }, nil)(&http.Request{})
		if err != nil {
			t.Fatal(err)
		}
		io.ReadAll(resp.Body)
		return act, ka
	}

	// Opening response.created + single response.in_progress: silent reasoning stays on streamMs.
	if act, ka := run("event: response.created\ndata: {\"type\":\"response.created\",\"response\":{}}\n\n" +
		"event: response.in_progress\ndata: {\"type\":\"response.in_progress\",\"response\":{}}\n\n"); act != 0 || ka != 0 {
		t.Fatalf("opening lifecycle events: act=%d ka=%d, want 0,0", act, ka)
	}
	// Repeated response.in_progress: keepalive (never activity).
	if act, ka := run("event: response.in_progress\ndata: {\"type\":\"response.in_progress\",\"response\":{}}\n\n" +
		"event: response.in_progress\ndata: {\"type\":\"response.in_progress\",\"response\":{}}\n\n"); act != 0 || ka == 0 {
		t.Fatalf("repeated response.in_progress: act=%d ka=%d, want 0,>0", act, ka)
	}
	// Explicit Magpie `: keepalive` and Anthropic `ping`: keepalive only.
	if act, ka := run(": keepalive\n\nevent: ping\ndata: {\"type\":\"ping\"}\n\n"); act != 0 || ka != 3 {
		t.Fatalf("explicit keepalives: act=%d ka=%d, want 0,3", act, ka)
	}
	// Normal data line: activity only.
	if act, ka := run("data: {\"type\":\"response.output_text.delta\",\"delta\":\"hi\"}\n\n"); act != 1 || ka != 0 {
		t.Fatalf("normal data: act=%d ka=%d, want 1,0", act, ka)
	}
}

// Entering tool execution or starting a new LLM step disarms the keepalive timer.
func TestWatchdogToolAndStepResetDisarmKeepalive(t *testing.T) {
	var cancelled atomic.Bool
	wd := newWatchdog(&nodebridge.TurnPrepareResponse{
		StreamTimeoutMs: 320,
		ToolTimeoutMs:   400,
		ChattyTimeoutMs: f64ptr(70),
	}, func() { cancelled.Store(true) }, nil)
	defer wd.stop()

	wd.reset()
	wd.keepalive()
	wd.setInTool(true)
	wd.reset()
	time.Sleep(130 * time.Millisecond)
	if cancelled.Load() || wd.hasFired() {
		t.Fatal("keepalive timer fired during tool execution")
	}

	wd.setInTool(false)
	wd.resetStep()
	wd.keepalive()
	wd.resetStep()
	time.Sleep(130 * time.Millisecond)
	if cancelled.Load() || wd.hasFired() {
		t.Fatal("keepalive timer fired after resetStep")
	}
}
