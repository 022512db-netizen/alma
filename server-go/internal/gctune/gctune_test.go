package gctune

import (
	"runtime"
	"runtime/debug"
	"testing"
	"time"
)

func TestPercent(t *testing.T) {
	for _, c := range []struct {
		live uint64
		want int
	}{
		{0, 10000},
		{1 << 20, 9500},
		{24 << 20, 300},
		{48 << 20, 100},
		{200 << 20, 100},
	} {
		if got := Percent(c.live, 100); got != c.want {
			t.Errorf("Percent(%d) = %d, want %d", c.live, got, c.want)
		}
	}
}

func TestStartRaisesGOGCForASmallHeap(t *testing.T) {
	t.Setenv("GOGC", "")
	old := debug.SetGCPercent(100)
	defer debug.SetGCPercent(old)
	Start()
	runtime.GC()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if p := debug.SetGCPercent(-1); p > 100 {
			debug.SetGCPercent(p)
			return
		} else {
			debug.SetGCPercent(p)
		}
		runtime.GC()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("GOGC still 100 after collections")
}
