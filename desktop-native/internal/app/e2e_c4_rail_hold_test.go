//go:build e2e

package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2EC4RailHold: a pointer held still on the rail plays one detent,
// not a stream of them (Discord: Blues).
func TestE2EC4RailHold(t *testing.T) {
	for _, n := range []int{6, 40, 120} {
		e := artE2ESetup(t, false)
		var msgs []api.Message
		for i := 0; i < n; i++ {
			msgs = append(msgs, w5User(fmt.Sprintf("u%d", i), fmt.Sprintf("Question number %d about the project", i)))
			msgs = append(msgs, w5Asst(fmt.Sprintf("a%d", i), nil, w5Text(fmt.Sprintf("Answer %d.", i))))
		}
		w5Set(e, msgs...)
		e.idle(1500 * time.Millisecond)
		tr := e.a.w5().tl.track
		if tr.H <= 0 {
			t.Fatal("no timeline rail")
		}
		var played []string
		c4HapticTestHook = func(seq string) { played = append(played, seq) }
		for _, f := range []float32{0.1, 0.27, 0.5, 0.73, 0.93} {
			for _, dx := range []float32{tr.W / 2, 1, tr.W - 1} {
				played = nil
				e.tt.Move(tr.X+dx, tr.Y+tr.H*f)
				e.idle(2500 * time.Millisecond)
				t.Logf("n=%d f=%.2f dx=%.0f ticks=%d %q scroll=%v", n, f, dx, len(played), played, e.a.w5().tl.scroll)
				if len(played) > 1 {
					t.Errorf("n=%d f=%.2f dx=%.0f: holding still played %d detents", n, f, dx, len(played))
				}
			}
		}
		// The thread grows under a still pointer (a reply streams in, older
		// turns page in): the markers slide, the pointer didn't move.
		played = nil
		e.tt.Move(tr.X+tr.W/2, tr.Y+tr.H*0.4)
		e.idle(400 * time.Millisecond)
		first := len(played)
		for k := 0; k < 6; k++ {
			msgs = append(msgs, w5User(fmt.Sprintf("x%d", k), "More"), w5Asst(fmt.Sprintf("y%d", k), nil, w5Text("Sure.")))
			w5Set(e, msgs...)
			e.idle(300 * time.Millisecond)
		}
		t.Logf("n=%d grow: first=%d total=%d %q", n, first, len(played), played)
		if len(played) > first {
			t.Errorf("n=%d: a still pointer played %d detents as the thread grew", n, len(played)-first)
		}
		c4HapticTestHook = nil
	}
}
