package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// After T3Code #38155: a conversation search that fails says so instead
// of "No results found.", and a later search that works clears it.
func TestPaletteSearchFailureSaysSo(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/search/threads") {
			if fail.Load() {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			w.Write([]byte("[]"))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	a, _ := liveApp()
	a.client = api.NewClient(srv.URL)
	tt := ui.NewTester(a.View, 1200, 800)
	frames := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	wait := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out: %s (%v)", what, tt.Texts())
			}
			time.Sleep(5 * time.Millisecond)
			frames(1)
		}
	}
	frames(3)
	a.openPalette()
	frames(1)
	a.pal.query = "zqxjv nothing matches this"
	a.paletteFetch(a.pal.query)
	wait("the failed search", func() bool { return a.pal.searchFailed && !a.pal.searching })
	frames(2)
	if _, ok := tt.Find(palT().searchFailed); !ok {
		t.Fatalf("no failure line: %v", tt.Texts())
	}
	if _, ok := tt.Find(palT().noResults); ok {
		t.Fatal("a failed search still reads as No results")
	}

	fail.Store(false)
	a.pal.query = "zqxjv nothing matches this either"
	a.paletteFetch(a.pal.query)
	wait("the search that works", func() bool { return !a.pal.searchFailed && !a.pal.searching })
	frames(2)
	if _, ok := tt.Find(palT().searchFailed); ok {
		t.Fatal("the failure line outlived a search that worked")
	}
}
