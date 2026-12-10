package app

import (
	"sync"
	"sync/atomic"
	"time"
)

const (
	gapResyncDebounce = 300 * time.Millisecond
	gapResyncBase     = 3 * time.Second
	gapResyncMax      = 60 * time.Second
)

// StreamDiag reports monotonic read-only counters for streaming delta recovery
// across the process lifetime (baseline and regression verification).
type StreamDiag struct {
	DeltaGaps            int64
	GapResyncs           int64
	EarlyOrphans         int64
	EarlyDropped         int64
	StaleSnapshots       int64
	SnapshotWritebacks   int64
	UnfinalizedOnTurnEnd int64
	PartAddDeduped       int64
}

var streamDiagCounters struct {
	deltaGaps            atomic.Int64
	gapResyncs           atomic.Int64
	earlyOrphans         atomic.Int64
	earlyDropped         atomic.Int64
	staleSnapshots       atomic.Int64
	snapshotWritebacks   atomic.Int64
	unfinalizedOnTurnEnd atomic.Int64
	partAddDeduped       atomic.Int64
}

// StreamDiagSnapshot returns a consistent copy of the read-only stream counters.
func StreamDiagSnapshot() StreamDiag {
	return StreamDiag{
		DeltaGaps:            streamDiagCounters.deltaGaps.Load(),
		GapResyncs:           streamDiagCounters.gapResyncs.Load(),
		EarlyOrphans:         streamDiagCounters.earlyOrphans.Load(),
		EarlyDropped:         streamDiagCounters.earlyDropped.Load(),
		StaleSnapshots:       streamDiagCounters.staleSnapshots.Load(),
		SnapshotWritebacks:   streamDiagCounters.snapshotWritebacks.Load(),
		UnfinalizedOnTurnEnd: streamDiagCounters.unfinalizedOnTurnEnd.Load(),
		PartAddDeduped:       streamDiagCounters.partAddDeduped.Load(),
	}
}

type gapKey struct {
	threadID  string
	messageID string
}

type gapEntry struct {
	tries int
	timer *time.Timer
}

var (
	gapResyncMu   sync.Mutex
	gapResyncMaps = map[*App]map[gapKey]*gapEntry{}
)

func gapResyncDelay(tries int) time.Duration {
	if tries <= 0 {
		return gapResyncDebounce
	}
	shift := tries - 1
	if shift > 5 {
		shift = 5
	}
	d := gapResyncBase << shift
	if d > gapResyncMax {
		return gapResyncMax
	}
	return d
}

// scheduleGapResync debounces brief WebSocket reordering (300 ms) and then
// backs off exponentially (3 s -> 60 s, matching Android's GapResync) so even
// a single dropped delta — including at the tail of a reply — recovers without
// saturating the link.
func (a *App) scheduleGapResync(threadID, messageID string) {
	if threadID == "" || messageID == "" || a.client == nil {
		return
	}
	k := gapKey{threadID: threadID, messageID: messageID}
	gapResyncMu.Lock()
	m := gapResyncMaps[a]
	if m == nil {
		m = map[gapKey]*gapEntry{}
		gapResyncMaps[a] = m
	}
	e := m[k]
	if e != nil && e.timer != nil {
		gapResyncMu.Unlock()
		return
	}
	if e == nil {
		e = &gapEntry{}
		m[k] = e
	}
	delay := gapResyncDelay(e.tries)
	e.tries++
	e.timer = time.AfterFunc(delay, func() {
		gapResyncMu.Lock()
		if cur := gapResyncMaps[a]; cur != nil && cur[k] == e {
			e.timer = nil
		}
		gapResyncMu.Unlock()
		a.update(func() {
			ts := a.states[threadID]
			if ts == nil {
				a.clearGapResync(threadID, messageID)
				return
			}
			needsGap := ts.accs[messageID] != nil && ts.accs[messageID].HasGap()
			needsEarly := len(ts.early[messageID]) > 0
			if !needsGap && !needsEarly {
				a.clearGapResync(threadID, messageID)
				return
			}
			streamDiagCounters.gapResyncs.Add(1)
			a.refetchLive(threadID)
		})
	})
	gapResyncMu.Unlock()
}

func (a *App) clearGapResync(threadID, messageID string) {
	k := gapKey{threadID: threadID, messageID: messageID}
	gapResyncMu.Lock()
	if m := gapResyncMaps[a]; m != nil {
		if e := m[k]; e != nil {
			if e.timer != nil {
				e.timer.Stop()
			}
			delete(m, k)
		}
	}
	gapResyncMu.Unlock()
}

func (a *App) clearThreadGapResyncs(threadID string) {
	gapResyncMu.Lock()
	if m := gapResyncMaps[a]; m != nil {
		for k, e := range m {
			if k.threadID == threadID {
				if e.timer != nil {
					e.timer.Stop()
				}
				delete(m, k)
			}
		}
	}
	gapResyncMu.Unlock()
}
