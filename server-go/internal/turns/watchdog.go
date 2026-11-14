package turns

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// watchdog is streamTurn's inactivity timer for one streamText call: it is
// re-armed by every step start, snapshot and SSE line; when it fires it
// cancels the call and the turn fails with StreamInactivityTimeoutError.
// While a tool waits on its execution the tool tier applies; a transport
// that has been sending keepalives gets the shorter "chatty" tier.
type watchdog struct {
	streamMs, toolMs float64
	chattyMs         *float64
	sawTransport     func() bool
	cancel           context.CancelFunc

	mu      sync.Mutex
	epoch   uint64
	timer   *time.Timer
	inTool  bool
	stopped bool

	fired       bool
	thresholdMs float64
	reason      string
	duringTool  bool
}

func newWatchdog(p *nodebridge.TurnPrepareResponse, cancel context.CancelFunc, sawTransport func() bool) *watchdog {
	return &watchdog{streamMs: p.StreamTimeoutMs, toolMs: p.ToolTimeoutMs, chattyMs: p.ChattyTimeoutMs, sawTransport: sawTransport, cancel: cancel}
}

// threshold is the active tier (0 = no timeout).
func (w *watchdog) threshold() (float64, string) {
	if w.inTool && w.toolMs > 0 {
		return w.toolMs, fmt.Sprintf("Tool execution produced no output for %vms", w.toolMs)
	}
	if w.chattyMs != nil && *w.chattyMs > 0 && *w.chattyMs < w.streamMs && w.sawTransport != nil && w.sawTransport() {
		return *w.chattyMs, fmt.Sprintf("No LLM streaming data for %vms on a transport that had been sending keepalives (treating as a dead stream rather than a slow one)", *w.chattyMs)
	}
	return w.streamMs, fmt.Sprintf("No LLM streaming data for %vms", w.streamMs)
}

func (w *watchdog) reset() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped || w.fired {
		return
	}
	w.epoch++
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	ms, _ := w.threshold()
	if ms <= 0 {
		return
	}
	e := w.epoch
	w.timer = time.AfterFunc(time.Duration(ms*float64(time.Millisecond)), func() { w.fire(e) })
}

func (w *watchdog) fire(epoch uint64) {
	w.mu.Lock()
	if w.stopped || w.fired || epoch != w.epoch {
		w.mu.Unlock()
		return
	}
	w.fired = true
	w.thresholdMs, w.reason = w.threshold()
	w.duringTool = w.inTool && w.toolMs > 0
	w.mu.Unlock()
	w.cancel()
}

func (w *watchdog) setInTool(v bool) {
	w.mu.Lock()
	w.inTool = v
	w.mu.Unlock()
}

func (w *watchdog) hasFired() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.fired
}

func (w *watchdog) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stopped = true
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
}

// result is the timeout error when the watchdog fired.
func (w *watchdog) result() (bool, *nodebridge.TurnError) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.fired {
		return false, nil
	}
	th, during := w.thresholdMs, w.duringTool
	return true, &nodebridge.TurnError{Message: "STREAM_INACTIVITY_TIMEOUT", Name: "StreamInactivityTimeoutError",
		ThresholdMs: &th, Reason: w.reason, DuringTool: &during}
}
