package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A chat's link to a workspace HTML page opens it in the built-in
// browser, any other file on Files (Lifesign).
func TestArtOpenChatFileHTML(t *testing.T) {
	entries := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/preview/start") {
			var m map[string]any
			_ = json.NewDecoder(r.Body).Decode(&m)
			e, _ := m["entryFile"].(string)
			entries <- e
			_, _ = w.Write([]byte(`{}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	a := New()
	a.client = api.NewClient(srv.URL)
	s := a.artS()
	s.wsID, s.wsPath = "ws1", "/work/site"

	a.artOpenChatFile("/work/site/out/index.html")
	if s.tab != artTabPreview {
		t.Fatalf("an HTML page opened on %q", s.tab)
	}
	select {
	case e := <-entries:
		if e != "out/index.html" {
			t.Fatalf("preview entry %q", e)
		}
	case <-time.After(10 * time.Second): // after the preview socket's 5s wait
		t.Fatal("the preview did not start")
	}

	a.artOpenChatFile("notes.md")
	if s.tab != artTabFiles || s.files.pending != "notes.md" {
		t.Fatalf("a markdown file opened on %q (%q)", s.tab, s.files.pending)
	}
	a.artOpenChatFile("/elsewhere/page.html")
	if s.tab != artTabFiles {
		t.Fatalf("an HTML page outside the workspace opened on %q", s.tab)
	}
}
