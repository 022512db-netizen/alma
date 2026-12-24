package app

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// fa2StepValue is Chromium's InputType::StepUpFromLayoutObject for
// <input type="number" min max step>: ArrowUp (dir 1) / ArrowDown (-1)
// from text. An empty or unreadable text starts at 0, moved so one step
// lands in [lo, hi]; below min going up gives min, above max going down
// gives max, at the edge going further does nothing (ok false). A value
// off the step grid (base = min, or 0) snaps to it, which is the step.
// anyStep is step="any": a step of 1 with no snapping.
func fa2StepValue(text string, lo, hi, step float64, anyStep bool, dir int) (float64, bool) {
	if anyStep || step <= 0 {
		step = 1
	}
	if lo > hi {
		return 0, false
	}
	n := float64(dir)
	cur, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil || math.IsNaN(cur) || math.IsInf(cur, 0) {
		cur = 0
		diff := step * n
		if cur < lo-diff {
			cur = lo - diff
		}
		if cur > hi-diff {
			cur = hi - diff
		}
	}
	if dir > 0 && cur < lo {
		return lo, true
	}
	if dir < 0 && cur > hi {
		return hi, true
	}
	if dir > 0 && cur >= hi || dir < 0 && cur <= lo {
		return cur, false
	}
	base := 0.0
	if !math.IsInf(lo, -1) {
		base = lo
	}
	v := cur
	if !anyStep && fa2Mismatch(v, base, step) {
		if dir < 0 {
			v = base + math.Floor((v-base)/step)*step
		} else {
			v = base + math.Ceil((v-base)/step)*step
		}
		n -= float64(dir)
	}
	v = fa2Round(v + step*n)
	if v < lo {
		v = fa2Round(base + math.Ceil((lo-base)/step)*step)
	}
	if v > hi {
		v = fa2Round(base + math.Floor((hi-base)/step)*step)
	}
	return v, true
}

// fa2Mismatch is StepRange::StepMismatch: (v-base) not a whole number of
// steps, within the float noise Chromium's Decimal does not have.
func fa2Mismatch(v, base, step float64) bool {
	q := (v - base) / step
	return math.Abs(q-math.Round(q)) > 1e-9
}

// fa2Round drops binary float noise (0.1+0.2) from a stepped value, as
// Chromium's Decimal arithmetic never produces it.
func fa2Round(v float64) float64 {
	r, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'g', 12, 64), 64)
	return r
}

// fa2NumberStep is a2NumberStep with the input's step: ArrowUp /
// ArrowDown put fa2StepValue's result in the text (caret at the end) and
// apply it through set, as the input event would. A step that changes
// nothing still consumes the key, as Chromium's does.
func fa2NumberStep(in ui.Element, lo, hi, step float64, anyStep bool, set func(float64)) {
	end := x2CaretEnd(in) // x2_numstep.go: the caret goes to the end
	in.OnTextKey(func(k ui.TextKey) bool {
		if k.Mods != 0 || (k.Key != ui.KeyUp && k.Key != ui.KeyDown) || k.Composing() {
			return false
		}
		dir := 1
		if k.Key == ui.KeyDown {
			dir = -1
		}
		n, ok := fa2StepValue(k.Text(), lo, hi, step, anyStep, dir)
		if !ok {
			return true
		}
		k.SetText(strconv.FormatFloat(n, 'f', -1, 64))
		*end = true
		set(n)
		return true
	})
}

type fa2NumStepKey struct{}

type fa2NumStepSt struct {
	n  float64
	ok bool
}

// fa2NumStepped is x2NumStepped with the input's step (0 is 1): it
// reports a step taken since the last build, as the value its input
// event carries; draft, when given, also takes the new text.
func fa2NumStepped(in ui.Element, lo, hi, step float64, draft func(string)) (float64, bool) {
	st := ui.Local(in, fa2NumStepKey{}, func() fa2NumStepSt { return fa2NumStepSt{} })
	n, ok := st.n, st.ok
	st.ok = false
	if step <= 0 {
		step = 1
	}
	fa2NumberStep(in, lo, hi, step, false, func(v float64) {
		st.n, st.ok = v, true
		if draft != nil {
			draft(g3FormatNum(v))
		}
	})
	return n, ok
}

// fa2ActivityStep is ActivityRecorderSettings' NumberField step={...} per
// setting (shown units: ms, %, MB).
var fa2ActivityStep = map[string]float64{
	"snapshotDebounceMs":    100,
	"heartbeatIntervalMs":   1000,
	"idleThresholdMs":       5000,
	"typingPauseMs":         100,
	"visualCheckIntervalMs": 500,
	"jpegQuality":           5,
	"ocrEveryN":             1,
	"maxStorageMB":          100,
}

// fa2NetStep is NetworkSettings' NumberField step: the LLM timeouts
// (shown in seconds) step by 10, the others by 1.
func fa2NetStep(path string) float64 {
	switch path {
	case "network.llmTimeout", "network.streamIdleTimeout", "network.toolModelTimeout":
		return 10
	}
	return 1
}
