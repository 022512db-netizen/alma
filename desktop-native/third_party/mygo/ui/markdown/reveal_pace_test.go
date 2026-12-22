package markdown

import (
	"strings"
	"testing"
	"time"
)

// A slow stream (a burst a second) shows each burst's words over the
// second until the next, not all within a quarter of it and then nothing
// (Discord: tangcuyu).
func TestRevealSlowStreamFlowsBetweenBursts(t *testing.T) {
	var rs revealState
	r := &Reveal{}
	t0 := time.Unix(1000, 0)
	frame := 8 * time.Millisecond
	src := ""
	word := "word "
	// shownAt[i] is how much showed i frames after the fifth burst.
	var shownAt []int
	for burst := 0; burst < 6; burst++ {
		src += strings.Repeat(word, 12) // 60 bytes a second
		start := t0.Add(time.Duration(burst) * time.Second)
		for f := time.Duration(0); f < time.Second; f += frame {
			n, _ := rs.stepAt(start.Add(f), src, true, r)
			if burst == 5 {
				shownAt = append(shownAt, n)
			}
		}
	}
	base := len(src) - 60
	at := func(d time.Duration) int { return shownAt[int(d/frame)] - base }
	if got := at(300 * time.Millisecond); got >= 50 {
		t.Fatalf("300 ms into a burst %d of its 60 bytes show: it came out at once", got)
	}
	if got := at(600 * time.Millisecond); got <= 0 || got >= 60 {
		t.Fatalf("600 ms into a burst %d of its 60 bytes show, want some but not all", got)
	}
	if got := at(990 * time.Millisecond); got < 40 {
		t.Fatalf("by the next burst only %d of 60 bytes show", got)
	}
}

// A fast stream still catches up within CatchUp, and what a done stream
// left shows soon after, as before.
func TestRevealFastStreamCatchesUp(t *testing.T) {
	var rs revealState
	r := &Reveal{}
	t0 := time.Unix(1000, 0)
	src := ""
	now := t0
	for i := 0; i < 40; i++ { // a burst every 50 ms
		src += "abc def "
		for f := 0; f < 6; f++ {
			now = now.Add(8 * time.Millisecond)
			rs.stepAt(now, src, true, r)
		}
	}
	n, _ := rs.stepAt(now, src, true, r)
	if len(src)-n > 120 {
		t.Fatalf("fast stream fell %d bytes behind", len(src)-n)
	}
	// Done: what is left shows within catchUp.
	src += strings.Repeat("tail ", 30)
	for f := 0; f < 80; f++ {
		now = now.Add(8 * time.Millisecond)
		n, _ = rs.stepAt(now, src, false, r)
	}
	if n != len(src) {
		t.Fatalf("done stream: %d of %d shown after 640 ms", n, len(src))
	}
}

// A long quiet (a tool running) is not taken as the pace: the burst after
// it shows within CatchUp as a fast stream's does.
func TestRevealPauseIsNotThePace(t *testing.T) {
	var rs revealState
	r := &Reveal{}
	now := time.Unix(1000, 0)
	src := "hello "
	rs.stepAt(now, src, true, r)
	now = now.Add(5 * time.Second)
	src += strings.Repeat("more ", 10)
	var n int
	for f := 0; f < 40; f++ {
		n, _ = rs.stepAt(now, src, true, r)
		now = now.Add(8 * time.Millisecond)
	}
	if n != len(src) {
		t.Fatalf("after a pause %d of %d shown in 320 ms", n, len(src))
	}
}
