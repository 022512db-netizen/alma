package app

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// t3p3Posted runs a's posted UI work on the test's goroutine.
func t3p3Posted(a *App) chan func() {
	ch := make(chan func(), 64)
	a.post = func(fn func()) { ch <- fn }
	return ch
}

func t3p3Drain(t *testing.T, ch chan func()) {
	t.Helper()
	select {
	case fn := <-ch:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("no UI work posted")
	}
}

func t3p3Bool(b bool) *bool { return &b }

// The × of a terminal tab: an idle shell closes at once; a running
// program, or a server that cannot tell, asks first; Cancel keeps it,
// Close Terminal kills it; the setting off closes without asking.
func TestTermCloseAsks(t *testing.T) {
	prev := artTermSessionsFn
	defer func() { artTermSessionsFn = prev }()
	var rows []api.ArtTerminalSession
	var fetchErr error
	artTermSessionsFn = func(*api.Client, context.Context, string) ([]api.ArtTerminalSession, error) {
		return rows, fetchErr
	}
	setup := func() (*App, *artState, chan func()) {
		a := New()
		ch := t3p3Posted(a)
		a.client = api.NewClient("http://127.0.0.1:1")
		s := &artState{threadID: "t1"}
		s.term.sessions = []*artTermSession{{id: "s1", name: "Terminal 1"}, {id: "s2", name: "Terminal 2"}}
		s.term.active = "s2"
		return a, s, ch
	}

	// Idle: closes without a question.
	rows = []api.ArtTerminalSession{{ID: "s1", Busy: t3p3Bool(false)}}
	a, s, ch := setup()
	a.artTermAskClose(s, "s1")
	t3p3Drain(t, ch)
	if s.term.find("s1") != nil || s.term.close.id != "" {
		t.Fatalf("idle shell: sessions %d, asked %q", len(s.term.sessions), s.term.close.id)
	}

	// Busy: asks, naming the program; Cancel keeps it.
	rows = []api.ArtTerminalSession{{ID: "s1", Busy: t3p3Bool(true), Process: "vite"}}
	a, s, ch = setup()
	a.artTermAskClose(s, "s1")
	a.artTermAskClose(s, "s1") // a second click while asking: one fetch
	t3p3Drain(t, ch)
	select {
	case <-ch:
		t.Fatal("a second click fetched again")
	case <-time.After(50 * time.Millisecond):
	}
	if s.term.close.id != "s1" || s.term.close.process != "vite" || s.term.find("s1") == nil {
		t.Fatalf("busy: %+v", s.term.close)
	}
	s.term.close.id = "" // Cancel
	if s.term.find("s1") == nil {
		t.Fatal("cancel closed it")
	}

	// A server that cannot tell (Windows), or a failed fetch: closes at once.
	for _, tc := range []struct {
		name string
		rows []api.ArtTerminalSession
		err  error
	}{
		{"unknown", []api.ArtTerminalSession{{ID: "s1"}}, nil},
		{"missing", nil, nil},
		{"error", nil, errors.New("down")},
	} {
		rows, fetchErr = tc.rows, tc.err
		a, s, ch = setup()
		a.artTermAskClose(s, "s1")
		t3p3Drain(t, ch)
		if s.term.find("s1") != nil || s.term.close.id != "" {
			t.Fatalf("%s: not closed at once: %+v", tc.name, s.term.close)
		}
	}
	fetchErr = nil

	// The setting off: closes at once, without a fetch.
	rows = []api.ArtTerminalSession{{ID: "s1", Busy: t3p3Bool(true), Process: "vite"}}
	a, s, ch = setup()
	a.settingsTree = map[string]any{"terminal": map[string]any{"confirmClose": false}}
	a.artTermAskClose(s, "s1")
	if s.term.find("s1") != nil {
		t.Fatal("setting off: still open")
	}
	select {
	case <-ch:
		t.Fatal("setting off: fetched")
	case <-time.After(50 * time.Millisecond):
	}
}

// TestT3Port3Shots writes, light and dark, the dock's terminal asking
// before it closes a running dev server, and the setting under User
// Interface → Advanced, into $ALMA_T3PORT3_SHOTS; without it the test only
// draws them.
func TestT3Port3Shots(t *testing.T) {
	dir := os.Getenv("ALMA_T3PORT3_SHOTS")
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/terminal/sessions":
			w.Write([]byte(`{"sessions":[{"id":"s1","workspaceId":"w1","threadId":"t1","name":"Terminal 1","createdAt":"2026-11-17T00:00:00Z","busy":true,"process":"vite"},` +
				`{"id":"s2","workspaceId":"w1","threadId":"t1","name":"Terminal 2","createdAt":"2026-11-17T00:00:00Z","busy":false}]}`))
		case strings.HasPrefix(r.URL.Path, "/api/workspaces/w1") && strings.Count(r.URL.Path, "/") == 3:
			w.Write([]byte(`{"id":"w1","path":"/Users/me/orbit","name":"orbit","isTemporary":false,"showInList":true}`))
		case r.URL.Path == "/api/threads/t1":
			w.Write([]byte(`{"id":"t1","title":"Hello","workspaceId":"w1","messages":[]}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	run := func(tt *ui.Tester, n int) {
		for i := 0; i < n; i++ {
			time.Sleep(2 * time.Millisecond)
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
	}
	save := func(tt *ui.Tester, name string) {
		if dir == "" {
			return
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".png"), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []string{"light", "dark"} {
		a, ts := ctScene(true)
		ws := "w1"
		a.threads[0].WorkspaceID = &ws
		ts.data.Thread.WorkspaceID = &ws
		a.client = api.NewClient(srv.URL)
		a.sidebarMode = "project"
		a.settingsTree = map[string]any{"general": map[string]any{"theme": mode}}
		a.themeSetting = mode
		s := a.artS()
		s.lastCurrent = a.current
		s.wsID, s.threadID = "w1", "t1"
		a.artSetTab(artTabTerminal)
		a.artSetOpen(true)
		tt := ui.NewTester(a.View, 1280, 760)
		tt.SetScale(2)
		tt.SetDark(mode == "dark")
		deadline := time.Now().Add(5 * time.Second)
		for len(s.term.sessions) < 2 && time.Now().Before(deadline) {
			run(tt, 10)
		}
		if len(s.term.sessions) < 2 {
			t.Fatalf("%s: terminals not loaded: %v", mode, tt.Texts())
		}
		s.term.active = "s1"
		run(tt, 60)
		tab, ok := tt.Find("Terminal 1")
		if !ok {
			t.Fatalf("%s: no terminal tab: %v", mode, tt.Texts())
		}
		tt.Move(tab.X+tab.W/2, tab.Y+tab.H/2)
		run(tt, 20)
		x, ok := tt.Find("Close terminal")
		if !ok {
			t.Fatalf("%s: no close button on the hovered tab", mode)
		}
		tt.ClickAt(x.X+x.W/2, x.Y+x.H/2)
		for s.term.close.id == "" && time.Now().Before(deadline.Add(5*time.Second)) {
			run(tt, 10)
		}
		run(tt, 60)
		if !tt.HasText("Close terminal?") || !tt.HasText("“vite” is still running in “Terminal 1”. Closing the terminal stops it.") {
			t.Fatalf("%s: no question: %v", mode, tt.Texts())
		}
		save(tt, "term-close-ask-"+mode)
		cancel, ok := tt.Find("Cancel")
		if !ok {
			t.Fatalf("%s: no Cancel", mode)
		}
		tt.ClickAt(cancel.X+cancel.W/2, cancel.Y+cancel.H/2)
		run(tt, 60)
		if s.term.close.id != "" || s.term.find("s1") == nil {
			t.Fatalf("%s: cancel: %+v", mode, s.term.close)
		}

		// The setting, under User Interface → Advanced.
		b := New()
		b.client = api.NewClient(srv.URL)
		b.settingsTree = map[string]any{"general": map[string]any{"theme": "system"}}
		b.themeSetting = "system"
		b.showSettings("ui", "settings-ui-confirm-close")
		st := ui.NewTester(b.SettingsView, 980, 900)
		st.SetScale(2)
		st.SetDark(mode == "dark")
		run(st, 120)
		if !st.HasText("Ask before closing a running terminal") {
			t.Fatalf("%s: no setting row: %q", mode, st.Texts())
		}
		save(st, "setting-term-confirm-"+mode)
	}
}

// Changed files sort by kind from their path alone; a breakdown shows only
// when more than one kind changed.
func TestChangeKinds(t *testing.T) {
	for path, want := range map[string]int{
		"src/app/main.go":                   chgCode,
		"src/Latest.java":                   chgCode,
		"src/latest/route.ts":               chgCode,
		"src/generator/index.ts":            chgCode,
		"src/mockingbird.ts":                chgCode,
		"requirements.txt":                  chgCode,
		"llms.txt":                          chgCode,
		"src/pages/Chat.test.tsx":           chgTests,
		"internal/app/ux61_t3port3_test.go": chgTests,
		"tests/helpers.py":                  chgTests,
		"app/src/FooTest.kt":                chgTests,
		"cypress/integration/login.cy.ts":   chgTests,
		"src/components/Button.stories.tsx": chgTests,
		"server/conftest.py":                chgTests,
		"server/test_api.py":                chgTests,
		"spec/models/user_spec.rb":          chgTests,
		"pkg/testdata/in.json":              chgMocks,
		"src/__snapshots__/x.ts.snap":       chgMocks,
		"src/api.mock.ts":                   chgMocks,
		"src/fixtures/user.json":            chgMocks,
		"src/mockData.ts":                   chgMocks,
		"pnpm-lock.yaml":                    chgGenerated,
		"go.sum":                            chgGenerated,
		"Cargo.lock":                        chgGenerated,
		"api/v1/svc.pb.go":                  chgGenerated,
		"web/public/app.min.js":             chgGenerated,
		"src/__generated__/schema.ts":       chgGenerated,
		"tests/__generated__/x.test.ts":     chgGenerated,
		"README.md":                         chgDocs,
		`docs\guide.mdx`:                    chgDocs,
		"docs/CHANGELOG.markdown":           chgDocs,
		"notes.txt":                         chgDocs,
	} {
		if got := chgKindOf(path); got != want {
			t.Errorf("%s: kind %d, want %d", path, got, want)
		}
	}
	b := chgSummarize([]hdcChangedFile{
		{path: "a.go", add: 3, del: 1}, {path: "a_test.go", add: 10}, {path: "b.go", add: 1, del: 1},
	})
	if b[chgCode].add != 4 || b[chgCode].del != 2 || b[chgTests].add != 10 || !b.mixed() {
		t.Fatalf("breakdown %+v", b)
	}
	if one := chgSummarize([]hdcChangedFile{{path: "a.go", add: 1}, {path: "b.go", del: 2}}); one.mixed() {
		t.Fatal("one kind counted as mixed")
	}
}
