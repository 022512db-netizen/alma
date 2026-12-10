package screenlive

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// opChain runs ops one at a time, in the order asked (a JS promise chain).
type opChain struct {
	mu   sync.Mutex
	tail chan struct{}
}

func (c *opChain) run(f func()) {
	c.mu.Lock()
	prev := c.tail
	done := make(chan struct{})
	c.tail = done
	c.mu.Unlock()
	if prev != nil {
		<-prev
	}
	defer close(done)
	f()
}

// startEvery is setInterval on an AfterFunc clock; f runs with no lock held.
func startEvery(after func(time.Duration, func()) func() bool, d time.Duration, f func()) *timer {
	var mu sync.Mutex
	var cur func() bool
	gen := 0
	stopped := false
	var arm func()
	arm = func() {
		gen++
		mine := gen
		cur = after(d, func() {
			mu.Lock()
			if stopped || gen != mine {
				mu.Unlock()
				return
			}
			arm()
			mu.Unlock()
			f()
		})
	}
	mu.Lock()
	arm()
	mu.Unlock()
	return &timer{stop: func() bool {
		mu.Lock()
		defer mu.Unlock()
		stopped = true
		return cur()
	}}
}

// ---- a window at the phone's shape (screen-window-fit.ts) ----
// A window shown alone on the phone, "Fit to phone screen" on, is resized
// to the phone's picture; it goes back where it was a moment after the
// phone leaves it, unless someone at the Mac moved it since. One registry
// for every connection, keyed by window: a reconnect finds the window's
// first frame, not the fitted one.

// WindowFrame is a window's frame in points.
type WindowFrame struct{ X, Y, Width, Height float64 }

// WindowFitOps are the helper's window_fit and window_place.
type WindowFitOps struct {
	Fit   func(ctx context.Context, windowID int64, width, height float64) (before, frame WindowFrame, err error)
	Place func(ctx context.Context, windowID int64, frame, expect WindowFrame) (placed bool, err error)
}

// WindowFitRelease: how long a window let go waits before it goes back; a
// reconnect takes it again within this.
const WindowFitRelease = 4 * time.Second

type fittedWindow struct {
	before, frame WindowFrame
	holders       map[string]bool
	restore       *timer
}

type WindowFits struct {
	ops          WindowFitOps
	releaseAfter time.Duration
	afterFunc    func(time.Duration, func()) func() bool
	logf         func(string, ...any)

	mu     sync.Mutex
	fitted map[int64]*fittedWindow
	chains map[int64]*opChain
}

func NewWindowFits(ops WindowFitOps, releaseAfter time.Duration, afterFunc func(time.Duration, func()) func() bool, logf func(string, ...any)) *WindowFits {
	if afterFunc == nil {
		afterFunc = func(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop }
	}
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &WindowFits{ops: ops, releaseAfter: releaseAfter, afterFunc: afterFunc, logf: logf, fitted: map[int64]*fittedWindow{}, chains: map[int64]*opChain{}}
}

// chain: each window's ops in order, so a fit and its restore never cross.
func (w *WindowFits) chain(wid int64) *opChain {
	w.mu.Lock()
	defer w.mu.Unlock()
	c := w.chains[wid]
	if c == nil {
		c = &opChain{}
		w.chains[wid] = c
	}
	return c
}

// Fit puts window wid at width×height points for holder; the answer is
// where it is now (nil when the Mac couldn't).
func (w *WindowFits) Fit(holder string, wid int64, width, height float64) *WindowFrame {
	var out *WindowFrame
	w.chain(wid).run(func() {
		w.mu.Lock()
		was := w.fitted[wid]
		if was != nil && was.restore != nil {
			was.restore.cancel()
			was.restore = nil
		}
		w.mu.Unlock()
		rw, rh := jsRound(width), jsRound(height)
		before, frame, err := w.ops.Fit(context.Background(), wid, rw, rh)
		if err != nil {
			w.logf("[screen-live] window %d not fitted: %s", wid, errMessage(err))
			return
		}
		w.mu.Lock()
		entry := was
		if entry == nil {
			entry = &fittedWindow{before: before, holders: map[string]bool{}}
		}
		entry.frame = frame
		entry.holders[holder] = true
		w.fitted[wid] = entry
		w.mu.Unlock()
		if was == nil {
			w.logf("[screen-live] window %d fitted to the phone: %s → %s (asked %s×%s)", wid, fmtFrame(before), fmtFrame(frame), fmtInt(rw), fmtInt(rh))
		}
		f := frame
		out = &f
	})
	return out
}

// Release: holder lets window wid go (nil: every window it holds); the
// last one out puts it back, a moment later.
func (w *WindowFits) Release(holder string, wid *int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for id, entry := range w.fitted {
		if wid != nil && id != *wid {
			continue
		}
		if !entry.holders[holder] {
			continue
		}
		delete(entry.holders, holder)
		if len(entry.holders) > 0 || entry.restore != nil {
			continue
		}
		id, entry := id, entry
		entry.restore = &timer{stop: w.afterFunc(w.releaseAfter, func() { w.restore(id, entry) })}
	}
}

func (w *WindowFits) restore(wid int64, entry *fittedWindow) {
	w.mu.Lock()
	entry.restore = nil
	if len(entry.holders) > 0 || w.fitted[wid] != entry {
		w.mu.Unlock()
		return
	}
	delete(w.fitted, wid)
	w.mu.Unlock()
	go w.chain(wid).run(func() {
		placed, err := w.ops.Place(context.Background(), wid, entry.before, entry.frame)
		switch {
		case err != nil:
			w.logf("[screen-live] window %d not put back: %s", wid, errMessage(err))
		case placed:
			w.logf("[screen-live] window %d back at %s", wid, fmtFrame(entry.before))
		default:
			w.logf("[screen-live] window %d left where it is: moved at the computer since", wid)
		}
	})
}

// Holds: whether holder has window wid fitted.
func (w *WindowFits) Holds(holder string, wid int64) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	e := w.fitted[wid]
	return e != nil && e.holders[holder]
}

func fmtInt(v float64) string { return fmt.Sprintf("%d", int64(jsRound(v))) }

func fmtFrame(r WindowFrame) string {
	return fmt.Sprintf("%s×%s at %s,%s", fmtInt(r.Width), fmtInt(r.Height), fmtInt(r.X), fmtInt(r.Y))
}
