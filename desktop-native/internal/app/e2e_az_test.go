//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EAzInfographic shoots the infographic block's controls: zoomed in
// with the reset button, the PNG it copies, and the fullscreen preview,
// which Esc closes.
func TestE2EAzInfographic(t *testing.T) {
	threads := append(msgMdSeed("light"), msgMdSeed("dark")...)
	seed, _ := json.Marshal(map[string]any{"threads": threads})
	a, p, tt, _ := msgE2EStart(t, string(seed))
	defer a.Close()
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		id := "msg-md-ig-" + scheme
		a.msgUI = msgUIState{}
		a.openThread(id)
		p.until(t, id, 10*time.Second, tt, func() bool {
			ts := a.states[id]
			return ts != nil && ts.data != nil && len(ts.data.Messages) == 2
		})
		tt.Move(640, 20)
		tt.Advance(700 * time.Millisecond)
		var st *msgMdBlock
		var doc *igDoc
		for k, s := range msgMdBlocks {
			if len(k) > 12 && k[:12] == "infographic:" && azIgs[s] != nil && azIgs[s].w > 0 {
				if d, _ := igParse(firstIg); d != nil && st == nil {
					st, doc = s, d
				}
			}
		}
		if st == nil {
			t.Fatal("no measured infographic block")
		}
		g := azIgs[st]
		data := azIgRasterPNG(doc, scheme == "dark", g.w, g.h)
		if data == nil {
			t.Fatal("no PNG")
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width < 100 || cfg.Height < 50 {
			t.Fatalf("PNG %v %+v (natural %vx%v)", err, cfg, g.w, g.h)
		}
		t.Logf("%s: natural %vx%v, PNG %dx%d", scheme, g.w, g.h, cfg.Width, cfg.Height)
		for _, s := range msgMdBlocks {
			if azIgs[s] != nil {
				s.zoom = 1.2
			}
		}
		tt.Advance(300 * time.Millisecond)
		shot(t, tt, "az-"+scheme+"-ig-zoom")
		for _, s := range msgMdBlocks {
			s.zoom, s.panX, s.panY = 1, 0, 0
		}
		azIgFS = &azIgFull{doc: doc, dark: scheme == "dark", zoom: 1}
		tt.Advance(300 * time.Millisecond)
		shot(t, tt, "az-"+scheme+"-ig-full")
		tt.Key(0, ui.KeyEscape)
		tt.Advance(100 * time.Millisecond)
		if azIgFS != nil {
			t.Fatal("Esc did not close the fullscreen preview")
		}
	}
}

var firstIg = "infographic list-row-simple-horizontal-arrow\ndata\n  title Release steps\n  items\n    - label Plan\n      desc Scope the work\n    - label Build\n      desc Write the code\n    - label Ship\n      desc Publish it\n"

// TestE2EAzStrudelCode checks the Strudel code body: a code taller than
// max-h-64 opens scrolled to its end (the auto-scroll), and the active
// locations' boxes sit on the code element, so they move with it.
func TestE2EAzStrudelCode(t *testing.T) {
	a, _, _, _ := msgE2EStart(t, polSeed())
	defer a.Close()
	var lines []string
	for i := 0; i < 30; i++ {
		lines = append(lines, fmt.Sprintf(`s("bd*%d").gain(.%d),`, i+1, i%10))
	}
	code := "stack(\n" + strings.Join(lines, "\n") + "\n)"
	key := polMerHash(code)
	p := paletteLight
	s := &a.pol().strudel
	i := strings.Index(code, "bd*30")
	s.mini = [][2]int{{i, i + 5}}
	s.activeKey = fmt.Sprintf("%d:%d", i, i+5)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(600).Children(func() { a.azStrudelCode(c, p, key, code, false, true) })
	}, 640, 400)
	tt.Advance(100 * time.Millisecond)
	tt.Advance(100 * time.Millisecond)
	_ = tt.Image() // paints, which lays the boxes out
	v := azStrudelViews[key]
	if v == nil || v.scroll.MaxY <= 0 || v.scroll.Y < v.scroll.MaxY-0.5 {
		t.Fatalf("code body not scrolled to its end: %+v", v.scroll)
	}
	if len(v.hlRect) != 1 || v.hlRect[0].Y < 29*lhSm-1 {
		t.Fatalf("highlight boxes %v (w %v key %q/%q text %d)", v.hlRect, v.hlW, v.hlKey, s.activeKey, len(v.text))
	}
	s.mini, s.activeKey = nil, ""
}
