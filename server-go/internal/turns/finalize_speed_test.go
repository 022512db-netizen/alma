package turns

import (
	"encoding/json"
	"testing"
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
