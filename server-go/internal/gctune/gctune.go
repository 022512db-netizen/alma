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
