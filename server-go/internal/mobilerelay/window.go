package mobilerelay

import "time"

// responseWindow is how much response body may be on its way to a phone that
// acknowledges what it takes in (`hrack`), over every request together; it
// mirrors electron/relay-response-window.ts.
//
// A fixed 256 KB window keeps a slow cellular downlink from piling bytes up at
// the relay, but it also caps a link at 256 KB per round trip: through a far
// relay at 400 ms that is 640 KB/s however fast both ends are. So the window
// starts at ResponseWindowBytes and moves with the acknowledgements: while the
// window held the sender back and round trips stay near the lowest seen, it
// grows by half once a round trip up to responseWindowMax; once round trips run
// well above the lowest (bytes queueing in front of the phone) it shrinks back
// toward ResponseWindowBytes, never below it. Callers hold Responder.mu.
type responseWindow struct {
	now       func() time.Time
	bytes     int
	sent      int
	acked     int
	log       []sentChunk
	minRTT    time.Duration
	minRTTAt  time.Time
	roundEnd  int
	limited   bool
	hasMinRTT bool
}

type sentChunk struct {
	end int
	at  time.Time
}

const (
	responseWindowMax = 4 * 1024 * 1024
	minRTTTTL         = 30 * time.Second
)

func newResponseWindow(now func() time.Time) *responseWindow {
	if now == nil {
		now = time.Now
	}
	return &responseWindow{now: now, bytes: ResponseWindowBytes}
}

func (w *responseWindow) unacked() int { return w.sent - w.acked }

// hasRoom reports whether another chunk may go.
func (w *responseWindow) hasRoom() bool {
	if w.unacked() < w.bytes {
		return true
	}
	w.limited = true
	return false
}

func (w *responseWindow) onSent(n int) {
	w.sent += n
	w.log = append(w.log, sentChunk{end: w.sent, at: w.now()})
}

// onAck records that the phone took in n more bytes.
func (w *responseWindow) onAck(n int) {
	w.acked = min(w.sent, w.acked+n)
	var at time.Time
	i := 0
	for i < len(w.log) && w.log[i].end <= w.acked {
		at = w.log[i].at
		i++
	}
	if i == 0 {
		return
	}
	w.log = append(w.log[:0], w.log[i:]...)
	t := w.now()
	rtt := t.Sub(at)
	if !w.hasMinRTT || rtt <= w.minRTT || t.Sub(w.minRTTAt) > minRTTTTL {
		w.minRTT, w.minRTTAt, w.hasMinRTT = rtt, t, true
	}
	if w.acked < w.roundEnd {
		return
	}
	if rtt > 2*w.minRTT+50*time.Millisecond {
		w.bytes = max(ResponseWindowBytes, w.bytes*7/10)
	} else if w.limited && rtt <= w.minRTT*5/4+20*time.Millisecond {
		w.bytes = min(responseWindowMax, w.bytes*3/2)
	}
	w.limited = false
	w.roundEnd = w.sent
}
