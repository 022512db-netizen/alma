//go:build e2e

package app

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EGwLive shoots the Live Coding window in its states, light and
// dark: the initial (engine not yet initialized), ready, playing with
// the console and active-pattern highlights, an error, a BPM change, a
// tooltip and the help dialog. The engine (a web view) is not started
// headless; the states are set as the engine worker would set them.
func TestE2EGwLive(t *testing.T) {
	a := New()
	defer a.Close()
	tt := ui.NewTester(a.GwlView, 900, 700)
	tt.SetScale(2)
	s := a.gwlS()
	s.ensureEditor()
	code := gwlDefaultCode
	i := strings.Index(code, "bd sd hh sd")
	key := strconv.Itoa(i) + ":" + strconv.Itoa(i+2) + "," + strconv.Itoa(i+6) + ":" + strconv.Itoa(i+8)

	reset := func() {
		s.playing, s.ready, s.loading, s.err, s.bpm = false, false, false, "", 120
		s.mini, s.miniCode, s.activeKey = nil, "", ""
		s.help = false
		s.setCode(gwlDefaultCode)
	}
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		sh := func(name string) { shot(t, tt, "gwlive-"+scheme+"-"+name) }
		settle := func() { tt.Frame(); tt.Advance(600 * time.Millisecond) }

		reset()
		tt.Move(450, 300)
		settle()
		sh("1-initial")

		s.ready = true
		settle()
		sh("2-ready")

		s.playing = true
		s.mini, s.miniCode, s.activeKey = [][2]int{{i, i + 2}, {i + 3, i + 5}, {i + 6, i + 8}, {i + 9, i + 11}}, code, key
		settle()
		sh("3-playing")

		s.playing, s.activeKey = false, ""
		s.err = "SyntaxError: Unexpected token ')' at line 4"
		settle()
		sh("4-error")

		s.err = ""
		s.bpm = 145
		settle()
		sh("5-bpm")

		// The play button's tooltip (top-left of the transport row).
		tt.Move(13+32.5/2, 30.25+9.75+32.5/2)
		tt.Frame()
		tt.Advance(time.Second)
		sh("6-tip-play")
		// The share button's tooltip (bottom-right).
		tt.Move(900-13-40, 700-6.5-13)
		tt.Frame()
		tt.Advance(time.Second)
		sh("7-tip-share")
		tt.Move(450, 300)

		s.help = true
		settle()
		sh("8-help")
		tt.Scroll(450, 400, 0, 600)
		settle()
		sh("9-help-scrolled")
		s.help = false
		settle()

		// The editor (gwlive_lz_editor.go): brackets close as they are
		// typed, JavaScript completions, a long text scrolled.
		s.setCode("")
		tt.ClickAt(450, 30.25+52+12+11) // the first line
		tt.Frame()
		if !s.ed.Focused() {
			s.focusAt = tt.Now()
			settle()
		}
		t.Logf("editor focused: %v", s.ed.Focused())
		for _, r := range `sound("bd sd"` {
			tt.Type(string(r))
			tt.Frame()
		}
		settle()
		sh("10-autoclose")
		s.setCode("// x\n")
		s.ed.Select(5, 5)
		tt.Type("co")
		settle()
		sh("11-autocomplete")
		tt.Key(0, ui.KeyEscape)
		// Snippets, as CodeMirror's: the first field selected, typed
		// over, Tab to the next.
		s.setCode("")
		s.ed.Select(0, 0)
		tt.Type("fun")
		settle()
		tt.Key(0, ui.KeyEnter)
		settle()
		if got := s.ed.SelectedText(); got != "name" {
			t.Errorf("%s: snippet selects %q, want name", scheme, got)
		}
		tt.Type("f")
		tt.Frame()
		tt.Key(0, ui.KeyTab)
		settle()
		if got := s.ed.SelectedText(); got != "params" {
			t.Errorf("%s: Tab selects %q, want params", scheme, got)
		}
		if got := s.ed.Buffer.String(); !strings.HasPrefix(got, "function f(params) {") {
			t.Errorf("%s: snippet text %q", scheme, got)
		}
		sh("14-snippet-fold-marker")
		s.ed.Fold(0)
		settle()
		sh("15-folded")
		var long []string
		for i := 1; i <= 60; i++ {
			long = append(long, "// line "+strconv.Itoa(i))
		}
		s.setCode(strings.Join(long, "\n"))
		tt.Move(450, 600)
		settle()
		sh("12-long-nohover")
		tt.Move(450, 300)
		tt.Scroll(450, 300, 0, 200)
		settle()
		sh("13-long-scrolled")
	}
}
