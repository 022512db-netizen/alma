package turns

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// Tokens / second sums every step over model time (Discord: G); mirrors
// electron/turnSpeed.test.ts.
func TestStepsOutputTiming(t *testing.T) {
	raw := json.RawMessage(`[
		{"usage":{"outputTokens":1200},"performance":{"responseTimeMs":40000}},
		{"usage":{"outputTokens":900},"performance":{"responseTimeMs":30000}},
		{"usage":{"outputTokens":809},"performance":{"responseTimeMs":27000}},
		{"usage":{"outputTokens":999}}
	]`)
	tokens, ms := stepsOutputTiming(raw)
	if tokens != 2909 || ms != 97000 {
		t.Fatalf("got %v tokens over %v ms", tokens, ms)
	}
	if got := jsToFixed(tokens/(ms/1000), 2); got != "29.99" {
		t.Fatalf("tps %s, want 29.99", got)
	}
	if tk, m := stepsOutputTiming(nil); tk != 0 || m != 0 {
		t.Fatal("no steps should give nothing")
	}
}

func TestStepsPeakTokensPerSecond(t *testing.T) {
	raw := json.RawMessage(`[
		{"usage":{"outputTokens":1200},"performance":{"responseTimeMs":40000,"peakOutputTokensPerSecond":92.4}},
		{"usage":{"outputTokens":900},"performance":{"responseTimeMs":30000,"peakOutputTokensPerSecond":185.27}},
		{"usage":{"outputTokens":809},"performance":{"responseTimeMs":27000}}
	]`)
	if got := stepsPeakTokensPerSecond(raw); got != 185.27 {
		t.Fatalf("peak = %v, want 185.27", got)
	}
	if got := stepsPeakTokensPerSecond(json.RawMessage(`[{"performance":{"peakOutputTokensPerSecond":0}}]`)); got != 0 {
		t.Fatalf("zero peak = %v, want 0", got)
	}
	if got := stepsPeakTokensPerSecond(nil); got != 0 {
		t.Fatalf("nil peak = %v, want 0", got)
	}
}

// A step's speed is over its decode window: the wait for its first output is
// not the model writing (Discord: xinmm). A step that sent its output in one
// burst keeps its whole response time.
func TestStepsOutputTimingDecodeWindow(t *testing.T) {
	raw := json.RawMessage(`[
		{"usage":{"outputTokens":300},"performance":{"responseTimeMs":5000,"timeToFirstOutputMs":2000}},
		{"usage":{"outputTokens":40},"performance":{"responseTimeMs":900,"timeToFirstOutputMs":880}}
	]`)
	tokens, ms := stepsOutputTiming(raw)
	if tokens != 340 || ms != 3900 {
		t.Fatalf("got %v tokens over %v ms, want 340 over 3900", tokens, ms)
	}
}

// Without step timings the window from the first token to the end loses the
// time tools ran in it, parallel runs counted once.
func TestToolBusyMs(t *testing.T) {
	tt := nodebridge.TurnToolTiming{
		StartTimestamps: map[string]float64{"a": 1000, "b": 1500, "c": 9000, "d": 50, "e": 4000},
		Durations:       map[string]float64{"a": 2000, "b": 2000, "c": 5000, "d": 100},
	}
	// a ∪ b = [1000, 3500]; c clipped to [9000, 10000]; d ends before the
	// window; e has no duration.
	if got := toolBusyMs(tt, 500, 10000); got != 3500 {
		t.Fatalf("busy = %v, want 3500", got)
	}
	if got := toolBusyMs(nodebridge.TurnToolTiming{}, 0, 10); got != 0 {
		t.Fatalf("no tools = %v", got)
	}
}
