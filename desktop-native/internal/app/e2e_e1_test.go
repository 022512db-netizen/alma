//go:build e2e

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestE2EE1Session: the browser tabs live in the dock's own record
// (alma:artifact-dock-sessions) and an old alma:c4-browser-sessions record
// is folded in and its key dropped.
func TestE2EE1Session(t *testing.T) {
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	e := artE2ESetup(t, false)
	a := e.a

	// Migration.
	artPrefSet(c4SessionsKey, map[string]c4Session{
		"old-thread": {WorkspaceID: "ws-old", BrowserTabs: []c4SessionTab{{URL: "https://old.test/", Title: "Old", Pinned: true}}, ActiveBrowserTab: 0, SavedAt: 5},
	})
	if rec, ok := c4ReadSessions()["old-thread"]; !ok || len(rec.BrowserTabs) != 1 || rec.BrowserTabs[0].URL != "https://old.test/" || !rec.BrowserTabs[0].Pinned {
		t.Fatalf("migrated read: %v %+v", ok, rec)
	}
	if rec, ok := c1ArtReadSessions()["old-thread"]; !ok || rec.WorkspaceID != "ws-old" || len(rec.BrowserTabs) != 1 || rec.ActiveBrowserTab != 0 {
		t.Fatalf("migrated dock record: %v %+v", ok, rec)
	}
	var old map[string]c4Session
	if artPrefGet(c4SessionsKey, &old) {
		t.Fatalf("old key still there: %+v", old)
	}

	// The tabs saved into the dock's record, with its tab.
	e.wait(t, "dock ready", a.artReady)
	a.artSetTab(artTabPreview)
	a.artSetOpen(true)
	e.idle(800 * time.Millisecond)
	s := a.artS()
	w := a.bpWorkspace(s.wsID)
	t1 := a.bpOpenURL(w, "https://example.com/", "user")
	t1.title = "Example"
	t2 := a.bpOpenURL(w, "https://example.org/agent", "agent")
	w.active = t2.id
	e.idle(800 * time.Millisecond)
	rec, ok := c1ArtReadSessions()[e.id]
	if !ok || rec.WorkspaceID != s.wsID || rec.ActiveTab != artTabPreview || len(rec.BrowserTabs) != 2 || rec.ActiveBrowserTab != 1 || rec.BrowserTabs[0].Title != "Example" {
		t.Fatalf("dock record: %v %+v", ok, rec)
	}
	// A tab change keeps the browser tabs (one writer does not clobber the other).
	a.artSetTab(artTabFiles)
	e.idle(800 * time.Millisecond)
	if rec := c1ArtReadSessions()[e.id]; rec.ActiveTab != artTabFiles || len(rec.BrowserTabs) != 2 {
		t.Fatalf("after tab change: %+v", rec)
	}
	if artPrefGet(c4SessionsKey, &old) {
		t.Fatal("the browser half wrote its own key")
	}
	// Closing the dock on the thread forgets it.
	a.artSetOpen(false)
	e.idle(800 * time.Millisecond)
	if _, ok := c1ArtReadSessions()[e.id]; ok {
		t.Fatal("record kept after close")
	}
}

// TestE2EE1Surface: a mention's browser action opens a NEW tab (active,
// dock on Browser); its files action opens the referenced file.
func TestE2EE1Surface(t *testing.T) {
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	e := artE2ESetup(t, false)
	a := e.a
	e.wait(t, "dock ready", a.artReady)
	a.artSetOpen(true)
	a.artSetTab(artTabFiles)
	e.idle(600 * time.Millisecond)
	s := a.artS()
	w := a.bpWorkspace(s.wsID)
	first := a.bpOpenURL(w, "https://keep.test/", "user")
	n := len(w.tabs)
	act := api.ArtRefSurfaceAction{Surface: "browser", Params: map[string]any{"url": "https://example.com/a"}}
	a.e1MentionSurface(s, act, &api.ArtResolvedRef{Kind: "url"})
	e.idle(400 * time.Millisecond)
	if len(w.tabs) != n+1 || w.activeTab() == nil || w.activeTab().url != "https://example.com/a" || first.url != "https://keep.test/" {
		t.Fatalf("browser surface: %d tabs (was %d), active %+v, first %q", len(w.tabs), n, w.activeTab(), first.url)
	}
	if !s.open || s.tab != artTabPreview {
		t.Fatalf("dock %v on %q", s.open, s.tab)
	}
	a.e1MentionSurface(s, act, &api.ArtResolvedRef{Kind: "url"})
	if len(w.tabs) != n+2 {
		t.Fatalf("a second open appends again: %d", len(w.tabs))
	}

	pl, _ := json.Marshal(map[string]any{"relativePath": "README.md", "absolutePath": filepath.Join(e.ws, "README.md"), "workspaceId": s.wsID})
	fact := api.ArtRefSurfaceAction{Surface: "files", Params: map[string]any{"filePath": "README.md", "workspaceId": s.wsID}}
	a.e1MentionSurface(s, fact, &api.ArtResolvedRef{Kind: "file", Payload: pl, URI: "file:README.md"})
	e.idle(600 * time.Millisecond)
	if s.tab != artTabFiles || (s.files.pending != "README.md" && s.files.selected != "README.md") {
		t.Fatalf("files surface: tab %q pending %q selected %q", s.tab, s.files.pending, s.files.selected)
	}
}

// TestE2EE1Term: the terminal's colours come from the app palette and the
// theme's base16, black = bg in dark, white = fg, bright white #ffffff.
func TestE2EE1Term(t *testing.T) {
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	e := artE2ESetup(t, false)
	a := e.a
	for _, p := range []*theme.Palette{theme.Light(), theme.Dark()} {
		th := a.e1TermTheme(p)
		if th.bg != p.Background || th.fg != p.Foreground {
			t.Fatalf("dark=%v bg/fg %v %v", p.Dark, th.bg, th.fg)
		}
		if th.ansi[7] != p.Foreground || th.ansi[15] != ui.Hex("#ffffff") {
			t.Fatalf("dark=%v white %v brightWhite %v", p.Dark, th.ansi[7], th.ansi[15])
		}
		black := ui.Hex("#000000")
		if p.Dark {
			black = p.Background
		}
		if th.ansi[0] != black {
			t.Fatalf("dark=%v black %v", p.Dark, th.ansi[0])
		}
	}
}

// TestE2EE1Ppt: a design-mode pick is sent through the composer's submit
// and the composer cleared; with no model it is staged with a toast.
func TestE2EE1Ppt(t *testing.T) {
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	e := artE2ESetup(t, false)
	a := e.a
	st := a.c1ArtPpt()
	st.sel, st.note = "el-1", "make it blue"
	a.draft[e.id] = "half typed"
	a.e1PptSubmit(st, "Edit slide 1: make it blue", st.note)
	if st.sel != "" || st.note != "" {
		t.Fatalf("pick not cleared: %+v", st.sel)
	}
	if a.draft[e.id] != "" {
		t.Fatalf("composer not cleared: %q", a.draft[e.id])
	}
	e.settle(t, "sent", func() bool {
		ts := a.states[e.id]
		if ts == nil || ts.data == nil {
			return false
		}
		for _, m := range ts.data.Messages {
			for _, p := range m.Message.Parts {
				if strings.Contains(p.Text, "Edit slide 1: make it blue") {
					return true
				}
			}
		}
		return false
	})

	// No model: staged in a new chat's composer.
	cur, dm, mods := a.current, a.defaultModel, a.models
	a.current, a.defaultModel, a.draftModel, a.models = "", "", "", nil
	if a.pickModel() != "" {
		t.Skip("a model is still picked")
	}
	st.sel, st.note = "el-2", "bigger"
	a.e1PptSubmit(st, "content", "bigger")
	if a.draft[""] != "bigger" || st.sel != "" {
		t.Fatalf("staged %q sel %q", a.draft[""], st.sel)
	}
	if len(a.toasts) == 0 || a.toasts[0].title != "Select a model first, then send your edits." {
		t.Fatalf("toast %+v", a.toasts)
	}
	a.current, a.defaultModel, a.models = cur, dm, mods
}

// TestE2EE1MentionThread: a thread's inspector page shows its facts and
// its recent conversation.
func TestE2EE1MentionThread(t *testing.T) {
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	e := artE2ESetup(t, false)
	a := e.a
	if !a.cmpSubmit(e.id, "Hello from the mention test") {
		t.Fatal("submit")
	}
	e.settle(t, "reply", func() bool {
		ts := a.states[e.id]
		return ts != nil && ts.data != nil && len(ts.data.Messages) >= 2 && !a.generating[e.id]
	})
	pl, _ := json.Marshal(map[string]any{"model": "fake:fake-1", "messageCount": 2, "updatedAt": time.Now().UTC().Format(time.RFC3339), "workspacePath": e.ws})
	r := &api.ArtResolvedRef{Kind: "thread", ID: e.id, URI: "thread:" + e.id, Title: "Dock demo", Payload: pl, Exists: true}
	view := func(c *ui.Context) {
		p := a.palette(c)
		ui.Column(c).Fill().Padding(13).Background(p.Background).Children(func() {
			a.e1MentionActions(c, p, a.artS(), r)
		})
	}
	tt := ui.NewTester(view, 420, 700)
	tt.SetScale(2)
	deadline := time.Now().Add(20 * time.Second)
	for !tt.HasText("Hello from the mention test") {
		if time.Now().After(deadline) {
			t.Fatalf("transcript not shown: %v", tt.Texts())
		}
		e.drain()
		tt.Advance(16 * time.Millisecond)
		time.Sleep(8 * time.Millisecond)
	}
	if !tt.HasText("You") || !tt.HasText(e.ws) {
		t.Fatalf("texts %v", tt.Texts())
	}
	found := false
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "fake-1 · 2 messages") {
			found = true
		}
	}
	if !found {
		t.Fatalf("facts missing: %v", tt.Texts())
	}
	shot(t, tt, "e1-mention-thread")
}

// TestE2EE1Annotate: the agent composer's AnnotateDialog over an attached
// screenshot: draw a region, label it, Add replaces the attachment and
// appends the words to the composer.
func TestE2EE1Annotate(t *testing.T) {
	e, _, _ := hdc2E2ESetup(t, false)
	tt := e.tt
	e.until(t, "idle transcript", func() bool { return tt.HasText("Run the tests") })
	st := e.a.hdcSt()
	ps := st.panes["local:p2"]
	if ps == nil {
		t.Fatal("no pane state for local:p2")
	}
	d := st.draft("local:p2")
	d.text = "Look"
	abs, _ := filepath.Abs(filepath.Join("testdata", "hdc2_shot.png"))
	if _, err := os.Stat(abs); err != nil {
		t.Fatal(err)
	}
	e.a.hdcAttachPaths(ps, d, []string{abs})
	e.until(t, "uploaded", func() bool { return len(d.atts) == 1 && d.atts[0].path != "" && d.atts[0].thumb != nil })
	oldID := d.atts[0].id
	e.a.e1AnnotateAtt(ps, d.atts[0])
	e.until(t, "dialog", func() bool {
		return tt.HasText("Annotate image") && tt.HasText("Draw on the image where you mean, then say what each spot is about")
	})
	e.idle(500 * time.Millisecond)
	shot(t, tt, "e1-annotate-open")
	hint, _ := tt.Find("Draw on the image where you mean, then say what each spot is about")
	cx, cy := hint.X+hint.W/2, hint.Y-90
	tt.Press(cx-60, cy-40)
	for i := 1; i <= 6; i++ {
		tt.Move(cx-60+float32(i)*20, cy-40+float32(i)*10)
		tt.Advance(16 * time.Millisecond)
	}
	tt.Release(cx+60, cy+20)
	e.idle(300 * time.Millisecond)
	an := e.a.e1AnnoS().an
	if an == nil || len(an.regions) != 1 {
		t.Fatalf("regions: %+v", an)
	}
	an.regions[0].label = "this button"
	e.idle(200 * time.Millisecond)
	shot(t, tt, "e1-annotate-marked")
	if err := tt.Click("Add to message"); err != nil {
		t.Fatal(err)
	}
	e.until(t, "applied", func() bool {
		return !e.a.e1AnnoS().open && len(d.atts) == 1 && d.atts[0].id != oldID && d.atts[0].path != ""
	})
	want := "Look\n\nMarks on the image (numbers match the regions):\n① this button"
	if d.text != want {
		t.Fatalf("draft %q", d.text)
	}
	e.idle(500 * time.Millisecond)
	shot(t, tt, "e1-annotate-done")
}
