package app

import (
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime/pprof"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestInteractionFrames times the frames of what people do in a window,
// at 120 Hz: a reply streaming in a long chat, scrolling it, switching
// chats in the sidebar, typing in the composer, the model picker and the
// sidebar and dock opening and closing. Input waits for the display as a
// window's does (Tester.SetPaced) and frames are not drawn in memory
// (Tester.SetRendering), so each frame costs what a window's costs the
// CPU before the GPU draws it. Every frame is read from MYGO_FRAME_STATS'
// log: run it with MYGO_PERF=1 MYGO_FRAME_STATS=all. FR_CASE runs one
// scenario; FR_PROF=dir writes a CPU profile of each.
func TestInteractionFrames(t *testing.T) {
	if os.Getenv("MYGO_PERF") == "" || os.Getenv("MYGO_FRAME_STATS") != "all" {
		t.Skip("MYGO_PERF=1 MYGO_FRAME_STATS=all not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	fl := &frLog{}
	log.SetOutput(fl)
	defer log.SetOutput(os.Stderr)

	const hz = 120
	const frame = time.Second / hz
	newTester := func(a *App) *ui.Tester {
		tt := ui.NewTester(a.View, 1440, 900)
		tt.SetRefreshRate(hz)
		tt.SetRendering(false)
		tt.Frame()
		tt.Advance(time.Second)
		tt.SetPaced(os.Getenv("FR_UNPACED") == "")
		return tt
	}
	// click presses and lets go of what shows s a refresh later, as a
	// hand does, on a paced Tester.
	click := func(t *testing.T, tt *ui.Tester, s string) {
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("no %q in %q", s, tt.Texts())
		}
		x, y := r.X+r.W/2, r.Y+r.H/2
		tt.Move(x, y)
		tt.Advance(frame)
		tt.Press(x, y)
		tt.Advance(frame)
		tt.Release(x, y)
		tt.Advance(frame)
	}
	for _, sc := range []struct {
		name string
		run  func(t *testing.T, measure func(*ui.Tester, func()))
	}{
		{"stream", func(t *testing.T, measure func(*ui.Tester, func())) {
			// A reply streaming into a 120-message chat, a few words every
			// 30 ms, as a model's chunks come.
			a := New()
			a.BenchLoad(60)
			tt := newTester(a)
			words := BenchWords()
			measure(tt, func() {
				for i := 0; i < 160; i++ {
					w := 2 * i
					a.BenchStream(i+1, words[w%len(words)]+words[(w+1)%len(words)])
					tt.Invalidate()
					tt.Advance(30 * time.Millisecond)
				}
			})
		}},
		{"scroll", func(t *testing.T, measure func(*ui.Tester, func())) {
			// A touchpad scrolling a 120-message chat, one move a refresh,
			// up through it and back down.
			a := New()
			a.BenchLoad(60)
			a.BenchEndStream()
			tt := newTester(a)
			measure(tt, func() {
				for i := 0; i < 1200; i++ {
					dy := float32(-40)
					if (i/300)%2 == 1 {
						dy = 40
					}
					tt.Scroll(900, 450, 0, dy)
					tt.Advance(frame)
				}
			})
		}},
		{"switch", func(t *testing.T, measure func(*ui.Tester, func())) {
			// Clicking through 42 chats of 10 messages in the sidebar, a
			// chat every 400 ms; the fetch's answer lands at once.
			a, snaps := tlApp(42, 5)
			tlOpen(a, snaps, "t0")
			tt := newTester(a)
			measure(tt, func() {
				for s := 1; s <= 24; s++ {
					tlOpen(a, snaps, fmt.Sprintf("t%d", s%42))
					tt.Invalidate()
					tt.Advance(400 * time.Millisecond)
				}
			})
		}},
		{"type", func(t *testing.T, measure func(*ui.Tester, func())) {
			// Typing into the composer under a 120-message chat, a key
			// every 60 ms.
			a := New()
			a.BenchLoad(60)
			a.BenchEndStream()
			a.defaultModel = "p:m"
			tt := newTester(a)
			click(t, tt, "Type a message...")
			tt.Advance(time.Second)
			text := "Could you look at the frame times again and tell me what changed since yesterday? "
			measure(tt, func() {
				for i := 0; i < 240; i++ {
					tt.Type(string(text[i%len(text)]))
					tt.Advance(60 * time.Millisecond)
				}
			})
			if d := a.draft[a.current]; len(d) < 200 {
				t.Errorf("typed draft is %d bytes, want 240 (%q %v)", len(d), a.current, a.draft)
			}
		}},
		{"picker", func(t *testing.T, measure func(*ui.Tester, func())) {
			// The model picker of 53 models in 3 providers opening and
			// closing over a 120-message chat.
			a := cmpRouterApp(t)
			a.BenchLoad(60)
			a.BenchEndStream()
			a.defaultModel = "km:kimi-k2"
			tt := newTester(a)
			toggle := func() {
				if a.cmp.modelOpen {
					tt.Key(0, ui.KeyEscape)
				} else {
					tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
				}
				tt.Advance(400 * time.Millisecond)
			}
			toggle()
			if !a.cmp.modelOpen || !tt.HasText("Kimi Plan") {
				t.Fatalf("the model picker did not open: %q", tt.Texts())
			}
			toggle()
			if a.cmp.modelOpen {
				t.Fatal("Escape left the model picker open")
			}
			measure(tt, func() {
				for i := 0; i < 16; i++ {
					toggle()
				}
			})
		}},
		{"panels", func(t *testing.T, measure func(*ui.Tester, func())) {
			// Cmd+B hiding and showing the sidebar, then the dock opening
			// and closing, over a 120-message chat.
			a := New()
			a.BenchLoad(60)
			a.BenchEndStream()
			tt := newTester(a)
			measure(tt, func() {
				for i := 0; i < 8; i++ {
					tt.Key(ui.Super, ui.KeyB)
					tt.Advance(500 * time.Millisecond)
				}
				for i := 0; i < 8; i++ {
					if i%2 == 0 {
						a.artOpen("")
					} else {
						a.artSetOpen(false)
					}
					tt.Invalidate()
					tt.Advance(500 * time.Millisecond)
				}
			})
		}},
		{"longswitch", func(t *testing.T, measure func(*ui.Tester, func())) {
			// Switching among 4 chats of 3,000 messages, each held as the
			// windowed tail a fetch brings (the last 300), every answer
			// with a 40-line code block and a 12-row table; a chat every
			// 600 ms, the fetch's answer landing at once the first time.
			a, snaps := frLongApp(4, ltTail/2, 3000)
			tlOpen(a, snaps, "t0")
			tt := newTester(a)
			measure(tt, func() {
				for s := 1; s <= 16; s++ {
					tlOpen(a, snaps, fmt.Sprintf("t%d", s%4))
					tt.Invalidate()
					tt.Advance(600 * time.Millisecond)
				}
			})
		}},
		{"sidebar", func(t *testing.T, measure func(*ui.Tester, func())) {
			// A touchpad scrolling a sidebar of 3,000 chats in 120
			// projects, one move a refresh, down it and back up.
			a, snaps := tlApp(3000, 1)
			tlOpen(a, snaps, "t0")
			tt := newTester(a)
			measure(tt, func() {
				for i := 0; i < 1200; i++ {
					dy := float32(-40)
					if (i/300)%2 == 1 {
						dy = 40
					}
					tt.Scroll(120, 450, 0, dy)
					tt.Advance(frame)
				}
			})
		}},
		{"palette", func(t *testing.T, measure func(*ui.Tester, func())) {
			// The command palette (Cmd+K) opening over a 120-message chat
			// with 42 chats, a query typed into it a key every 60 ms, and
			// Escape closing it.
			a, snaps := tlApp(42, 1)
			tlOpen(a, snaps, "t0")
			tt := newTester(a)
			tt.Key(ui.Cmd, ui.KeyK)
			tt.Advance(400 * time.Millisecond)
			if !a.pal.open {
				t.Fatalf("Cmd+K opened no palette: %q", tt.Texts())
			}
			tt.Key(0, ui.KeyEscape)
			tt.Advance(400 * time.Millisecond)
			measure(tt, func() {
				for i := 0; i < 8; i++ {
					tt.Key(ui.Cmd, ui.KeyK)
					tt.Advance(400 * time.Millisecond)
					for _, r := range "chat 1" {
						tt.Type(string(r))
						tt.Advance(60 * time.Millisecond)
					}
					tt.Advance(400 * time.Millisecond)
					tt.Key(0, ui.KeyEscape)
					tt.Advance(400 * time.Millisecond)
				}
			})
		}},
		{"settings", func(t *testing.T, measure func(*ui.Tester, func())) {
			// The Settings window opening, then going through its pages,
			// a page every 400 ms; the server answers {} to everything.
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{}`)) }))
			defer srv.Close()
			a := New()
			a.client = api.NewClient(srv.URL)
			a.settingsTree = map[string]any{"general": map[string]any{"theme": "light"}}
			open := func() *ui.Tester {
				a.showSettings("general", "")
				st := ui.NewTester(a.SettingsView, 980, 740)
				st.SetRefreshRate(hz)
				st.SetRendering(false)
				st.SetPaced(os.Getenv("FR_UNPACED") == "")
				return st
			}
			tt := open()
			tt.Advance(time.Second)
			tabs := []string{"general", "chat", "ui", "whisper", "workspace", "network", "data", "about"}
			measure(tt, func() {
				for i := 0; i < 4; i++ {
					st := open() // a window opened anew: its first frames
					st.Advance(400 * time.Millisecond)
					for _, tab := range tabs {
						a.sw.tab = tab
						st.Invalidate()
						st.Advance(400 * time.Millisecond)
					}
					tt.Advance(time.Duration(len(tabs)+1) * 400 * time.Millisecond)
				}
			})
		}},
		{"resize", func(t *testing.T, measure func(*ui.Tester, func())) {
			// The window's edge dragged from 1440 to 900 wide and back over
			// a 120-message chat, a step each refresh.
			a := New()
			a.BenchLoad(60)
			a.BenchEndStream()
			tt := newTester(a)
			measure(tt, func() {
				for r := 0; r < 4; r++ {
					for i := 0; i <= 120; i++ {
						w := 1440 - 540*i/120
						if r%2 == 1 {
							w = 900 + 540*i/120
						}
						tt.SetSize(w, 900-100*i/120*(1-r%2)-100*(120-i)/120*(r%2))
						tt.Advance(frame)
					}
				}
			})
		}},
	} {
		if k := os.Getenv("FR_CASE"); k != "" && k != sc.name {
			continue
		}
		t.Run(sc.name, func(t *testing.T) {
			sc.run(t, func(tt *ui.Tester, fn func()) {
				if dir := os.Getenv("FR_PROF"); dir != "" {
					f, err := os.Create(filepath.Join(dir, sc.name+".pprof"))
					if err == nil {
						pprof.StartCPUProfile(f)
						defer func() { pprof.StopCPUProfile(); f.Close() }()
					}
				}
				fl.take()
				cpu0, _ := perfRusage()
				t0 := tt.Now()
				fn()
				wall := tt.Now().Sub(t0)
				cpu1, _ := perfRusage()
				fs := fl.take()
				t.Logf("%s", frReport(sc.name, fs, cpu1-cpu0, wall))
			})
		})
	}
}

var frLine = regexp.MustCompile(`mygo: frame (\d+) took ([\d.]+) ms: build ([\d.]+)(.*?), layout ([\d.]+), paint ([\d.]+), present ([\d.]+).*?about (\d+) allocations, ([\d.]+) KB.*?; (no GC|GC: ([\d.]+) cycles)`)

type frFrame struct {
	total, build, layout, paint, present float64
	allocs, kb                           float64
	gc                                   bool
	repaint                              bool
}

// frLog collects the frames MYGO_FRAME_STATS logs.
type frLog struct {
	mu     sync.Mutex
	frames []frFrame
}

func (l *frLog) Write(p []byte) (int, error) {
	for _, line := range strings.Split(string(p), "\n") {
		m := frLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		v := func(i int) float64 { x, _ := strconv.ParseFloat(m[i], 64); return x }
		if slow, err := strconv.ParseFloat(os.Getenv("FR_SLOW"), 64); err == nil && v(2)-v(7) > slow {
			fmt.Fprintln(os.Stderr, "SLOW", line)
		}
		l.mu.Lock()
		l.frames = append(l.frames, frFrame{total: v(2), build: v(3), layout: v(5), paint: v(6), present: v(7), allocs: v(8), kb: v(9),
			gc: m[10] != "no GC", repaint: strings.Contains(m[4], "painted again")})
		l.mu.Unlock()
	}
	return len(p), nil
}

func (l *frLog) take() []frFrame {
	l.mu.Lock()
	defer l.mu.Unlock()
	f := l.frames
	l.frames = nil
	return f
}

// frReport sums up frames: the distribution of what each cost the CPU
// before presenting (build, layout, paint), how many went over a 120 Hz
// and a 60 Hz refresh, and the process's CPU time a frame.
func frReport(name string, fs []frFrame, cpu, wall time.Duration) string {
	if len(fs) == 0 {
		return name + ": no frames"
	}
	ms := make([]float64, len(fs))
	var over8, over16, gcs, repaints int
	var allocs, kb, build, layout, paint float64
	for i, f := range fs {
		ms[i] = f.total - f.present
		if ms[i] > 8.33 {
			over8++
		}
		if ms[i] > 16.67 {
			over16++
		}
		if f.gc {
			gcs++
		}
		if f.repaint {
			repaints++
		}
		allocs += f.allocs
		kb += f.kb
		build += f.build
		layout += f.layout
		paint += f.paint
	}
	sort.Float64s(ms)
	pct := func(p float64) float64 { return ms[int(float64(len(ms)-1)*p)] }
	n := float64(len(fs))
	return fmt.Sprintf("%-7s frames %4d (%5.1f/s, %d repaints) frame ms p50 %.1f p95 %.1f p99 %.1f max %.1f; >8.3ms %d, >16.7ms %d; avg build %.2f layout %.2f paint %.2f; cpu %.2f ms/frame (%.0f ms over %.1f s); %.0f allocs %.0f KB/frame, %d GCs",
		name, len(fs), n/(wall.Seconds()), repaints, pct(.5), pct(.95), pct(.99), ms[len(ms)-1], over8, over16,
		build/n, layout/n, paint/n, float64(cpu.Microseconds())/1000/n, float64(cpu.Milliseconds()), wall.Seconds(), allocs/n, kb/n, gcs)
}

// frBenchTester is the Tester of the frame benchmarks: a 1440×900 window
// at 120 Hz, input waiting for the display, frames not drawn in memory.
func frBenchTester(a *App) *ui.Tester {
	tt := ui.NewTester(a.View, 1440, 900)
	tt.SetRefreshRate(120)
	tt.SetRendering(false)
	tt.Frame()
	tt.Advance(time.Second)
	tt.SetPaced(true)
	return tt
}

// BenchmarkWindowFrame is a frame of the whole window built anew over a
// 120-message chat, with nothing in it changed: what every frame of an
// interaction pays at least.
func BenchmarkWindowFrame(b *testing.B) {
	a := New()
	a.BenchLoad(60)
	a.BenchEndStream()
	tt := frBenchTester(a)
	b.ReportAllocs()
	for b.Loop() {
		tt.Invalidate()
		tt.Advance(time.Second / 120)
	}
}

// BenchmarkScrollFrame is a touchpad's move through a 120-message chat
// and the frame it draws, up the chat and back down every 300.
func BenchmarkScrollFrame(b *testing.B) {
	a := New()
	a.BenchLoad(60)
	a.BenchEndStream()
	tt := frBenchTester(a)
	i := 0
	b.ReportAllocs()
	for b.Loop() {
		dy := float32(-40)
		if (i/300)%2 == 1 {
			dy = 40
		}
		i++
		tt.Scroll(900, 450, 0, dy)
		tt.Advance(time.Second / 120)
	}
}

// BenchmarkStreamFrameCPU is a reply's delta of two words at the end of a
// 120-message chat and the frame it draws, not drawn in memory (unlike
// BenchmarkStreamFrame). The reply grows with b.N: compare runs of the
// same -benchtime=Nx.
func BenchmarkStreamFrameCPU(b *testing.B) {
	a := New()
	a.BenchLoad(60)
	tt := frBenchTester(a)
	words := BenchWords()
	i := 0
	b.ReportAllocs()
	for b.Loop() {
		i++
		w := 2 * i
		a.BenchStream(i, words[w%len(words)]+words[(w+1)%len(words)])
		tt.Invalidate()
		tt.Advance(time.Second / 120)
	}
}

// frLongApp is tlApp with chats of total messages, each held as the
// windowed tail of turns turns a fetch brings, every answer ending in a
// 40-line code block and a 12-row table.
func frLongApp(nThreads, turns, total int) (*App, map[string]*api.ThreadWithMessages) {
	a, snaps := tlApp(nThreads, turns)
	var code strings.Builder
	code.WriteString("```go\n")
	for k := 0; k < 40; k++ {
		fmt.Fprintf(&code, "\tif err := step%d(ctx, cfg.Items[%d]); err != nil { return fmt.Errorf(\"step %d: %%w\", err) }\n", k, k, k)
	}
	code.WriteString("```\n")
	var table strings.Builder
	table.WriteString("| Name | Kind | Size | Owner | Updated |\n|---|---|---|---|---|\n")
	for k := 0; k < 12; k++ {
		fmt.Fprintf(&table, "| item-%d | file | %d KB | team-%d | 2026-12-%02d |\n", k, 10*k+3, k%4, 1+k%28)
	}
	for _, s := range snaps {
		for i := range s.Messages {
			m := &s.Messages[i].Message
			if m.Role != "assistant" {
				continue
			}
			last := &m.Parts[len(m.Parts)-1]
			last.Text += "\n" + code.String() + "\n" + table.String()
		}
		off := total - len(s.Messages)
		s.MessagesOffset = &off
	}
	return a, snaps
}
