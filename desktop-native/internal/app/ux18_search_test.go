package app

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func psTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.go", "package a\n\nfunc Hello() {}\n")
	write("sub/b.txt", "hello world\r\nHELLO\n")
	write("node_modules/x.js", "hello\n")
	write(".cache/y", "hello\n")
	write("bin.dat", "hello\x00\n")
	return root
}

func psFound(r psResult) string {
	var out []string
	for _, m := range r.matches {
		out = append(out, m.path+":"+strconv.Itoa(m.line)+":"+m.text[m.start:m.end])
	}
	return strings.Join(out, " ")
}

// The search outside a repository leaves out dependency and dot folders
// and binary files; the options shape the expression.
func TestUx18Search(t *testing.T) {
	root := psTree(t)
	for _, tc := range []struct {
		q            string
		cs, word, re bool
		want         string
	}{
		{q: "hello", want: "a.go:3:Hello sub/b.txt:1:hello sub/b.txt:2:HELLO"},
		{q: "hello", cs: true, want: "sub/b.txt:1:hello"},
		{q: "hell", word: true, want: ""},
		{q: "H.LLO", cs: true, re: true, want: "sub/b.txt:2:HELLO"},
		{q: "H.LLO", cs: true, want: ""},
	} {
		rx, err := psCompile(tc.q, tc.cs, tc.word, tc.re)
		if err != nil {
			t.Fatal(err)
		}
		if got := psFound(psSearch(context.Background(), root, rx)); got != tc.want {
			t.Errorf("%q cs=%v word=%v re=%v: %q, want %q", tc.q, tc.cs, tc.word, tc.re, got, tc.want)
		}
	}
	if _, err := psCompile("(", false, false, true); err == nil {
		t.Error("( compiled")
	}
	rows := psRows([]psMatch{{path: "a"}, {path: "a"}, {path: "b"}})
	if len(rows) != 5 || !rows[0].header || rows[0].count != 2 || !rows[3].header || rows[3].count != 1 {
		t.Errorf("rows %+v", rows)
	}
	long := strings.Repeat("x", 500) + "needle" + strings.Repeat("y", 900)
	text, s, e := psClip(long, 500, 506)
	if text[s:e] != "needle" || len(text) > 2*psMaxLine+10 {
		t.Errorf("clip: %d bytes, match %q", len(text), text[s:e])
	}
	if text, s, e := psClip("\t\tfoo bar", 6, 9); text != "foo bar" || text[s:e] != "bar" {
		t.Errorf("indent: %q %d %d", text, s, e)
	}
}

// ⌘⇧F opens the search over the chat's workspace; typing searches, ↓
// and Enter open the second match in Files at its line.
func TestUx18SearchDialog(t *testing.T) {
	root := psTree(t)
	a, _ := liveApp()
	w := a.cmpWs()
	w.list = []api.CmpWorkspace{{ID: "w1", Name: "proj", Path: root}}
	w.at = time.Now()
	wid := "w1"
	for i := range a.threads {
		if a.threads[i].ID == a.current {
			a.threads[i].WorkspaceID = &wid
		}
	}
	tt := ui.NewTester(a.View, 1300, 800)
	frames := func() {
		for i := 0; i < 3; i++ {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	frames()
	if !a.ps.open || a.ps.root != root {
		t.Fatalf("⌘⇧F: open %v root %q (%s)", a.ps.open, a.ps.root, a.ps.unavailable)
	}
	tt.Type("hello")
	frames()
	for end := time.Now().Add(5 * time.Second); a.ps.pending || len(a.ps.res.matches) == 0; {
		if time.Now().After(end) {
			t.Fatalf("no results: pending %v %+v", a.ps.pending, a.ps.res)
		}
		time.Sleep(20 * time.Millisecond)
		tt.Frame()
	}
	if got := len(a.ps.res.matches); got != 3 || a.ps.res.files != 2 {
		t.Fatalf("%d matches in %d files", got, a.ps.res.files)
	}
	tt.Frame() // the results may have come after the loop's last frame
	if _, ok := tt.Find("3 results in 2 files"); !ok {
		t.Fatalf("no summary: %q", tt.Texts())
	}
	if dir := os.Getenv("UX18_SHOT"); dir != "" {
		tt.SetDark(os.Getenv("UX18_DARK") != "")
		frames()
		if f, err := os.Create(filepath.Join(dir, "ps.png")); err == nil {
			_ = png.Encode(f, tt.Image())
			f.Close()
		}
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	frames()
	st := &a.artS().files
	if a.ps.open || !a.artS().open || a.artS().tab != artTabFiles || st.gotoLine != 1 || !strings.HasSuffix(st.gotoPath, "sub/b.txt") {
		t.Fatalf("Enter: search open %v dock %v tab %q goto %q:%d", a.ps.open, a.artS().open, a.artS().tab, st.gotoPath, st.gotoLine)
	}

	// ⌘⇧F again brings the last query back, chosen; ⌘⇧F closes it.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	frames()
	if !a.ps.open || a.ps.query != "hello" {
		t.Fatalf("reopened: %v %q", a.ps.open, a.ps.query)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	frames()
	if a.ps.open {
		t.Fatal("⌘⇧F did not close it")
	}

	// The palette lists it too, over a chat with a workspace.
	a.openPalette()
	frames()
	tt.Type("search in project")
	frames()
	tt.Key(0, ui.KeyEnter)
	frames()
	if a.pal.open || !a.ps.open {
		t.Fatalf("palette: open %v, search %v", a.pal.open, a.ps.open)
	}
}
