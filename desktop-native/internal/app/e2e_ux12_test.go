//go:build e2e

package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EUx12Find is find in thread: the bar over the messages, every
// match marked and the current one stronger.
func TestE2EUx12Find(t *testing.T) {
	a, ts := findSeed(12)
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	frames := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(5)
	a.findKey(false)
	frames(2)
	tt.Type("deploy")
	frames(4)
	for a.find.idx != 0 {
		a.findStep(ts, -1)
	}
	a.findStep(ts, 1)
	frames(10)
	t.Logf("hits %d idx %d texts %q", len(a.find.hits), a.find.idx, tt.Texts())
	if len(a.find.hits) != 36 {
		t.Fatalf("hits = %d", len(a.find.hits))
	}
	shot(t, tt, "ux12-1-find-light")
	tt.SetDark(true)
	frames(20)
	shot(t, tt, "ux12-2-find-dark")
	tt.SetDark(false)
	for i := 0; i < 20; i++ {
		a.findStep(ts, 1)
	}
	frames(10)
	shot(t, tt, "ux12-3-find-far")
	tt.Type("zz")
	frames(3)
	shot(t, tt, "ux12-4-find-none")
}
