// Package gctune gives the collector a heap-goal floor. With GOGC=100 and
// a server's small live heap (tens of MB), one large read (a thread list,
// a long conversation: several MB of short-lived values) runs the
// collector several times over, and the runtime hands the pages back to
// the OS between cycles (madvise) only to fault them in again. V8 sizes
// its young generation for that; Go needs a floor.
package gctune

import (
	"os"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"time"
)

// Floor is the smallest heap goal Start keeps.
const Floor = 96 << 20

// Percent is the GOGC that puts the heap goal at Floor for a live heap of
// live bytes, and never below base (GOGC=100 once live*2 passes Floor).
func Percent(live uint64, base int) int {
	if live == 0 {
		live = 1
	}
	p := int(Floor/live)*100 - 100
	if p < base {
		return base
	}
	return min(p, 10000)
}

// Start re-tunes GOGC after every collection. An explicit GOGC in the
// environment is left alone.
func Start() {
	if os.Getenv("GOGC") != "" {
		return
	}
	s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	tune := func() {
		metrics.Read(s)
		if s[0].Value.Kind() == metrics.KindUint64 {
			debug.SetGCPercent(Percent(s[0].Value.Uint64(), 100))
		}
	}
	tune()
	arm()
	go func() {
		for range cycles {
			tune()
		}
	}()
	// The first collection only moves sync.Pool contents (httpx's response
	// buffers, MBs after a thread list) to the victim cache; the second
	// frees them, and FreeOSMemory returns the pages.
	go releaseWhenIdle(time.NewTicker(idleTick).C, func() { runtime.GC(); debug.FreeOSMemory() })
}

// The floor lets garbage pile up to 96 MB between collections, which is
// right while requests come and wrong once they stop: a server sitting
// idle would keep its last burst's garbage resident. After a quiet tick
// (under idleAlloc allocated) with that much to give back, collect and
// return the pages, once per quiet spell.
const (
	idleTick  = 2 * time.Second
	idleAlloc = 1 << 20
	idleSlack = 8 << 20
)

func releaseWhenIdle(ticks <-chan time.Time, release func()) {
	s := []metrics.Sample{
		{Name: "/gc/heap/allocs:bytes"},
		{Name: "/gc/heap/live:bytes"},
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/memory/classes/heap/unused:bytes"},
		{Name: "/memory/classes/heap/free:bytes"},
	}
	var last uint64
	released := false
	for range ticks {
		metrics.Read(s)
		allocs := s[0].Value.Uint64()
		quiet := allocs-last < idleAlloc
		last = allocs
		if !quiet {
			released = false
			continue
		}
		resident := s[2].Value.Uint64() + s[3].Value.Uint64() + s[4].Value.Uint64()
		if !released && resident > s[1].Value.Uint64()+idleSlack {
			release()
			released = true
		}
	}
}

var cycles = make(chan struct{}, 1)

// arm sets a finalizer that runs after the next collection and re-arms.
func arm() {
	s := new([16]byte)
	runtime.SetFinalizer(s, func(*[16]byte) {
		select {
		case cycles <- struct{}{}:
		default:
		}
		arm()
	})
}
