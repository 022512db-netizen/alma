package ai

import (
	"math"
	"strings"
	"testing"
)

func TestPeakSpeedTrackerUniformAndBurst(t *testing.T) {
	// Uniform: 10 chunks/sec for 3 seconds (30 chunks * 10 CJK chars = 300 weight),
	// calibrated against 300 exact outputTokens -> 100.0 tok/s.
	var uniform peakSpeedTracker
	chunk10 := strings.Repeat("字", 10)
	for i := 0; i < 30; i++ {
		uniform.Add(float64(i*100), chunk10)
	}
	got := uniform.Peak(new(300), 3000)
	if got == nil || math.Abs(*got-100) > 0.01 {
		t.Fatalf("uniform peak = %v, want 100", got)
	}

	// Burst in the middle: 1s slow (20), 1s fast (200), 1s slow (20) -> total 240,
	// avg 80 tok/s, peak 200 tok/s.
	var burst peakSpeedTracker
	for i := 0; i < 10; i++ {
		burst.Add(float64(i*100), strings.Repeat("字", 2))
	}
	for i := 0; i < 10; i++ {
		burst.Add(float64(1000+i*100), strings.Repeat("字", 20))
	}
	for i := 0; i < 10; i++ {
		burst.Add(float64(2000+i*100), strings.Repeat("字", 2))
	}
	got = burst.Peak(new(240), 3000)
	if got == nil || math.Abs(*got-200) > 0.01 {
		t.Fatalf("burst peak = %v, want 200", got)
	}

	// Calibrated by exact outputTokens (2x the heuristic weight -> peak doubles too).
	got = burst.Peak(new(480), 3000)
	if got == nil || math.Abs(*got-400) > 0.01 {
		t.Fatalf("calibrated burst peak = %v, want 400", got)
	}
}

func TestPeakSpeedTrackerShortAndClamped(t *testing.T) {
	// Sub-1s streaming span -> nil (never emits noisy burst peak).
	var short peakSpeedTracker
	short.Add(100, "hello world")
	short.Add(950, "more text")
	if got := short.Peak(new(100), 950); got != nil {
		t.Fatalf("short span peak = %v, want nil", *got)
	}

	// Clamped to at least step average if responseTimeMs makes avg higher than window ratio.
	var slow peakSpeedTracker
	slow.Add(0, strings.Repeat("a", 40))    // weight 10
	slow.Add(1200, strings.Repeat("a", 40)) // weight 10, half-open window evicts t=0 -> maxWin=10, ratio=0.5
	// outputTokens=100 -> raw peak = 50, responseTimeMs=1200 -> stepAvg = 83.33 -> clamped to 83.33.
	got := slow.Peak(new(100), 1200)
	if got == nil || math.Abs(*got-83.33) > 0.01 {
		t.Fatalf("clamped peak = %v, want 83.33", got)
	}

	// Zero / nil outputTokens -> nil.
	if got := slow.Peak(nil, 1200); got != nil {
		t.Fatalf("nil outputTokens peak = %v, want nil", *got)
	}
	if got := slow.Peak(new(0), 1200); got != nil {
		t.Fatalf("zero outputTokens peak = %v, want nil", *got)
	}
}

// Speed is over the decode window: the wait for the first output comes off,
// unless the output came in one burst (Discord: xinmm).
func TestDecodeWindowMs(t *testing.T) {
	if got := DecodeWindowMs(5000, new(2000.0)); got != 3000 {
		t.Fatalf("decode = %v, want 3000", got)
	}
	if got := DecodeWindowMs(900, new(880.0)); got != 900 {
		t.Fatalf("burst = %v, want the whole 900", got)
	}
	if got := DecodeWindowMs(1200, nil); got != 1200 {
		t.Fatalf("no first output = %v, want 1200", got)
	}
}
