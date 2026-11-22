package app

// An atomic save (a temp file renamed over the open file) can reach the
// watcher as an unlink of the path, and a tree built mid-save leaves the
// file out. Neither is proof the file is gone: the view asks the server
// and reloads, and says "missing" only on a 404 (Discord: WSFcloud).

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestArtFileAtomicSaveNotMissing(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("notes.md", "# v1\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		const pre = "/api/workspaces/w1/files/"
		if !strings.HasPrefix(r.URL.Path, pre) {
			json.NewEncoder(w).Encode(map[string]any{})
			return
		}
		rel := strings.TrimPrefix(r.URL.Path, pre)
		b, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			w.WriteHeader(404)
			json.NewEncoder(w).Encode(map[string]string{"error": "File not found"})
			return
		}
		json.NewEncoder(w).Encode(api.ArtFileContent{Content: string(b), Language: "markdown", Path: rel, Size: int64(len(b))})
	}))
	defer srv.Close()

	a, _ := liveApp()
	a.client = api.NewClient(srv.URL)
	tt := ui.NewTester(a.View, 1300, 800)
	frames := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(2)
	s := a.artS()
	s.wsID, s.threadID = "w1", a.current
	v := &s.files.view
	wait := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out: %s (missing=%v content=%v)", what, v.missing, v.content)
			}
			time.Sleep(5 * time.Millisecond)
			frames(1)
		}
	}
	content := func() string {
		if v.content == nil {
			return ""
		}
		return v.content.Content
	}
	a.artLoadFile(s, "notes.md", false)
	wait("first load", func() bool { return content() == "# v1\n" })

	// The save: temp file, renamed over the path; the watcher says unlink.
	write("notes.md.tmp", "# v2\n")
	if err := os.Rename(filepath.Join(dir, "notes.md.tmp"), filepath.Join(dir, "notes.md")); err != nil {
		t.Fatal(err)
	}
	a.artFileChanged("notes.md", "unlink")
	if v.missing {
		t.Fatal("an unlink alone showed the file as missing")
	}
	wait("reload after the save", func() bool { return content() == "# v2\n" })
	if v.missing {
		t.Fatal("missing after the save")
	}

	// A tree without the file (capped, or built mid-save) is not proof either.
	write("notes.md", "# v3\n")
	a.artSetTree(s, []*api.ArtFileNode{{Name: "other.md", Path: "other.md", Type: "file"}})
	if v.missing {
		t.Fatal("a tree without the file showed it as missing")
	}
	wait("reload after the tree", func() bool { return content() == "# v3\n" })

	// Really gone: missing.
	if err := os.Remove(filepath.Join(dir, "notes.md")); err != nil {
		t.Fatal(err)
	}
	a.artFileChanged("notes.md", "unlink")
	wait("missing once deleted", func() bool { return v.missing })
}
