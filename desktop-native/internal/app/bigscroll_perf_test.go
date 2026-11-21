package app

import (
	"os"
	"runtime"
	"runtime/pprof"
	"sort"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestBigThreadScroll scrolls Sloan's chat (icSloanThread) top to bottom
// and back a few times, frame by frame as a trackpad does, and reports
// the frame cost and the live heap after each pass: a heap that climbs
// pass over pass is state the chat keeps for rows it no longer shows.
func TestBigThreadScroll(t *testing.T) {
	if os.Getenv("MYGO_PERF") == "" {
		t.Skip("MYGO_PERF not set")
	}
	for _, mode := range []string{"plain", "rails"} {
		if k := os.Getenv("TL_MODE"); k != "" && k != mode {
			continue
		}
		a, _ := tlApp(1, 0)
		snaps := map[string]*api.ThreadWithMessages{"t0": icSloanThread("t0", false)}
		snaps["t0"].Thread = a.threads[0]
		tt := ui.NewTester(func(c *ui.Context) { a.View(c) }, 1440, 900)
		tt.SetRefreshRate(120)
		tlOpen(a, snaps, "t0")
		tt.Frame()
		if mode == "rails" {
			for _, st := range a.msgState().segs {
				st.timeline = true
			}
		}
		tt.Advance(time.Second)
		heap := func() uint64 {
			runtime.GC()
			runtime.GC()
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			return ms.HeapAlloc >> 20
		}
		t.Logf("%-5s open: heap %d MB", mode, heap())
		if p := os.Getenv("TL_PROF"); p != "" {
			f, _ := os.Create(p + "." + mode)
			pprof.StartCPUProfile(f)
			defer pprof.StopCPUProfile()
		}
		passes := 6
		for pass := 0; pass < passes; pass++ {
			dy := float32(120)
			if pass%2 == 1 {
				dy = -120
			}
			var ft []time.Duration
			var ru0, ru1 syscall.Rusage
			syscall.Getrusage(syscall.RUSAGE_SELF, &ru0)
			for i := 0; i < 900; i++ {
				tt.Wheel(700, 450, 0, dy)
				s := time.Now()
				tt.Frame()
				ft = append(ft, time.Since(s))
				tt.Advance(8 * time.Millisecond)
			}
			syscall.Getrusage(syscall.RUSAGE_SELF, &ru1)
			// 900 frames are 7.5 s of scrolling at 120 Hz: the share of a
			// core that CPU time would take.
			cpu := time.Duration(ru1.Utime.Nano()+ru1.Stime.Nano()-ru0.Utime.Nano()-ru0.Stime.Nano()) * 100 / (7500 * time.Millisecond)
			sort.Slice(ft, func(i, j int) bool { return ft[i] < ft[j] })
			t.Logf("%-5s pass %d: cpu@120Hz %d%% maxrss %d MB; frame p50 %v p90 %v max %v; heap %d MB", mode, pass, int(cpu), ru1.Maxrss>>20,
				ft[len(ft)/2].Round(10*time.Microsecond), ft[len(ft)*9/10].Round(10*time.Microsecond), ft[len(ft)-1].Round(time.Microsecond), heap())
		}
		if p := os.Getenv("TL_HEAP"); p != "" {
			runtime.GC()
			f, _ := os.Create(p + "." + mode)
			pprof.WriteHeapProfile(f)
			f.Close()
		}
		rn, rb := icRawHeld()
		t.Logf("caches: raw=%d (%d KB) cull=%d", rn, rb>>10, len(msgCullW[a]))
	}
}
