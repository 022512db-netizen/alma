package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A reply whose paragraph mixes inline code and bold keeps its runs on
// shared lines after the sidebar is collapsed. Inline code's padding is
// two inline objects, which Core Text sizes through run delegates; a
// paragraph's typesetter is kept to be broken again at a new width, and
// its delegates read their widths from memory the next text laid out let
// go of. Once that memory was reused, re-breaking the paragraph at the
// collapsed width read garbage widths: every pad stood on a line of its
// own, a grey bar between each run (X: @Tomyu_2034). ALMA_INLINE_SHOTS
// saves the window before and after.
func TestMsgInlineRunsShareLinesAfterSidebarCollapse(t *testing.T) {
	const reply = "After three epochs, training loss reached `1.6923` and **validation loss reached** `1.8179`, down from about `4.17` at the start, so the **best checkpoint** is `ckpt-3` and the run can stop here."
	dir := os.Getenv("ALMA_INLINE_SHOTS")
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a, _ := liveApp()
			t.Cleanup(a.Close)
			a.settingsTree = map[string]any{"general": map[string]any{"theme": mode}}
			a.themeSetting = mode
			a.handleEvent(ev("message_added", mustMsg("u1", "user", "How did the training go?", 0)))
			a.handleEvent(ev("message_added", mustMsg("a1", "assistant", reply, 1)))
			a.handleEvent(ev("generation_completed", map[string]any{"threadId": "t1"}))
			tt := ui.NewTester(a.View, 1100, 700)
			tt.SetScale(2)
			tt.SetDark(mode == "dark")
			settle := func() {
				for range 30 {
					tt.Advance(30 * time.Millisecond)
					tt.Frame()
				}
			}
			save := func(name string) {
				if dir == "" {
					return
				}
				var buf bytes.Buffer
				if err := png.Encode(&buf, tt.Image()); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "inline-runs-"+mode+"-"+name+".png"), buf.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			para := func() (ui.Rect, string) {
				for _, s := range tt.Texts() {
					if strings.Contains(s, "validation loss reached") && strings.Contains(s, "training loss") {
						r, _ := tt.Find(s)
						return r, s
					}
				}
				t.Fatalf("the reply's paragraph is not shown: %q", tt.Texts())
				return ui.Rect{}, ""
			}
			settle()
			before, _ := para()
			save("open")

			// Another text with inline objects is laid out, the memory the
			// first one's delegates pointed at is collected and reused.
			th := markdown.Theme{}
			msgProseTheme(&th, theme.Light())
			other := ui.NewTester(func(c *ui.Context) {
				markdown.View(c, "Another `paragraph` with `code` in it, laid out after the reply.", &markdown.Options{Theme: &th})
			}, 600, 200)
			other.Frame()
			keep := reuseFreedMetrics()

			tt.Move(700, 400)
			tt.Key(ui.Cmd, ui.KeyB)
			settle()
			runtime.KeepAlive(keep)
			after, text := para()
			save("collapsed")
			if after.W <= before.W {
				t.Fatalf("the sidebar did not collapse: the paragraph was %v wide, now %v", before.W, after.W)
			}
			// Wider, the paragraph takes no more lines than it did; with
			// a line per run it took a dozen.
			if after.H > before.H+1 {
				t.Fatalf("collapsed, the paragraph is %v tall at %v wide, was %v at %v: its runs broke onto lines of their own\n%q", after.H, after.W, before.H, before.W, text)
			}
		})
	}
}

// reuseFreedMetrics collects what is garbage and fills the freed memory of
// the sizes run delegates' metrics have with widths no line fits, as later
// allocations would with whatever they hold.
func reuseFreedMetrics() [][][3]float64 {
	runtime.GC()
	runtime.GC()
	var keep [][][3]float64
	for n := 1; n <= 40; n++ {
		for range 256 {
			m := make([][3]float64, n)
			for i := range m {
				m[i] = [3]float64{1e5, 1e5, 1e5}
			}
			keep = append(keep, m)
		}
	}
	return keep
}
