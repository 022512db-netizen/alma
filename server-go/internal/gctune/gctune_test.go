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

func TestParseServerMemLimit(t *testing.T) {
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	if got := parseServerMemLimit(env(nil)); got != defaultServerMemLimit {
		t.Fatalf("default = %d, want %d", got, defaultServerMemLimit)
	}
	if got := parseServerMemLimit(env(map[string]string{"GOMEMLIMIT": "512MiB"})); got != 0 {
		t.Fatalf("with GOMEMLIMIT = %d, want 0", got)
	}
	if got := parseServerMemLimit(env(map[string]string{"ALMA_SERVER_MEMLIMIT": "1024"})); got != 1024<<20 {
		t.Fatalf("custom = %d, want %d", got, int64(1024<<20))
	}
	for _, off := range []string{"0", "off", "OFF"} {
		if got := parseServerMemLimit(env(map[string]string{"ALMA_SERVER_MEMLIMIT": off})); got != 0 {
			t.Fatalf("off (%q) = %d, want 0", off, got)
		}
	}
	if got := parseServerMemLimit(env(map[string]string{"ALMA_SERVER_MEMLIMIT": "bogus"})); got != defaultServerMemLimit {
		t.Fatalf("invalid = %d, want default", got)
	}
}

func TestReleaseWhenIdleActiveServer(t *testing.T) {
	old := debug.SetGCPercent(10000)
	defer debug.SetGCPercent(old)
	ticks := make(chan time.Time)
	released := make(chan struct{}, 8)
	done := make(chan struct{})
	go func() {
		releaseWhenIdle(ticks, func() { debug.FreeOSMemory(); released <- struct{}{} })
		close(done)
	}()
	// Keep allocating > idleAlloc on every tick so quiet stays false, while
	// creating > activeHeapSlack (96 MiB) of dead heap.
	now := time.Now()
	for range 220 {
		sink = append(sink, make([]byte, 512<<10))
	}
	sink = nil
	ticks <- now
	// Allocate > idleAlloc before the next tick, advanced past activeReleaseEvery.
	for range 4 {
		sink = append(sink, make([]byte, 512<<10))
	}
	sink = nil
	ticks <- now.Add(activeReleaseEvery + time.Second)
	select {
	case <-released:
	case <-time.After(2 * time.Second):
		t.Fatal("expected periodic heap release on active server with large slack")
	}
	close(ticks)
	<-done
}

func TestAdaptiveLimit(t *testing.T) {
	const mb = 1 << 20
	base := int64(defaultServerMemLimit)
	if got := AdaptiveLimit(base, 100*mb, 30*mb); got != base {
		t.Fatalf("small heap keeps the base: %d MiB", got/mb)
	}
	for live := uint64(0); live < 4096*mb; live += 41 * mb {
		lim := AdaptiveLimit(base, live, 30*mb)
		if lim != base && (lim < int64(live)+30*mb+max(int64(live)/2, memHeadroomMin) || lim%memLimitStep != 0) {
			t.Fatalf("live %d MiB: limit %d MiB", live/mb, lim/mb)
		}
		if lim < base {
			t.Fatalf("below the base: %d", lim)
		}
	}
}
