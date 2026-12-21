package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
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
		{"typelong", func(t *testing.T, measure func(*ui.Tester, func())) {
			// Typing at the end of a draft of ~5,000 characters over 80
			// lines, under a 120-message chat, a key every 60 ms.
			a := New()
			a.BenchLoad(60)
			a.BenchEndStream()
			a.defaultModel = "p:m"
			long := frLongDraft()
			a.draft[a.current] = long
			tt := newTester(a)
			click(t, tt, "Type a message...")
			tt.Key(ui.Cmd, ui.KeyEnd)
			tt.Key(ui.Cmd, ui.KeyDown)
			tt.Advance(time.Second)
			text := "Could you look at the frame times again and tell me what changed since yesterday? "
			measure(tt, func() {
				for i := 0; i < 240; i++ {
					tt.Type(string(text[i%len(text)]))
					tt.Advance(60 * time.Millisecond)
				}
			})
			if d := a.draft[a.current]; len(d) < len(long)+200 {
				t.Errorf("typed draft is %d bytes, want %d", len(d), len(long)+240)
			}
		}},
		{"typeslash", func(t *testing.T, measure func(*ui.Tester, func())) {
			// The slash menu open while its query is typed and erased, a
			// key every 60 ms, under a 120-message chat.
			a := New()
			a.BenchLoad(60)
			a.BenchEndStream()
			a.defaultModel = "p:m"
			tt := newTester(a)
			click(t, tt, "Type a message...")
			tt.Advance(time.Second)
			tt.Type("/")
			tt.Advance(400 * time.Millisecond)
			if sl := a.cmp.slash; sl == nil || !sl.match {
				t.Fatalf("/ opened no slash menu: %q", tt.Texts())
			}
			if os.Getenv("FR_TEXTS") != "" {
				t.Logf("after /: %q", tt.Texts())
			}
			measure(tt, func() {
				for r := 0; r < 20; r++ {
					for _, ch := range "comp" {
						tt.Type(string(ch))
						tt.Advance(60 * time.Millisecond)
					}
					for k := 0; k < 4; k++ {
						tt.Key(0, ui.KeyBackspace)
						tt.Advance(60 * time.Millisecond)
					}
				}
			})
		}},
		{"typeat", func(t *testing.T, measure func(*ui.Tester, func())) {
			// The @ mention menu open while its query is typed and erased,
			// a key every 60 ms, under a 120-message chat.
			a := New()
			a.BenchLoad(60)
			a.BenchEndStream()
			a.defaultModel = "p:m"
			tt := newTester(a)
			click(t, tt, "Type a message...")
			tt.Advance(time.Second)
			tt.Type("@")
			tt.Advance(400 * time.Millisecond)
			if os.Getenv("FR_TEXTS") != "" {
				t.Logf("after @: %q", tt.Texts())
			}
			measure(tt, func() {
				for r := 0; r < 20; r++ {
					for _, ch := range "plan" {
						tt.Type(string(ch))
						tt.Advance(60 * time.Millisecond)
					}
					for k := 0; k < 4; k++ {
						tt.Key(0, ui.KeyBackspace)
						tt.Advance(60 * time.Millisecond)
					}
				}
			})
		}},
		{"ime", func(t *testing.T, measure func(*ui.Tester, func())) {
			// Pinyin composed a letter every 60 ms and committed as two
			// characters, 24 words, at the end of a ~5,000 character
			// draft under a 120-message chat.
			a := New()
			a.BenchLoad(60)
			a.BenchEndStream()
			a.defaultModel = "p:m"
			a.draft[a.current] = frLongDraft()
			tt := newTester(a)
			click(t, tt, "Type a message...")
			tt.Key(ui.Cmd, ui.KeyEnd)
			tt.Key(ui.Cmd, ui.KeyDown)
			tt.Advance(time.Second)
			measure(tt, func() {
				for w := 0; w < 24; w++ {
					py := "nihao"
					for k := 1; k <= len(py); k++ {
						tt.Compose(py[:k], k)
						tt.Advance(60 * time.Millisecond)
					}
					tt.Compose("", 0)
					tt.Type("你好")
					tt.Advance(60 * time.Millisecond)
				}
			})
			if d := a.draft[a.current]; !strings.HasSuffix(d, "你好") {
				t.Errorf("composed draft ends %q", d[max(0, len(d)-20):])
			}
		}},
		{"richscroll", func(t *testing.T, measure func(*ui.Tester, func())) {
			// A touchpad scrolling a chat of 40 rich turns (tool calls,
			// edits' diffs, code in four languages, tables, math, images
			// and long Markdown) up from its end, meeting rows for the
			// first time, and back down, one move a refresh.
			a, snaps := frRichApp(40)
			tlOpen(a, snaps, "t0")
			tt := newTester(a)
			measure(tt, func() {
				for i := 0; i < 1600; i++ {
					dy := float32(-60)
					if i >= 800 {
						dy = 60
					}
					tt.Scroll(900, 450, 0, dy)
					tt.Advance(frame)
				}
			})
		}},
		{"richresize", func(t *testing.T, measure func(*ui.Tester, func())) {
			// The window's edge dragged from 1440 to 900 wide and back over
			// the rich chat, a step each refresh.
			a, snaps := frRichApp(40)
			tlOpen(a, snaps, "t0")
			tt := newTester(a)
			measure(tt, func() {
				for r := 0; r < 4; r++ {
					for i := 0; i <= 120; i++ {
						w := 1440 - 540*i/120
						if r%2 == 1 {
							w = 900 + 540*i/120
						}
						tt.SetSize(w, 900)
						tt.Advance(frame)
					}
				}
			})
		}},
		{"hoverside", func(t *testing.T, measure func(*ui.Tester, func())) {
			// The pointer moving down the sidebar's chats and back up, a
			// point and a half a refresh, as a hand looks along the list.
			a, snaps := tlApp(42, 5)
			tlOpen(a, snaps, "t0")
			tt := newTester(a)
			measure(tt, func() {
				for i := 0; i < 960; i++ {
					y := float32(120 + (i%480)*3/2)
					if (i/480)%2 == 1 {
						y = float32(840 - (i%480)*3/2)
					}
					tt.Move(140, y)
					tt.Advance(frame)
				}
			})
		}},
		{"hovermsgs", func(t *testing.T, measure func(*ui.Tester, func())) {
			// The pointer moving down the messages of the rich chat and
			// back up, a point and a half a refresh.
			a, snaps := frRichApp(40)
			tlOpen(a, snaps, "t0")
			tt := newTester(a)
			measure(tt, func() {
				for i := 0; i < 960; i++ {
					y := float32(60 + (i%480)*3/2)
					if (i/480)%2 == 1 {
						y = float32(780 - (i%480)*3/2)
					}
					tt.Move(860, y)
					tt.Advance(frame)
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

// frLongDraft is a draft of ~5,000 characters over 80 lines.
func frLongDraft() string {
	var b strings.Builder
	for i := 0; b.Len() < 5000; i++ {
		fmt.Fprintf(&b, "Line %d of the draft, with a few words that read like a message.\n", i)
	}
	return b.String()
}

// frRichApp is a window with one chat of turns rich turns: each a
// question, then reasoning, tool calls (reads, a build's output, an
// edit's diff) and a long Markdown answer with code in four languages, a
// table, display and inline math, a quote and an image (one of eight).
func frRichApp(turns int) (*App, map[string]*api.ThreadWithMessages) {
	tools := tlTools
	tlTools = 4
	a, snaps := tlApp(1, turns)
	tlTools = tools
	imgs := make([]string, 8)
	for k := range imgs {
		m := image.NewRGBA(image.Rect(0, 0, 640, 360))
		for y := 0; y < 360; y++ {
			for x := 0; x < 640; x++ {
				m.Set(x, y, color.RGBA{uint8(x * (k + 1)), uint8(y * 2), uint8(40 * k), 255})
			}
		}
		var buf bytes.Buffer
		png.Encode(&buf, m)
		imgs[k] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	}
	s := snaps["t0"]
	n := 0
	for i := range s.Messages {
		m := &s.Messages[i].Message
		if m.Role != "assistant" {
			continue
		}
		last := &m.Parts[len(m.Parts)-1]
		last.Text += frRichMarkdown(n, imgs[n%len(imgs)])
		// As a fetch brings it: the part keeps its raw JSON.
		b, _ := json.Marshal(last)
		var p api.Part
		_ = json.Unmarshal(b, &p)
		*last = p
		n++
	}
	return a, snaps
}

// frRichMarkdown is a long answer: prose with inline math, a quote,
// nested lists, display math, Python, TypeScript and JSON code, a table
// and an image.
func frRichMarkdown(i int, img string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n\n### Details %d\n\n", i)
	for k := 0; k < 3; k++ {
		fmt.Fprintf(&b, "Paragraph %d of turn %d explains **what changed** and *why*, with `code` and a [link](https://example.com/%d/%d); the energy is $E = mc^2$ and the sum is $\\sum_{k=1}^{n} k = \\frac{n(n+1)}{2}$, so the column wraps it over several lines as a long answer does.\n\n", k, i, i, k)
	}
	b.WriteString("> A quoted note that runs on for a while so that it wraps across the column of the chat.\n\n")
	b.WriteString("- one\n  - nested *two*\n    - deeper `three`\n- four\n\n")
	b.WriteString("$$\n\\int_0^\\infty e^{-x^2}\\,dx = \\frac{\\sqrt{\\pi}}{2}\n$$\n\n")
	b.WriteString("```python\n")
	for k := 0; k < 20; k++ {
		fmt.Fprintf(&b, "def step_%d(items: list[int]) -> int:\n    return sum(x * %d for x in items if x %% 2 == 0)  # step %d\n", k, k, k)
	}
	b.WriteString("```\n\n```typescript\n")
	for k := 0; k < 20; k++ {
		fmt.Fprintf(&b, "export async function load%d(id: string): Promise<Item[]> { const r = await fetch(`/api/items/${id}?page=%d`); return (await r.json()) as Item[]; }\n", k, k)
	}
	b.WriteString("```\n\n```json\n{\n")
	for k := 0; k < 15; k++ {
		fmt.Fprintf(&b, "  \"key%d\": {\"enabled\": true, \"count\": %d, \"name\": \"item %d\"},\n", k, k*7, k)
	}
	b.WriteString("  \"end\": null\n}\n```\n\n")
	b.WriteString("| Name | Kind | Size | Owner | Updated |\n|---|---|---:|---|---|\n")
	for k := 0; k < 10; k++ {
		fmt.Fprintf(&b, "| item-%d | file | %d KB | team-%d | 2026-12-%02d |\n", k, 10*k+3, k%4, 1+k%28)
	}
	fmt.Fprintf(&b, "\n![chart %d](%s)\n\nAnd a closing paragraph.", i, img)
	return b.String()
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

// frTypingTester is a 120-message chat with draft in its focused
// composer, the caret at its end.
func frTypingTester(b *testing.B, draft string) (*App, *ui.Tester) {
	a := New()
	a.BenchLoad(60)
	a.BenchEndStream()
	a.defaultModel = "p:m"
	a.draft[a.current] = draft
	tt := frBenchTester(a)
	r, ok := tt.Find("Type a message...")
	if !ok {
		b.Fatal("no composer")
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Key(ui.Cmd, ui.KeyEnd)
	tt.Key(ui.Cmd, ui.KeyDown)
	tt.Advance(time.Second)
	return a, tt
}

// BenchmarkTypeKey is a key typed into the composer under a 120-message
// chat and the frame it draws: Empty starts from an empty draft, Long
// from ~5,000 characters over 80 lines. Every 64 keys the typed text is
// erased again, so the draft keeps its size.
func BenchmarkTypeKey(b *testing.B) {
	for _, bc := range []struct{ name, draft string }{{"Empty", ""}, {"Long", frLongDraft()}} {
		b.Run(bc.name, func(b *testing.B) {
			_, tt := frTypingTester(b, bc.draft)
			text := "Could you look at the frame times again and tell me what changed since yesterday? "
			i := 0
			b.ReportAllocs()
			defer frCPU(b)()
			for b.Loop() {
				if i%64 == 63 {
					for k := 0; k < 63; k++ {
						tt.Key(0, ui.KeyBackspace)
					}
				} else {
					tt.Type(string(text[i%len(text)]))
				}
				i++
				tt.Advance(time.Second / 120)
			}
		})
	}
}

// BenchmarkRichScrollFrame is a touchpad's move through a chat of 40 rich
// turns (frRichApp) and the frame it draws, up the chat and back down
// every 400 moves.
func BenchmarkRichScrollFrame(b *testing.B) {
	a, snaps := frRichApp(40)
	tlOpen(a, snaps, "t0")
	tt := frBenchTester(a)
	i := 0
	b.ReportAllocs()
	defer frCPU(b)()
	for b.Loop() {
		dy := float32(-60)
		if (i/400)%2 == 1 {
			dy = 60
		}
		i++
		tt.Scroll(900, 450, 0, dy)
		tt.Advance(time.Second / 120)
	}
}

// BenchmarkRichResizeFrame is a step of the window's edge over the rich
// chat (frRichApp), between 900 and 1440 wide, and the frames it draws.
func BenchmarkRichResizeFrame(b *testing.B) {
	a, snaps := frRichApp(40)
	tlOpen(a, snaps, "t0")
	tt := frBenchTester(a)
	i := 0
	b.ReportAllocs()
	defer frCPU(b)()
	for b.Loop() {
		k := i % 240
		w := 1440 - 540*k/120
		if k >= 120 {
			w = 900 + 540*(k-120)/120
		}
		i++
		tt.SetSize(w, 900)
		tt.Advance(time.Second / 120)
	}
}

// BenchmarkHoverFrame is the pointer's move a point and a half along a
// list and the frame it draws: Sidebar down 42 chats, Messages down the
// rich chat (frRichApp).
func BenchmarkHoverFrame(b *testing.B) {
	for _, bc := range []struct {
		name string
		x    float32
		app  func() *App
	}{
		{"Sidebar", 140, func() *App { a, s := tlApp(42, 5); tlOpen(a, s, "t0"); return a }},
		{"Messages", 860, func() *App { a, s := frRichApp(40); tlOpen(a, s, "t0"); return a }},
	} {
		b.Run(bc.name, func(b *testing.B) {
			tt := frBenchTester(bc.app())
			i := 0
			b.ReportAllocs()
			defer frCPU(b)()
			for b.Loop() {
				k := i % 960
				y := float32(100 + k*3/2)
				if k >= 480 {
					y = float32(820 - (k-480)*3/2)
				}
				i++
				tt.Move(bc.x, y)
				tt.Advance(time.Second / 120)
			}
		})
	}
}

// frCPU reports the process's CPU time a loop of b took, GC included, as
// cpu-ns/op when the func it returns is called after the loop: on a host
// other jobs load, the CPU a frame takes varies far less than its time.
func frCPU(b *testing.B) func() {
	cpu0, _ := perfRusage()
	return func() {
		cpu1, _ := perfRusage()
		b.ReportMetric(float64(cpu1-cpu0)/float64(b.N), "cpu-ns/op")
	}
}
