// Package animtrace counts what asks an idle window for frames (MYGO_ANIM_TRACE).
package animtrace

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// With MYGO_ANIM_TRACE set, every request for another frame (an animation
// frame, a repaint after a delay, an endless loop's tick, an Invalidate
// from outside the view) is counted by the app code that made it, and the
// counts are logged every MYGO_ANIM_TRACE seconds (5 when it is not a
// number): what keeps an idle window drawing. Unset, nothing is counted.
// (alma patch)
// On is whether frame requests are counted.
func On() bool { return animTraceEvery != 0 }

var animTraceEvery = animTraceSetting(os.Getenv("MYGO_ANIM_TRACE"))

func animTraceSetting(v string) time.Duration {
	if v == "" {
		return 0
	}
	var s float64
	if _, err := fmt.Sscan(v, &s); err != nil || s <= 0 {
		s = 5
	}
	return time.Duration(s * float64(time.Second))
}

var animTrace struct {
	sync.Mutex
	counts map[string]int
	since  time.Time
}

// skipFrame: frames of mygo itself, and the app's own hops to the main
// thread, are passed over to name the code that asked.
func skipFrame(fn string) bool {
	return strings.Contains(fn, "github.com/egoist/mygo") ||
		strings.HasSuffix(fn, ").update") || strings.HasSuffix(fn, ").updateMainOnly")
}

// Ask counts a request of kind by its first caller outside mygo.
func Ask(kind string) {
	if animTraceEvery == 0 {
		return
	}
	Count(kind + " " + where(3))
}

// Where names the first caller outside mygo, as Ask counts requests by;
// "" while requests are not counted.
func Where() string {
	if animTraceEvery == 0 {
		return ""
	}
	return where(3)
}

func where(skip int) string {
	var pcs [24]uintptr
	n := runtime.Callers(skip, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	for {
		f, more := frames.Next()
		if !skipFrame(f.Function) {
			fn := f.Function
			if i := strings.LastIndex(fn, "/"); i >= 0 {
				fn = fn[i+1:]
			}
			return fmt.Sprintf("%s (%s:%d)", fn, shortFile(f.File), f.Line)
		}
		if !more {
			return "?"
		}
	}
}

// Count counts key, as Ask counts a request: a frame built, by what asked
// for it (the window's runFrame).
func Count(key string) {
	if animTraceEvery == 0 {
		return
	}
	now := time.Now()
	animTrace.Lock()
	defer animTrace.Unlock()
	if animTrace.counts == nil {
		animTrace.counts, animTrace.since = map[string]int{}, now
	}
	animTrace.counts[key]++
	if now.Sub(animTrace.since) < animTraceEvery {
		return
	}
	type kv struct {
		k string
		n int
	}
	var all []kv
	for k, n := range animTrace.counts {
		all = append(all, kv{k, n})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].n > all[j].n })
	var b strings.Builder
	fmt.Fprintf(&b, "mygo: frame requests over %.1fs:", now.Sub(animTrace.since).Seconds())
	for i, e := range all {
		if i == 20 {
			break
		}
		fmt.Fprintf(&b, "\n  %6d %s", e.n, e.k)
	}
	log.Print(b.String())
	animTrace.counts, animTrace.since = map[string]int{}, now
}

func shortFile(f string) string {
	if i := strings.LastIndex(f, "/"); i >= 0 {
		if j := strings.LastIndex(f[:i], "/"); j >= 0 {
			return f[j+1:]
		}
	}
	return f
}

// AskRate is Ask for a request of a frame rate.
func AskRate(kind string, fps float32) {
	if animTraceEvery != 0 {
		Ask(fmt.Sprintf("%s%.0f", kind, fps))
	}
}
