package cron

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G240b (Discord: Ian): a Node parked and woken again sends op start once
// more. KeepForNext at the park lets that start adopt the running scheduler
// (the interval is not re-armed, runs.json is not reloaded) instead of
// Start's reset, which took the run in flight for one a restart cut off.
func TestKeepForNextAdoptsTheWokenNodesStart(t *testing.T) {
	h := newHarness(t)
	job := h.mustAdd(`{"name":"g240b","scheduleType":"every","schedule":"5m","executionMode":"main","payload":{"threadId":"current-thread"}}`)
	k := mapKey(job.Val("id"))
	phase := func() float64 {
		var p float64
		h.do(func(*task) { p = h.s.live[k].nextTickAt })
		return p
	}
	start := func() {
		b := jsonx.NewObject()
		b.Set("op", "start")
		b.Set("dir", h.dir)
		b.Set("timezone", "UTC")
		h.s.nodeOp("start", b)
	}
	before := phase()
	h.s.KeepForNext()
	h.advance(1000)
	start()
	if p := phase(); p != before {
		t.Fatalf("the woken Node's op start re-armed the interval: %v, was %v", p, before)
	}
	// Without a park in between, a second op start is Start's reset, as before.
	h.advance(1000)
	start()
	if p := phase(); p == before {
		t.Fatal("an op start with no park in between adopted")
	}
}

func TestKeepForNextNeedsAStartedScheduler(t *testing.T) {
	h := newHarness(t)
	h.s.Stop()
	h.s.KeepForNext()
	if h.s.adopts(h.dir, "UTC") {
		t.Fatal("a stopped scheduler is adopted")
	}
}
