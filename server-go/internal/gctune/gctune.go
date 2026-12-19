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
	"strconv"
	"strings"
	"sync"
	"time"
)

// Floor is the smallest heap goal Start keeps.
const Floor = 96 << 20

// defaultServerMemLimit caps steady-state heap growth on long-running servers
// unless GOMEMLIMIT or ALMA_SERVER_MEMLIMIT overrides it.
const defaultServerMemLimit = 512 << 20

var memLimitOnce sync.Once

// parseServerMemLimit resolves the soft Go memory limit in bytes (0 = unset).
// Respects GOMEMLIMIT if already set by the user, or ALMA_SERVER_MEMLIMIT
// (MiB integer, or "0"/"off" to disable).
func parseServerMemLimit(getenv func(string) string) int64 {
	if strings.TrimSpace(getenv("GOMEMLIMIT")) != "" {
		return 0
	}
	raw := strings.TrimSpace(getenv("ALMA_SERVER_MEMLIMIT"))
	if raw == "" {
		return defaultServerMemLimit
	}
	if raw == "0" || strings.EqualFold(raw, "off") {
		return 0
	}
	if mb, err := strconv.ParseInt(raw, 10, 64); err == nil && mb > 0 {
		return mb << 20
	}
	return defaultServerMemLimit
}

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

// Headroom the default soft limit keeps above what the process needs. A
// soft limit at or under the live heap makes the GC run back to back: the
// runtime's limiter lets it take up to half of every core (field report,
// 0.4.2798: a 1 GiB database, 3 replies streaming, 313–552% CPU in
// gcDrain; X: @ajia1206).
const (
	memHeadroomMin = 128 << 20
	memLimitStep   = 32 << 20
)

// AdaptiveLimit is the soft limit for a live heap of live bytes and other
// bytes outside the heap (stacks, runtime metadata): base while that fits
// with headroom, else above it by half the live heap (at least
// memHeadroomMin), rounded up to memLimitStep. The GC then runs at most
// about twice as often as GOGC alone would have it, never continuously,
// and the limit comes back down as the heap shrinks.
func AdaptiveLimit(base int64, live, other uint64) int64 {
	need := int64(live) + int64(other) + max(int64(live)/2, memHeadroomMin)
	if need <= base {
		return base
	}
	return (need + memLimitStep - 1) / memLimitStep * memLimitStep
}

// Start sets a default soft memory limit (unless overridden) and re-tunes GOGC
// after every collection. An explicit GOGC in the environment is left alone.
// The default limit floats above the live heap (AdaptiveLimit), re-checked
// after every collection; one the user set stays as set.
func Start() {
	adaptive := false
	memLimitOnce.Do(func() {
		if lim := parseServerMemLimit(os.Getenv); lim > 0 {
			debug.SetMemoryLimit(lim)
			adaptive = lim == defaultServerMemLimit && strings.TrimSpace(os.Getenv("ALMA_SERVER_MEMLIMIT")) == ""
		}
	})
	limit := int64(defaultServerMemLimit)
	ls := []metrics.Sample{
		{Name: "/gc/heap/live:bytes"},
		{Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/memory/classes/heap/unused:bytes"},
		{Name: "/memory/classes/heap/free:bytes"},
		{Name: "/memory/classes/heap/released:bytes"},
	}
	float := func() {
		if !adaptive {
			return
		}
		metrics.Read(ls)
		var v [6]uint64
		for i := range ls {
			if ls[i].Value.Kind() == metrics.KindUint64 {
				v[i] = ls[i].Value.Uint64()
			}
		}
		var other uint64
		if heap := v[2] + v[3] + v[4] + v[5]; v[1] > heap {
			other = v[1] - heap
		}
		if next := AdaptiveLimit(defaultServerMemLimit, v[0], other); next != limit {
			debug.SetMemoryLimit(next)
			limit = next
		}
	}
	if os.Getenv("GOGC") != "" {
		if adaptive {
			arm()
			go func() {
				for range cycles {
					float()
				}
			}()
		}
		return
	}
	s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	tune := func() {
		metrics.Read(s)
		if s[0].Value.Kind() == metrics.KindUint64 {
			debug.SetGCPercent(Percent(s[0].Value.Uint64(), 100))
		}
		float()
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
	idleTick           = 2 * time.Second
	idleAlloc          = 1 << 20
	idleSlack          = 8 << 20
	activeReleaseEvery = 30 * time.Second
	activeFreeSlack    = 32 << 20
	activeHeapSlack    = 96 << 20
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
	var lastRelease time.Time
	released := false
	for now := range ticks {
		if lastRelease.IsZero() {
			lastRelease = now
		}
		metrics.Read(s)
		allocs := s[0].Value.Uint64()
		live := s[1].Value.Uint64()
		free := s[4].Value.Uint64()
		resident := s[2].Value.Uint64() + s[3].Value.Uint64() + free
		quiet := allocs-last < idleAlloc
		last = allocs
		if quiet {
			if !released && resident > live+idleSlack {
				release()
				released = true
				lastRelease = now
			}
			continue
		}
		released = false
		// On an active server with continuous background polling, quiet ticks
		// may rarely occur; still reclaim large free/dead heap slack periodically.
		if now.Sub(lastRelease) >= activeReleaseEvery && (free > activeFreeSlack || resident > live+activeHeapSlack) {
			release()
			lastRelease = now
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
