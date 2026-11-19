package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// fileTreeFixture opens the Files tab of a workspace holding src/ and
// readme.md.
func fileTreeFixture(t *testing.T, a *App) (*ui.Tester, *artState, func()) {
	t.Helper()
	tt := ui.NewTester(a.View, 1300, 800)
	frames := func() {
		for i := 0; i < 4; i++ {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	s := a.artS()
	s.wsID, s.threadID = "w1", a.current
	a.artOpen(artTabFiles)
	frames()
	s.files.tree = []*api.ArtFileNode{
		{Name: "src", Path: "src", Type: "directory", Children: []*api.ArtFileNode{{Name: "util.ts", Path: "src/util.ts", Type: "file"}}},
		{Name: "readme.md", Path: "readme.md", Type: "file"},
	}
	s.files.loaded = true
	frames()
	return tt, s, frames
}

// A right-click on a row's name opens the row's menu (WSFcloud: the file
// tree's menu sometimes would not open). The name is Unselectable, and an
// Unselectable element ended mygo's search for a menu, so only the row's
// icon and padding opened it.
func TestFileTreeRightClickOnNameOpensMenu(t *testing.T) {
	a, _ := liveApp()
	tt, _, frames := fileTreeFixture(t, a)
	for _, name := range []string{"readme.md", "src"} {
		if err := tt.RightClick(name); err != nil {
			t.Fatal(err)
		}
		frames()
		if m := tt.Menu(); !slices.Contains(m, "Rename") {
			t.Fatalf("right-click on %q's name: menu %v, want the row's", name, m)
		}
		tt.CloseMenu()
	}
	// A folder's menu makes a file or a folder in it; a file's neither.
	if err := tt.RightClick("src"); err != nil {
		t.Fatal(err)
	}
	frames()
	if m := tt.Menu(); !slices.Contains(m, "New File") || !slices.Contains(m, "New Folder") {
		t.Fatalf("folder menu %v lacks New File / New Folder", m)
	}
	tt.CloseMenu()
	if err := tt.RightClick("readme.md"); err != nil {
		t.Fatal(err)
	}
	frames()
	if m := tt.Menu(); slices.Contains(m, "New File") {
		t.Fatalf("file menu %v offers New File", m)
	}
	tt.CloseMenu()
	// The empty space under the rows has the root's menu.
	r, ok := tt.Find("readme.md")
	if !ok {
		t.Fatal("no readme.md row")
	}
	tt.RightClickAt(r.X+r.W/2, r.Y+200)
	frames()
	if m := tt.Menu(); !slices.Contains(m, "New File") || !slices.Contains(m, "New Folder") || slices.Contains(m, "Rename") {
		t.Fatalf("empty-space menu %v, want New File and New Folder", m)
	}
	tt.CloseMenu()
}

// New File in a folder's menu asks a name, creates the empty file there
// (files/touch), and selects and opens it; one already there is an error,
// not opened.
func TestFileTreeNewFile(t *testing.T) {
	var mu sync.Mutex
	var touched []string
	exists := map[string]bool{"src/util.ts": true}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/workspaces/w1/files/touch":
			var b struct {
				FilePath string `json:"filePath"`
			}
			json.NewDecoder(r.Body).Decode(&b)
			mu.Lock()
			touched = append(touched, b.FilePath)
			created := !exists[b.FilePath]
			exists[b.FilePath] = true
			mu.Unlock()
			json.NewEncoder(w).Encode(map[string]any{"created": created})
		case r.Method == http.MethodGet && r.URL.Path == "/api/workspaces/w1/files":
			w.Write([]byte(`{"files":[{"name":"src","path":"src","type":"directory","children":[{"name":"main.go","path":"src/main.go","type":"file"},{"name":"util.ts","path":"src/util.ts","type":"file"}]},{"name":"readme.md","path":"readme.md","type":"file"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/workspaces/w1/files/src/main.go":
			w.Write([]byte(`{"content":"","size":0}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	a, _ := liveApp()
	a.client = api.NewClient(srv.URL)
	tt, s, frames := fileTreeFixture(t, a)
	st := &s.files

	create := func(name string) {
		t.Helper()
		if err := tt.RightClick("src"); err != nil {
			t.Fatal(err)
		}
		frames()
		if err := tt.ChooseMenuItem("New File"); err != nil {
			t.Fatal(err)
		}
		frames()
		if !st.mkdirOpen || !st.mkdirFile || st.mkdirDir != "src" || !tt.HasText("New File") {
			t.Fatalf("New File dialog: open %v file %v dir %q", st.mkdirOpen, st.mkdirFile, st.mkdirDir)
		}
		tt.Type(name)
		frames()
		if st.mkdirVal != name {
			t.Fatalf("typed %q, the name field has %q", name, st.mkdirVal)
		}
		if err := tt.Click("Create"); err != nil {
			t.Fatal(err)
		}
		frames()
	}
	wait := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
			time.Sleep(10 * time.Millisecond)
			frames()
		}
	}

	create("main.go")
	wait("the new file selected", func() bool { return st.selected == "src/main.go" })
	mu.Lock()
	got := slices.Clone(touched)
	mu.Unlock()
	if !slices.Equal(got, []string{"src/main.go"}) {
		t.Fatalf("touched %v, want [src/main.go]", got)
	}
	wait("the new file open", func() bool { return st.view.path == "src/main.go" && !st.view.loading })
	if !st.expanded["src"] {
		t.Fatal("the folder the file went in stayed closed")
	}
	wait("its row", func() bool { _, ok := tt.Find("main.go"); return ok })

	// A name already there: told so, and the file shown stays.
	create("util.ts")
	wait("the second touch", func() bool { mu.Lock(); defer mu.Unlock(); return len(touched) == 2 })
	frames()
	if st.selected != "src/main.go" || st.view.path != "src/main.go" {
		t.Fatalf("an existing name changed the selection to %q (view %q)", st.selected, st.view.path)
	}
}
