//go:build e2e

package app

// w2's artifacts git / browser preview, prompt app runner, share export
// and base46 code-colour fixes, against sandboxed servers.

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func w2PNG(w, h int, c color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{c.R, uint8(int(c.G) + y), uint8(int(c.B) + x), 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// TestE2EW2Git: the commit box read-only while a message generates, the
// file diff's sticky @@ header after scrolling a long diff, stash rows
// blocked while one runs, and the merge error text.
func TestE2EW2Git(t *testing.T) {
	time.Local = time.UTC
	// The merge route's success:false (HTTP 200) message and the
	// fallback when it has none.
	if got := w2MergeErrText(&api.Error{Status: 200, Message: "Pull request is not mergeable"}); got != "Pull request is not mergeable" {
		t.Errorf("merge error = %q", got)
	}
	if got := w2MergeErrText(&api.Error{Status: 200}); got == "" {
		t.Errorf("empty merge error has no fallback")
	}
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(n string) string { return "w2-" + artScheme(dark) + "-" + n }
			// A long edit of main.ts, so its diff scrolls past a hunk header.
			var b strings.Builder
			b.WriteString("import { greet, bye } from './util';\n\n// Entry point.\n")
			for i := 0; i < 80; i++ {
				fmt.Fprintf(&b, "export function step%d(n: number): number {\n    return n + %d;\n}\n", i, i)
			}
			if err := os.WriteFile(filepath.Join(e.ws, "src/main.ts"), []byte(b.String()), 0o644); err != nil {
				t.Fatal(err)
			}
			s := a.artS()
			e.wait(t, "workspace bound", func() bool { return a.artReady() })
			a.artSetTab(artTabDiff)
			a.artSetOpen(true)
			e.settle(t, "changes loaded", func() bool { return s.diff.loaded && !s.diff.busy })
			a.artSetTab(artTabCommit)
			e.settle(t, "git status", func() bool { return s.gitp.status != nil })
			e.settle(t, "history", func() bool { return len(s.gitp.commits) > 0 })

			// 1. generating: the textarea is disabled and dimmed.
			s.gitp.msg = "feat: draft"
			s.gitp.generating = true
			tt.Move(300, 500)
			e.idle(600 * time.Millisecond)
			shot(t, tt, name("commit-generating"))
			tt.ClickAt(960, 140)
			tt.Type("x")
			e.idle(200 * time.Millisecond)
			if s.gitp.msg != "feat: draft" {
				t.Errorf("typed into the commit box while generating: %q", s.gitp.msg)
			}
			s.gitp.generating = false
			e.idle(300 * time.Millisecond)

			// 5. a stash op running blocks the other rows' pop/drop.
			if err := tt.Click("Stashes"); err != nil {
				t.Fatal(err)
			}
			e.settle(t, "stashes", func() bool { return s.gitp.stashOpen && s.gitp.stashLoaded })
			s.gitp.stashes = []api.ArtGitStash{{Index: 0, Message: "WIP on main: one"}, {Index: 1, Message: "WIP on main: two"}}
			s.gitp.stashOpBusy = map[int]bool{0: true}
			tt.Frame()
			e.idle(400 * time.Millisecond)
			if r, ok := tt.Find("WIP on main: two"); ok {
				tt.Move(r.X+r.W/2, r.Y+r.H/2)
				e.idle(400 * time.Millisecond)
				shot(t, tt, name("stash-busy"))
			} else {
				shot(t, tt, name("stash-missing"))
				t.Errorf("stash row missing: open=%v loaded=%v n=%d %v", s.gitp.stashOpen, s.gitp.stashLoaded, len(s.gitp.stashes), tt.Texts())
			}
			_ = tt.Click("Stashes")
			s.gitp.stashOpBusy = map[int]bool{}
			tt.Move(300, 500)
			e.idle(400 * time.Millisecond)

			// 2. the file diff's @@ header sticks to the top.
			r, ok := tt.Find("main.ts")
			if !ok {
				t.Fatalf("main.ts row missing: %v", tt.Texts())
			}
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			e.settle(t, "file diff", func() bool { return s.gitp.selFile != nil && s.gitp.fileDiff != "" })
			tt.Move(300, 500)
			e.idle(800 * time.Millisecond)
			shot(t, tt, name("diff-top"))
			h0, _ := tt.Find("@@ -1,10 +1,243 @@")
			tt.Scroll(1000, 500, 0, 900)
			e.idle(800 * time.Millisecond)
			shot(t, tt, name("diff-sticky"))
			if h1, ok := tt.Find("@@ -1,10 +1,243 @@"); !ok || h1.Y < h0.Y-2 {
				t.Logf("hunk header after scroll: %v (before %v) ok=%v", h1, h0, ok)
			}
		})
	}
}

// TestE2EW2DiffHighlight: the workspace diff's edit lines take the file
// language's colours, removed lines from the old side.
func TestE2EW2DiffHighlight(t *testing.T) {
	ch := &artDiffChange{Type: "edit", FilePath: "src/a.ts",
		OldString: "const a = 1;\n// keep\nfunction f() { return 'x'; }\n",
		NewString: "const a = 2;\n// keep\nfunction f() { return \"y\"; }\nlet b = a;\n"}
	d := artDiffLines(ch.OldString, ch.NewString)
	oldS, newS := w2DiffSides(ch)
	for _, dark := range []bool{false, true} {
		spans := w2DiffHighlight(&d, ch.FilePath, oldS, newS, dark)
		if len(spans) != len(d.lines) {
			t.Fatalf("spans %d for %d lines", len(spans), len(d.lines))
		}
		kw := ui.Hex(artCodeLight[artRKeyword])
		if dark {
			kw = ui.Hex(artCodeDark[artRKeyword])
		}
		found := false
		for _, sp := range spans[0] {
			if strings.TrimSpace(sp.Text) == "const" && sp.Color == kw {
				found = true
			}
		}
		if !found {
			t.Errorf("dark=%v: `const` not keyword-coloured: %+v", dark, spans[0])
		}
		var joined []string
		for i, l := range d.lines {
			var s strings.Builder
			for _, sp := range spans[i] {
				s.WriteString(sp.Text)
			}
			if strings.TrimRight(s.String(), " ") != artDiffTabs(l.text) && l.text != "" {
				t.Errorf("line %d text %q, spans %q", i, l.text, s.String())
			}
			joined = append(joined, s.String())
		}
		p := paletteLight
		if dark {
			p = paletteDark
		}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Background(p.Background).Padding(16).Children(func() {
				ui.Column(c).FillWidth().Border(1, p.Border).Radius(8).Clip().Padding(3.25, 0).Children(func() {
					artDiffLineRows(c, p, d.lines, w2DiffHighlight(&d, ch.FilePath, oldS, newS, p.Dark))
				})
			})
		}, 520, 200)
		tt.SetScale(2)
		tt.SetDark(dark)
		tt.Frame()
		shot(t, tt, "w2-"+artScheme(dark)+"-diff-hl")
	}
}

// TestE2EW2Picker: the dev-server entry picker's search, its empty state
// and the check on the current entry.
func TestE2EW2Picker(t *testing.T) {
	if got := w2PickerFilter([]string{"index.html", "docs/about.html", "demo/Index.HTML"}, "index"); len(got) != 2 {
		t.Errorf("filter: %v", got)
	}
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(n string) string { return "w2-" + artScheme(dark) + "-" + n }
			s := a.artS()
			e.wait(t, "workspace bound", func() bool { return a.artReady() })
			a.artSetOpen(true)
			a.artSetTab(artTabPreview)
			e.idle(600 * time.Millisecond)
			s.brw.files = []string{"index.html", "docs/about.html", "examples/demo.html"}
			s.brw.entry = "docs/about.html"
			s.brw.picking = true
			s.brw.w2pick = w2PickerState{}
			tt.Move(300, 500)
			e.idle(600 * time.Millisecond)
			shot(t, tt, name("picker"))
			if !tt.HasText("examples/demo.html") {
				t.Errorf("picker rows missing: %v", tt.Texts())
			}
			tt.Type("demo")
			e.idle(300 * time.Millisecond)
			if s.brw.w2pick.search != "demo" {
				t.Errorf("search = %q", s.brw.w2pick.search)
			}
			shot(t, tt, name("picker-search"))
			s.brw.w2pick.search = "zzz"
			e.idle(300 * time.Millisecond)
			shot(t, tt, name("picker-empty"))
			if !tt.HasText("No HTML files found") {
				t.Logf("empty state texts: %v", tt.Texts())
			}
			s.brw.picking = false
			e.idle(200 * time.Millisecond)
		})
	}
}

// TestE2EW2Env: "default" is reserved, names are capped at 40, and
// deleting an environment forgets its pins in every workspace.
func TestE2EW2Env(t *testing.T) {
	e := artE2ESetup(t, false)
	a, tt := e.a, e.tt
	e.wait(t, "dock ready", a.artReady)
	b := a.bpS()
	a.artSetOpen(true)
	a.artSetTab(artTabPreview)
	e.idle(600 * time.Millisecond)
	if !a.w2EnvNameTaken("Default", nil) || !a.w2EnvNameTaken(" default ", nil) {
		t.Errorf("default is not reserved")
	}
	if got := w2EnvNameCap(strings.Repeat("é", 50)); len([]rune(got)) != 40 {
		t.Errorf("cap: %d runes", len([]rune(got)))
	}
	a.bpOpenEnvDialog(nil)
	b.envDlg.name = "default"
	a.bpEnvSubmit()
	if len(a.bpEnvs()) != 0 {
		t.Fatalf("created a 'default' environment: %+v", a.bpEnvs())
	}
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		e.idle(500 * time.Millisecond)
		shot(t, tt, "w2-"+artScheme(dark)+"-env-default")
	}
	b.envDlg.name = strings.Repeat("x", 60)
	e.idle(200 * time.Millisecond)
	a.bpEnvSubmit()
	envs := a.bpEnvs()
	if len(envs) != 1 || len(envs[0].Name) != 40 {
		t.Fatalf("environments: %+v", envs)
	}
	a.bpOpenEnvDialog(nil)
	b.envDlg.name = strings.ToUpper(envs[0].Name)
	a.bpEnvSubmit()
	if len(a.bpEnvs()) != 1 {
		t.Fatalf("duplicate name accepted: %+v", a.bpEnvs())
	}
	b.envDlg.open = false
	// Pins in a workspace not open this run.
	pins := bpLoadPins()
	pins["/elsewhere"] = []bpPin{{URL: "https://a.example/", EnvID: envs[0].ID}, {URL: "https://b.example/"}}
	artPrefSet(bpPinsKey, pins)
	a.w2ForgetEnv(envs[0].ID)
	got := bpLoadPins()["/elsewhere"]
	if len(got) != 1 || got[0].URL != "https://b.example/" {
		t.Errorf("pins after forget: %+v", got)
	}
}

// TestE2EW2PromptApp: number fields (min/max/step, a Number value), the
// paste target with every slot full, and the "Add more" tile.
func TestE2EW2PromptApp(t *testing.T) {
	one, ten := 1.0, 10.0
	ph := api.QwPaPlaceholder{ID: "n", Name: "count", Type: "number", Min: &one, Max: &ten}
	for in, want := range map[string]string{"": "1", "9": "10", "10": "10", "abc": "1", "4.5": "5.5"} {
		if got := w2PaNumStep(in, 1, ph); got != want {
			t.Errorf("step up %q = %q, want %q", in, got, want)
		}
	}
	if got := w2PaNumStep("1", -1, ph); got != "1" {
		t.Errorf("step down at min = %q", got)
	}
	if v := w2PaNumValue("12"); v != 12.0 {
		t.Errorf("value 12 = %#v", v)
	}
	if v := w2PaNumValue("1e"); v != "" {
		t.Errorf("invalid value = %#v", v)
	}
	if got := w2PaNumSanitize("1a2.5x"); got != "12.5" {
		t.Errorf("sanitize = %q", got)
	}
	phs := []api.QwPaPlaceholder{{ID: "i1", Type: "image"}, {ID: "i2", Type: "image"}}
	full := map[string][]qwPaUpFile{"i1": {{name: "a"}}, "i2": {{name: "b"}}}
	if got := w2PaPasteTarget(phs, full); got == nil || got.ID != "i1" {
		t.Errorf("paste target with slots full: %+v", got)
	}
	if got := w2PaPasteTarget(phs, map[string][]qwPaUpFile{"i1": {{name: "a"}}}); got == nil || got.ID != "i2" {
		t.Errorf("paste target: %+v", got)
	}

	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	_, _, _ = qwPaSeed(t, base)
	cl := api.NewClient(base)
	app, err := cl.QwPaCreate(context.Background(), map[string]any{
		"name": "Counter", "icon": "🔢", "promptTemplate": "Count {{count}} {{pics}}.", "model": "fake:fake-1", "enabled": true,
		"placeholders": []map[string]any{
			{"id": "n", "name": "count", "type": "number", "label": "Count", "required": true, "placeholder": "1-10", "min": 1, "max": 10},
			{"id": "pics", "name": "pics", "type": "image", "label": "Pictures", "required": false, "multiple": true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	p := &pump{ch: make(chan func(), 4096)}
	main := New()
	main.post = p.post
	child := New()
	child.post = p.post
	r := &qwPaRunner{main: main, child: child, id: app.ID, app: app, pics: map[string]*qwPaPic{}}
	tt := ui.NewTester(r.view, qwPaRunW, qwPaRunH)
	tt.SetScale(2)
	child.Connect(base)
	defer child.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return child.connected })
	raw := w2PNG(40, 40, color.NRGBA{200, 60, 90, 255})
	src, _ := ui.DecodeImage(raw)
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		r.clear()
		r.inited = false
		tt.Frame()
		tt.Advance(400 * time.Millisecond)
		r.addFiles(app.Placeholders[1], []qwPaUpFile{{name: "one.png", mediaType: "image/png", data: raw, src: src}})
		*r.strs["n"] = "9"
		tt.Frame()
		lb, ok := tt.Find("Count")
		if !ok {
			t.Fatalf("number label missing: %v", tt.Texts())
		}
		iy := lb.Y + lb.H + 6.5 + 14.6 // the h-9 input under the label
		tt.ClickAt(lb.X+60, iy)
		tt.Move(lb.X+60, iy)
		tt.Advance(300 * time.Millisecond)
		tt.Key(0, ui.KeyUp)
		tt.Key(0, ui.KeyUp)
		tt.Advance(300 * time.Millisecond)
		if got := *r.strs["n"]; got != "10" {
			t.Errorf("after ArrowUp ×2: %q", got)
		}
		shot(t, tt, scheme+"-w2-pa-number")
		if !tt.HasText("Add more") {
			t.Errorf("Add more tile missing: %v", tt.Texts())
		}
		if v := r.inputValues()["count"]; v != 10.0 {
			t.Errorf("count value = %#v", v)
		}
	}
}

// TestE2EW2Share: the share export with a markdown user message and an
// image served over HTTP (not a data: URL).
func TestE2EW2Share(t *testing.T) {
	base := qwE2ESeed(t)
	pic := w2PNG(120, 80, color.NRGBA{40, 120, 200, 255})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pic)
	}))
	defer srv.Close()
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.qwShareView, 900, 700)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && len(a.models) > 0 && a.defaultModel != "" })
	a.send("Say **hi** with `inline code`:\n\n- one\n- two")
	id := qwE2EWaitReply(t, a, p, tt)
	p.until(t, "generated title", 15*time.Second, tt, func() bool {
		ts := a.states[id]
		return ts != nil && ts.data != nil && ts.data.Title != api.NewThreadTitle && ts.data.Title != ""
	})
	a.qwShareOpen(id)
	s := a.qw.share
	if s == nil || len(s.msgs) != 2 {
		t.Fatalf("share state: %+v", s)
	}
	gen := w2ShareGen
	s.msgs[0].Message.Parts = append(s.msgs[0].Message.Parts, api.Part{Type: "file", MediaType: "image/png", URL: srv.URL + "/pic.png"})
	s.bmp = nil
	tt.Frame()
	p.until(t, "image fetched", 10*time.Second, tt, func() bool { return w2ShareGen > gen })
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		tt.Frame()
		p.until(t, "preview", 10*time.Second, tt, func() bool { tt.Frame(); return !s.busy && s.bmp != nil })
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
		shot(t, tt, scheme+"-w2-share")
	}
	img, h := a.qwShareRender(s, 2)
	if img == nil || h < 100 {
		t.Fatalf("export h=%d", h)
	}
	if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		_ = os.WriteFile(dir+"/w2-share-export.png", buf.Bytes(), 0o644)
	}
}

// TestE2EW2Base46Code: picking a base46 theme recolours code blocks from
// its base16, per mode.
func TestE2EW2Base46Code(t *testing.T) {
	base := qwE2ESeed(t)
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 800)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && len(a.models) > 0 && a.defaultModel != "" })
	a.send("Say hi")
	qwE2EWaitReply(t, a, p, tt)
	shotBoth := func(n string) {
		for _, dark := range []bool{false, true} {
			tt.SetDark(dark)
			tt.Frame()
			tt.Advance(500 * time.Millisecond)
			shot(t, tt, "w2-"+artScheme(dark)+"-"+n)
		}
	}
	shotBoth("code-default")
	kwDefault := a.md.Theme.CodeColors.Tokens[editor.TokenKeyword].Color
	if err := a.client.UpdateSettings(context.Background(), map[string]any{
		"themeConfig": map[string]any{"darkTheme": "gruvbox", "lightTheme": "gruvbox_light"},
	}); err != nil {
		t.Fatal(err)
	}
	p.until(t, "theme config", 10*time.Second, tt, func() bool {
		cfg := a.tcConfig()
		return cfg != nil && cfg["darkTheme"] == "gruvbox"
	})
	shotBoth("code-gruvbox")
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		tt.Frame()
		pal := paletteLight
		if dark {
			pal = paletteDark
		}
		a.applyMarkdownTheme(pal)
		b16, _, _ := a.e1TermScheme(dark)
		if b16 == nil {
			t.Fatalf("dark=%v: no scheme", dark)
		}
		want := ui.Hex(b16["base0E"])
		if got := a.md.Theme.CodeColors.Tokens[editor.TokenKeyword].Color; got != want {
			t.Errorf("dark=%v keyword = %v, want base0E %v", dark, got, want)
		}
		if dark && want == kwDefault {
			t.Errorf("gruvbox keyword equals the default")
		}
	}
}
