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

var sink [][]byte

func TestReleaseWhenIdle(t *testing.T) {
	old := debug.SetGCPercent(10000) // garbage stays until released
	defer debug.SetGCPercent(old)
	ticks := make(chan time.Time)
	released := make(chan struct{}, 8)
	done := make(chan struct{})
	go func() {
		releaseWhenIdle(ticks, func() { debug.FreeOSMemory(); released <- struct{}{} })
		close(done)
	}()
	burst := func() {
		for range 64 {
			sink = append(sink, make([]byte, 512<<10))
		}
		sink = nil
	}
	tick := func() { ticks <- time.Now() }
	count := func() int {
		time.Sleep(20 * time.Millisecond)
		return len(released)
	}
	burst()
	tick() // the burst's tick: busy
	if count() != 0 {
		t.Fatal("released while busy")
	}
	tick() // quiet, 32 MB of garbage
	tick() // still quiet: once per spell
	if n := count(); n != 1 {
		t.Fatalf("released %d times in one quiet spell, want 1", n)
	}
	burst()
	tick()
	tick()
	if n := count(); n != 2 {
		t.Fatalf("released %d times after a second burst, want 2", n)
	}
	close(ticks)
	<-done
}
