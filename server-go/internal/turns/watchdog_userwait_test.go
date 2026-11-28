package turns

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/userwait"
)

// A tool waiting on its approval card is not a hung tool: the watchdog's
// tool tier holds while the thread waits on its user, and comes back once
// the wait ends.
func TestWatchdogHoldsWhileWaitingOnUser(t *testing.T) {
	var tr userwait.Tracker
	var cancelled atomic.Bool
	wd := newWatchdog(&nodebridge.TurnPrepareResponse{StreamTimeoutMs: 60, ToolTimeoutMs: 60}, func() { cancelled.Store(true) }, nil,
		func() (bool, time.Duration) { return tr.State("t1") })
	wd.setInTool(true)
	end := tr.Begin("t1")
	wd.reset()
	time.Sleep(300 * time.Millisecond)
	if cancelled.Load() || wd.hasFired() {
		t.Fatal("fired while the approval card waited")
	}
	end()
	deadline := time.Now().Add(2 * time.Second)
	for !wd.hasFired() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !wd.hasFired() || !cancelled.Load() {
		t.Fatal("never fired after the wait")
	}
	if fired, e := wd.result(); !fired || e.DuringTool == nil || !*e.DuringTool {
		t.Fatalf("result %v %+v", fired, e)
	}
	wd.stop()
}
