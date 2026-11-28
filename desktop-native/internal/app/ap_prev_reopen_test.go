package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestApPrevReopenReloads: a Word file closed and opened again, or changed
// on disk while open, gets a new preview, read from disk again; only the
// render of the same load keeps it (Discord: Sloan — a reopened .docx showed
// its first version until docs//name.docx made it a new path).
func TestApPrevReopenReloads(t *testing.T) {
	a, _ := liveApp()
	s := &artState{wsID: "ws"}
	const f = "/Users/me/docs/report.docx"
	a.artLoadFile(s, f, false)
	v := &s.files.view
	pv := &apPrev{ws: s.wsID, path: v.path, kind: v.kind, view: v.seq}
	if apPrevStale(pv, s) {
		t.Fatal("the preview of this load is stale")
	}
	a.artCloseFile(s)
	a.artSelectFile(s, f)
	if v.path != f {
		t.Fatalf("reopened %q", v.path)
	}
	if !apPrevStale(pv, s) {
		t.Fatal("reopening the file kept the old preview")
	}
	pv.view = v.seq
	s.files.fileChanged(a, s, f, "change")
	if !apPrevStale(pv, s) {
		t.Fatal("a change on disk kept the old preview")
	}
}

// TestApFileNoStore: the file a preview page fetches is never cached.
func TestApFileNoStore(t *testing.T) {
	alma := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
		_, _ = io.WriteString(w, "docx")
	}))
	defer alma.Close()
	c := api.NewClient(alma.URL)
	s := &apServer{pages: map[string]string{}, dirs: map[string]string{}, client: func() *api.Client { return c }}
	srv := httptest.NewServer(http.HandlerFunc(s.file))
	defer srv.Close()
	s.base = srv.URL
	resp, err := http.Get(s.fileURL(alma.URL + "/api/files-abs-binary?path=x.docx"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if string(b) != "docx" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("body %q, Cache-Control %q", b, resp.Header.Get("Cache-Control"))
	}
}
