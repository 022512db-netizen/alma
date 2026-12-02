package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Files dragged from Finder onto the Files tree upload into the folder
// they were dropped on, a dropped folder with what is in it, through
// POST /api/workspaces/:id/files-upload (Discord: starryard).
func TestArtDropUploadsIntoFolder(t *testing.T) {
	src := t.TempDir()
	write := func(rel, body string) string {
		p := filepath.Join(src, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	one := write("notes.md", "# hi")
	write("site/index.html", "<p>x</p>")
	write("site/css/a.css", "a{}")
	write("site/.DS_Store", "junk")
	if err := os.MkdirAll(filepath.Join(src, "site", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	// "docs/site" is in the tree already: the folder goes in as "site 2".
	tree := []*api.ArtFileNode{{Path: "docs", Type: "directory", Children: []*api.ArtFileNode{{Path: "docs/site", Type: "directory"}}}}
	jobs, err := artDropJobs("docs", []string{one, filepath.Join(src, "site")}, func(rel string) bool { return artTreeHas(tree, rel) })
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	got := map[string]string{}
	var mkdirs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/workspaces/w1/files-upload":
			if ct := r.Header.Get("Content-Type"); ct != "application/octet-stream" {
				t.Errorf("Content-Type = %q", ct)
			}
			b, _ := io.ReadAll(r.Body)
			p := r.URL.Query().Get("path")
			if r.URL.Query().Get("unique") == "1" {
				p += "!unique"
			}
			got[p] = string(b)
			w.Write([]byte(`{"success":true,"path":"` + r.URL.Query().Get("path") + `"}`))
		case "/api/workspaces/w1/files/mkdir":
			b, _ := io.ReadAll(r.Body)
			mkdirs = append(mkdirs, string(b))
			w.Write([]byte(`{"success":true}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &api.Client{Base: srv.URL, HTTP: srv.Client()}
	var done []string
	if err := artRunDrop(context.Background(), c, "w1", jobs, func(rel string) { done = append(done, rel) }); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"docs/notes.md!unique":   "# hi",
		"docs/site 2/index.html": "<p>x</p>",
		"docs/site 2/css/a.css":  "a{}",
	}
	if len(got) != len(want) {
		t.Fatalf("uploads = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("upload %q = %q, want %q (all %v)", k, got[k], v, got)
		}
	}
	if len(mkdirs) != 1 || mkdirs[0] != `{"dirPath":"docs/site 2/empty"}` {
		t.Fatalf("mkdirs = %v", mkdirs)
	}
	sort.Strings(done)
	if len(done) != 4 {
		t.Fatalf("done = %v", done)
	}
	if top := artDropTop("docs", "docs/site 2/css/a.css"); top != "docs/site 2" {
		t.Fatalf("artDropTop = %q", top)
	}
	if top := artDropTop("", "notes 2.md"); top != "notes 2.md" {
		t.Fatalf("artDropTop root = %q", top)
	}
}

func TestArtDropRefusesBigFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "big.bin")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(artDropMaxBytes + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := artDropJobs("", []string{p}, nil); err == nil {
		t.Fatal("a file over 100 MB was accepted")
	}
}
