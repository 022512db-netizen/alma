//go:build e2e

package app

// c1: the artifact dock's a3 parity gaps against a sandboxed server: the
// relaunch resume, the window widen, focus mode and the layout reset;
// streamed Write files; presentation checkpoints and the pptx workbench;
// external files; Cmd+A in the source view; image zoom; and a highlighted
// write in the Changes tab.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// c1E2EWin is a window for the widen: a.win is nil under the tester.
type c1E2EWin struct {
	b, wa mygo.Rectangle
	sets  int
}

func (w *c1E2EWin) Bounds() mygo.Rectangle     { return w.b }
func (w *c1E2EWin) SetBounds(b mygo.Rectangle) { w.b = b; w.sets++ }
func (w *c1E2EWin) WorkArea() mygo.Rectangle   { return w.wa }
func (w *c1E2EWin) Busy() bool                 { return false }

// c1E2EOpenDock opens the dock on Files and waits for the tree.
func c1E2EOpenDock(t *testing.T, e *artE2E) {
	t.Helper()
	a, tt := e.a, e.tt
	s := a.artS()
	e.wait(t, "workspace bound", func() bool { return a.artReady() })
	x, y := artRailButtonAt(0)
	tt.ClickAt(x, y)
	tt.Move(300, 500)
	e.idle(800 * time.Millisecond)
	e.wait(t, "tree", func() bool { return s.files.loaded && len(s.files.tree) > 0 })
}

// c1E2EAssistant puts an assistant message with parts at the end of the
// thread, swapping the data pointer as a live write does.
func c1E2EAssistant(e *artE2E, id string, parts ...api.Part) {
	a, threadID := e.a, e.id
	defer e.tt.Frame()
	ts := a.states[threadID]
	nd := *ts.data
	msgs := make([]api.Message, 0, len(nd.Messages)+1)
	for _, m := range nd.Messages {
		if m.ID != id {
			msgs = append(msgs, m)
		}
	}
	msgs = append(msgs, api.Message{ID: id, ThreadID: threadID, Message: api.UIMessage{ID: id, Role: "assistant", Parts: parts}})
	nd.Messages = msgs
	ts.data = &nd
}

func c1E2EWrite(id, state, path, content string) api.Part {
	in, _ := json.Marshal(map[string]any{"file_path": path, "content": content})
	return api.Part{Type: "tool-Write", ToolCallID: id, State: state, Input: in}
}

func TestE2EC1ArtSession(t *testing.T) {
	e := artE2ESetup(t, false)
	a, tt := e.a, e.tt
	s := a.artS()
	win := &c1E2EWin{b: mygo.Rectangle{X: 100, Y: 50, Width: 900, Height: 800}, wa: mygo.Rectangle{X: 0, Y: 0, Width: 1600, Height: 1000}}
	c1ArtTestWins[a] = win
	t.Cleanup(func() { delete(c1ArtTestWins, a) })

	// Opening the dock grows a window too narrow for it.
	c1E2EOpenDock(t, e)
	if win.b.Width <= 900 || win.b.Width > 1600 {
		t.Fatalf("window not widened: %+v", win.b)
	}
	if want := min(a.c1ArtRequiredWidth(), 1600); win.b.Width != want {
		t.Fatalf("widened to %d, want %d", win.b.Width, want)
	}
	widened := win.b

	// The record follows the dock: tab and file.
	a.artSelectFile(s, "src/main.ts")
	e.wait(t, "main.ts", func() bool { return s.files.view.path == "src/main.ts" && !s.files.view.loading })
	e.idle(500 * time.Millisecond)
	rec, ok := c1ArtReadSessions()[e.id]
	if !ok || rec.ActiveTab != artTabFiles || rec.SelectedFilePath == nil || *rec.SelectedFilePath != "src/main.ts" || rec.WorkspaceID != s.wsID {
		t.Fatalf("session record %+v (ok %v)", rec, ok)
	}

	// A relaunch: a new process visiting the thread first time resumes the
	// dock on the same file.
	p2 := &pump{ch: make(chan func(), 4096)}
	a2 := New()
	a2.post = p2.post
	tt2 := ui.NewTester(a2.View, 1280, 820)
	tt2.SetScale(2)
	a2.Connect(e.base)
	t.Cleanup(a2.Close)
	p2.until(t, "connect 2", 20*time.Second, tt2, func() bool { return a2.connected && a2.threadsReady })
	a2.openThread(e.id)
	resumed := func() bool {
		s2 := a2.artS()
		return s2.open && s2.files.view.path == "src/main.ts" && !s2.files.view.loading && s2.files.view.content != nil
	}
	for dl := time.Now().Add(20 * time.Second); !resumed(); {
		if time.Now().After(dl) {
			s2 := a2.artS()
			t.Fatalf("not resumed: current %q open %v ws %q/%q thread %q tab %q pending %q view %q loaded %v loading %v vis %v binding %v sel %q sessions %+v touched %v",
				a2.current, s2.open, s2.wsID, rec.WorkspaceID, s2.threadID, s2.tab, s2.files.pending, s2.files.view.path, s2.files.loaded, s2.files.loading, s2.contentVisible, s2.binding, s2.files.selected, c1ArtReadSessions(), a2.c1Art().touched)
		}
		select {
		case fn := <-p2.ch:
			fn()
		case <-time.After(8 * time.Millisecond):
			tt2.Frame()
			tt2.Advance(16 * time.Millisecond) // the dock mounts its content on the frame clock
		}
	}
	for i := 0; i < 60; i++ {
		tt2.Advance(16 * time.Millisecond)
	}
	shot(t, tt2, "c1-art-resume")
	if a2.artS().tab != artTabFiles {
		t.Fatalf("resumed tab %q", a2.artS().tab)
	}
	// Only the first visit resumes: a closed dock stays closed afterwards.
	a2.artSetOpen(false)
	a2.artBind(e.id)
	if a2.artS().open {
		t.Fatal("a second visit reopened the dock")
	}

	// Focus mode ends with the dock; an explicit close gives the width back
	// and forgets the thread's session.
	a.bpSetFocus(true)
	e.idle(100 * time.Millisecond)
	if win.b != widened {
		t.Fatalf("window moved meanwhile: %+v", win.b)
	}
	a.artSetOpen(false)
	e.idle(400 * time.Millisecond)
	if a.bpS().focusMode {
		t.Fatal("focus mode survived the close")
	}
	if win.b.Width != 900 || win.b.X != 100 {
		t.Fatalf("width not restored: %+v", win.b)
	}
	if _, ok := c1ArtReadSessions()[e.id]; ok {
		t.Fatal("closing kept the session")
	}

	// A window the person resized meanwhile is left alone on close.
	a.artSetOpen(true)
	e.idle(400 * time.Millisecond)
	win.b.Width += 37
	a.artSetOpen(false)
	e.idle(200 * time.Millisecond)
	if win.b.Width == 900 {
		t.Fatal("restored over a manual resize")
	}

	// The layout reset: the dock and the explorer return to their defaults.
	a.artSetOpen(true)
	s.width, s.explorerW = 640, 300
	e.idle(300 * time.Millisecond)
	a.cvRequestLayoutReset()
	e.idle(400 * time.Millisecond)
	if s.width != artDefaultWidth || s.explorerW != artExplorerDefault {
		t.Fatalf("after reset: width %v explorer %v", s.width, s.explorerW)
	}
	shot(t, tt, "c1-art-layout-reset")
}

func TestE2EC1ArtStreaming(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(n string) string { return "c1-art-" + artScheme(dark) + "-" + n }
			s := a.artS()
			c1E2EOpenDock(t, e)

			a.generating[e.id] = true
			body := "export const answer = 42;\n\nexport function double(n: number): number {\n"
			c1E2EAssistant(e, "c1-a", c1E2EWrite("w1", "input-streaming", "src/gen/new.ts", body))
			e.idle(120 * time.Millisecond)
			if s.files.view.path != "src/gen/new.ts" {
				t.Fatalf("not auto-selected: %q", s.files.view.path)
			}
			if !s.files.expanded["src"] || !s.files.expanded["src/gen"] {
				t.Fatalf("folders not expanded: %v", s.files.expanded)
			}
			if c := s.files.view.content; c == nil || c.Content != body {
				t.Fatalf("live content %+v", c)
			}
			if !tt.HasText("Writing...") {
				t.Fatal("no Writing... state")
			}
			if n := len(tt.FindAll("Writing...")); n < 2 {
				t.Fatalf("Writing... shown %d times, want the row and the header", n)
			}
			if _, ok := tt.Find("new.ts"); !ok {
				t.Fatal("the new file is not in the tree")
			}
			e.idle(300 * time.Millisecond)
			shot(t, tt, name("s1-writing"))

			// More text arrives.
			body2 := body + "    return n * 2;\n}\n"
			c1E2EAssistant(e, "c1-a", c1E2EWrite("w1", "input-streaming", "src/gen/new.ts", body2))
			e.idle(120 * time.Millisecond)
			if c := s.files.view.content; c == nil || c.Content != body2 {
				t.Fatalf("live content not updated: %+v", c)
			}
			// Folding a folder while it streams keeps it folded.
			a.c1ArtUserCollapsed()
			s.files.expanded["src/gen"] = false
			e.idle(100 * time.Millisecond)
			if s.files.expanded["src/gen"] {
				t.Fatal("re-expanded over the person's fold")
			}
			s.files.expanded["src/gen"] = true

			// The write lands: the file reloads from disk, the state ends.
			if err := os.MkdirAll(filepath.Join(e.ws, "src/gen"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(e.ws, "src/gen/new.ts"), []byte(body2), 0o644); err != nil {
				t.Fatal(err)
			}
			out := api.Part{Type: "tool-Write", ToolCallID: "w1", State: "output-available",
				Input: c1E2EWrite("w1", "", "src/gen/new.ts", body2).Input, Output: json.RawMessage(`"ok"`)}
			c1E2EAssistant(e, "c1-a", out)
			a.generating[e.id] = false
			e.wait(t, "reloaded", func() bool {
				v := &s.files.view
				return v.path == "src/gen/new.ts" && !v.loading && v.content != nil && v.content.Content == body2
			})
			e.idle(400 * time.Millisecond)
			if tt.HasText("Writing...") {
				t.Fatal("Writing... after the write")
			}
			shot(t, tt, name("s2-written"))

			// The Changes tab highlights a newly written file.
			raw, _ := json.Marshal(artDiffChange{Type: "write", FilePath: "src/gen/new.ts", Content: body2, ToolCallID: "w1"})
			a.artOpen(artTabDiff)
			e.idle(300 * time.Millisecond)
			e.wait(t, "changes", func() bool { return s.diff.loaded && !s.diff.busy })
			s.fileWrites = []json.RawMessage{raw}
			ch := artDiffChange{Type: "write", FilePath: "src/gen/new.ts", ToolCallID: "w1"}
			s.diff.expanded[(&artDiffFile{path: ch.FilePath}).key()] = true
			e.idle(300 * time.Millisecond)
			if h := a.c1Art().diffHL[ch.key()]; h == nil || len(h.spans) < 4 {
				t.Fatalf("no highlighted write: %+v", h)
			}
			if !tt.HasText("export const answer") {
				t.Fatal("the written content is not shown")
			}
			shot(t, tt, name("s3-changes-hl"))
		})
	}
}

func TestE2EC1ArtFiles(t *testing.T) {
	e := artE2ESetup(t, false)
	a, tt := e.a, e.tt
	s := a.artS()
	c1E2EOpenDock(t, e)

	// An absolute path inside the workspace opens by its relative path.
	if got := a.c1ArtFilePath(filepath.Join(s.wsPath, "src", "util.ts")); got != "src/util.ts" {
		t.Fatalf("in-workspace absolute path -> %q", got)
	}
	// A file outside the workspace loads through files-abs with the
	// External badge.
	ext := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(ext, []byte("from outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.artSelectFile(s, a.c1ArtFilePath(ext))
	e.wait(t, "external", func() bool {
		v := &s.files.view
		return v.path == ext && !v.loading && (v.content != nil || v.err != "" || v.missing)
	})
	if v := &s.files.view; v.err != "" || v.missing || v.content.Content != "from outside\n" {
		t.Fatalf("external: err %q missing %v", v.err, v.missing)
	}
	e.idle(500 * time.Millisecond)
	if !tt.HasText("External") {
		t.Fatal("no External badge")
	}
	if tt.HasText("Edit") {
		t.Fatal("an external file offers Edit")
	}
	shot(t, tt, "c1-art-external")

	// Cmd+A in the virtualised source view copies the whole file.
	var b strings.Builder
	for i := 1; i <= 400; i++ {
		b.WriteString("export const v")
		b.WriteString(itoa(i))
		b.WriteString(" = ")
		b.WriteString(itoa(i * 3))
		b.WriteString(";\n")
	}
	long := b.String()
	if err := os.WriteFile(filepath.Join(e.ws, "long.ts"), []byte(long), 0o644); err != nil {
		t.Fatal(err)
	}
	a.artSelectFile(s, "long.ts")
	e.wait(t, "long.ts", func() bool {
		v := &s.files.view
		return v.path == "long.ts" && !v.loading && v.content != nil
	})
	e.idle(500 * time.Millisecond)
	r, ok := tt.Find("export const v3 = 9;")
	if !ok {
		t.Fatal("no line 3")
	}
	tt.ClickAt(r.X+20, r.Y+r.H/2)
	e.idle(100 * time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyA)
	e.idle(50 * time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyC)
	e.idle(50 * time.Millisecond)
	if got := tt.Clipboard(); got != strings.TrimSuffix(long, "\n") && got != long {
		t.Fatalf("Cmd+A copied %d bytes (%q…), want the whole file (%d)", len(got), got[:min(len(got), 60)], len(long))
	}
	shot(t, tt, "c1-art-select-all")

	// Word-wrapped too, its rows a virtualised list.
	s.files.wrap = true
	e.idle(300 * time.Millisecond)
	if r, ok = tt.Find("export const v3 = 9;"); !ok {
		t.Fatal("wrapped: no line 3")
	}
	tt.ClickAt(r.X+20, r.Y+r.H/2)
	e.idle(100 * time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyA)
	e.idle(50 * time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyC)
	e.idle(50 * time.Millisecond)
	if got := tt.Clipboard(); got != strings.TrimSuffix(long, "\n") && got != long {
		t.Fatalf("wrapped: Cmd+A copied %d bytes (%q…), want the whole file (%d)", len(got), got[:min(len(got), 60)], len(long))
	}
	// A selection from line 3 to a line scrolled to copies the lines
	// between, which scrolled out of the list meanwhile.
	for _, wrap := range []bool{true, false} {
		s.files.wrap = wrap
		s.files.wrapList.ScrollTo(0, ui.Start)
		s.files.codeScroll.Y = 0
		e.idle(300 * time.Millisecond)
		if r, ok = tt.Find("export const v3 = 9;"); !ok {
			t.Fatalf("wrap %v: no line 3", wrap)
		}
		tt.ClickAt(r.X, r.Y+r.H/2)
		e.idle(100 * time.Millisecond)
		// Until line 300 shows, not only built below the fold.
		shown := func() (ui.Rect, bool) {
			r2, ok := tt.Find("export const v300 = 900;")
			return r2, ok && r2.H > 0 && r2.Y+r2.H < 700
		}
		for i := 0; i < 120; i++ {
			if _, ok := shown(); ok {
				break
			}
			tt.Scroll(r.X+40, r.Y+40, 0, 200)
			e.idle(30 * time.Millisecond)
		}
		r2, ok := shown()
		if !ok {
			t.Fatalf("wrap %v: did not reach line 300", wrap)
		}
		ex, ey := r2.X+r2.W, r2.Y+r2.H/2
		if wrap { // the paragraph spans the row; its last line's end
			ex, ey = r2.X+r2.W-20, r2.Y+r2.H-4
		}
		tt.ClickAtWith(ui.Shift, ex, ey)
		e.idle(100 * time.Millisecond)
		tt.Key(ui.Cmd, ui.KeyC)
		e.idle(50 * time.Millisecond)
		got := tt.Clipboard()
		if n := strings.Count(got, "\n") + 1; n != 298 || !strings.HasPrefix(got, "export const v3 ") || !strings.HasSuffix(got, "v300 = 900;") {
			t.Fatalf("wrap %v: copied %d lines (%q…%q)", wrap, n, got[:min(len(got), 40)], got[max(0, len(got)-40):])
		}
	}
	s.files.wrap = false

	// Ctrl/Cmd+wheel and a pinch zoom an image.
	a.artSelectFile(s, "logo.png")
	e.wait(t, "logo", func() bool {
		v := &s.files.view
		return v.path == "logo.png" && !v.loading && v.img != nil
	})
	e.idle(500 * time.Millisecond)
	v := &s.files.view
	z0 := v.imgZoom()
	ar, ok := tt.Find("Annotate & Edit")
	if !ok {
		t.Fatal("no image toolbar")
	}
	cx, cy := ar.X+ar.W/2, float32(500)
	// The Tester's scroll carries no modifiers (a pointer event sets the
	// held ones), so Ctrl/Cmd+wheel goes through the handler's step.
	for _, m := range []ui.Modifiers{ui.Ctrl, ui.Super} {
		before := v.imgZoom()
		if !c1ArtImageZoomStep(v, 400, 400, ui.InputEvent{Kind: ui.InputScroll, X: 200, Y: 200, DY: -50, Mods: m}) || v.imgZoom() <= before {
			t.Fatalf("mods %v + wheel did not zoom in: %v -> %v", m, before, v.imgZoom())
		}
	}
	if c1ArtImageZoomStep(v, 400, 400, ui.InputEvent{Kind: ui.InputScroll, DY: -50}) {
		t.Fatal("a plain wheel event was taken as zoom")
	}
	e.tt.Frame()
	e.idle(100 * time.Millisecond)
	z1 := v.imgZoom()
	if z1 <= z0 {
		t.Fatalf("Ctrl+wheel did not zoom in: %v -> %v", z0, z1)
	}
	tt.Move(cx, cy)
	tt.Pinch(cx, cy, 1.5)
	e.idle(100 * time.Millisecond)
	if z2 := v.imgZoom(); z2 < z1*1.4 {
		t.Fatalf("pinch did not zoom: %v -> %v", z1, z2)
	}
	// A plain wheel does not zoom.
	z3 := v.imgZoom()
	tt.Scroll(cx, cy, 0, -50)
	e.idle(100 * time.Millisecond)
	if v.imgZoom() != z3 {
		t.Fatal("a plain wheel zoomed")
	}
	shot(t, tt, "c1-art-image-zoom")
}

// c1E2ESeedPresentation writes Alma's durable state for slides.pptx.
func c1E2ESeedPresentation(t *testing.T, ws string) {
	t.Helper()
	at := "2026-11-01T10:00:00.000Z"
	text := func(id, s string, x, y, w, h float64, z int) map[string]any {
		return map[string]any{"id": id, "type": "text", "text": s, "x": x, "y": y, "w": w, "h": h, "zIndex": z}
	}
	spec := map[string]any{
		"version": 1, "revision": 3, "id": "c1-deck", "title": "Quarterly review", "layout": "wide",
		"outputPath": "slides.pptx", "assetBasePath": ws,
		"theme":  map[string]any{"name": "Test", "headFontFace": "Aptos Display", "bodyFontFace": "Aptos", "background": "FFFFFF", "foreground": "111111", "accent": "3366FF", "muted": "777777"},
		"story":  map[string]any{"audience": "Team", "purpose": "Review", "coreMessage": "Progress", "narrative": []string{"Start"}},
		"design": map[string]any{"visualDirection": "Editorial", "imageDirection": "Minimal", "density": "airy", "minimumBodyFontSize": 17, "minimumTitleFontSize": 32},
		"slides": []any{
			map[string]any{"id": "s-1", "layoutKey": "title", "elements": []any{
				text("title", "Quarterly review", 0.8, 0.8, 11.5, 1.6, 1),
				text("subtitle", "Numbers and next steps", 0.8, 2.8, 8, 1, 2),
			}},
			map[string]any{"id": "s-2", "layoutKey": "content", "elements": []any{
				text("heading", "Highlights", 0.8, 0.6, 11.5, 1.2, 1),
			}},
		},
		"createdAt": at, "updatedAt": at,
	}
	dir := filepath.Join(ws, ".alma", "presentations", "c1-deck")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(spec)
	if err := os.WriteFile(filepath.Join(dir, "presentation.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestE2EC1ArtPresentation(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(n string) string { return "c1-art-" + artScheme(dark) + "-" + n }
			apSeedFiles(t, e.ws)
			c1E2ESeedPresentation(t, e.ws)
			s := a.artS()
			e.wait(t, "workspace bound", func() bool { return a.artReady() })
			if s.open {
				t.Fatal("the dock starts open")
			}

			// A presentation checkpoint opens the dock on the deck.
			a.generating[e.id] = true
			out, _ := json.Marshal(map[string]any{"presentation_id": "c1-deck", "output_path": "slides.pptx", "revision": 3, "slide_id": "s-1", "slide_count": 2})
			c1E2EAssistant(e, "c1-p", api.Part{Type: "tool-PresentationUpsertSlide", ToolCallID: "p1", State: "output-available",
				Input: json.RawMessage(`{}`), Output: out})
			e.idle(100 * time.Millisecond)
			if !s.open || s.tab != artTabFiles {
				t.Fatalf("presentation did not open the dock: open %v tab %q", s.open, s.tab)
			}
			if !s.explorerCollapsed {
				t.Fatal("the explorer is not folded")
			}
			if s.files.view.path != "slides.pptx" {
				t.Fatalf("selected %q", s.files.view.path)
			}
			ps := a.apS()
			e.wait(t, "deck", func() bool {
				pv := ps.pv
				return pv != nil && pv.path == "slides.pptx" && !pv.loading && (pv.err != "" || pv.ppt != nil)
			})
			// The headless server has no renderer (outside Electron
			// resourcesPath is unset, so it answers 500): show the slides'
			// text, as the client does on a 422, until the deck stops
			// reloading (selectFile's revision bump reloads it once).
			for try := 0; ; try++ {
				pv := ps.pv
				if pv != nil && pv.err == "" && pv.ppt != nil && !pv.loading {
					break
				}
				if try > 10 {
					t.Fatalf("deck never settled: %+v", pv)
				}
				if pv != nil && pv.err != "" {
					if try == 0 {
						t.Logf("pptx renderer unavailable (%s): text fallback", pv.err)
					}
					b, err := os.ReadFile(filepath.Join(e.ws, "slides.pptx"))
					if err != nil {
						t.Fatal(err)
					}
					texts, err := apParsePptText(b)
					if err != nil || len(texts) == 0 {
						t.Fatalf("parse slides.pptx: %v (%d)", err, len(texts))
					}
					pv.err, pv.loading = "", false
					pv.ppt = &apPpt{zoom: 1, texts: texts, n: len(texts)}
					e.tt.Frame()
				}
				e.idle(300 * time.Millisecond)
				e.wait(t, "deck again", func() bool {
					pv := ps.pv
					return pv != nil && !pv.loading && (pv.err != "" || pv.ppt != nil)
				})
			}
			st := a.c1ArtPpt()
			e.wait(t, "model", func() bool { return st.model != nil && !st.refreshing })
			e.idle(600 * time.Millisecond)
			if st.model.ID != "c1-deck" || len(st.model.Slides) != 2 {
				t.Fatalf("model %+v", st.model)
			}
			if !tt.HasText("pages ready") {
				t.Fatalf("no pages-ready pill: %q", tt.Texts())
			}
			shot(t, tt, name("p1-generating"))
			a.generating[e.id] = false
			e.idle(300 * time.Millisecond)

			// Layers lists the slide's elements; choosing one picks it.
			if err := tt.Click("Layers"); err != nil {
				t.Fatal(err)
			}
			e.idle(300 * time.Millisecond)
			shot(t, tt, name("p2-layers"))
			if !tt.HasText("Numbers and next steps") && !tt.HasText("subtitle") {
				t.Fatalf("layers list: %q", tt.Texts())
			}

			if err := tt.Click("Freeform select"); err != nil {
				t.Fatal(err)
			}
			e.idle(300 * time.Millisecond)
			if !st.design {
				t.Fatal("design mode did not turn on")
			}
			ov, ok := tt.Find("Editable elements and regions on slide 1")
			if !ok {
				t.Fatal("no design overlay")
			}
			// Click the title element: (0.8+5.75, 0.8+0.8) in of 13.333x7.5.
			tt.ClickAt(ov.X+ov.W*float32(6.55/13.333), ov.Y+ov.H*float32(1.6/7.5))
			e.idle(300 * time.Millisecond)
			if st.sel != "title" {
				t.Fatalf("picked %q", st.sel)
			}
			shot(t, tt, name("p3-picked"))
			// A marquee picks a region instead.
			tt.Press(ov.X+ov.W*0.5, ov.Y+ov.H*0.6)
			tt.Move(ov.X+ov.W*0.8, ov.Y+ov.H*0.9)
			e.idle(50 * time.Millisecond)
			tt.Release(ov.X+ov.W*0.8, ov.Y+ov.H*0.9)
			e.idle(300 * time.Millisecond)
			if st.sel != "" || st.region == nil || st.region.w < 3 {
				t.Fatalf("region pick: sel %q region %+v", st.sel, st.region)
			}
			shot(t, tt, name("p4-region"))

			// Ask for a change: the pick goes to the thread.
			tt.Type("Make this area a chart")
			e.idle(100 * time.Millisecond)
			tt.Key(ui.Cmd, ui.KeyEnter)
			e.wait(t, "picked message", func() bool {
				ts := a.states[e.id]
				if ts == nil || ts.data == nil {
					return false
				}
				for _, m := range ts.data.Messages {
					for _, p := range m.Message.Parts {
						if m.Message.Role == "user" && strings.Contains(p.Text, "<picked-element>") &&
							strings.Contains(p.Text, `requested change: "Make this area a chart"`) &&
							strings.Contains(p.Text, "- presentation id: c1-deck") {
							return true
						}
					}
				}
				return false
			})
			if st.region != nil {
				t.Fatal("the pick stayed after sending")
			}
			// Escape leaves design mode before it would stop the run.
			a.generating[e.id] = true
			tt.Key(0, ui.KeyEscape)
			e.idle(200 * time.Millisecond)
			if st.design {
				t.Fatal("Escape did not leave design mode")
			}
		})
	}
}
