package app

import (
	"bytes"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A chat with "Allow in This Chat" standing gets "Revoke Tool Access" in its
// menu; a click takes it back and the item goes (Discord: humorce).
func TestRevokeToolAccess(t *testing.T) {
	var mu sync.Mutex
	granted, revoked := `["t1"]`, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/handoff/tool-approvals/grants" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if r.Method == "DELETE" {
			granted, revoked = `[]`, r.URL.Query().Get("threadId")
			w.Write([]byte(`{"ok":true}`))
			return
		}
		w.Write([]byte(`{"threadIds":` + granted + `}`))
	}))
	defer srv.Close()
	a, _ := liveApp()
	a.client = api.NewClient(srv.URL)
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Frame()
	open := func(id string) bool {
		a.sbOpenMenu(id, 80, 120)
		ok := false
		for i := 0; i < 40 && !ok; i++ {
			time.Sleep(10 * time.Millisecond)
			tt.Advance(50 * time.Millisecond)
			tt.Frame()
			_, ok = tt.Find("Revoke Tool Access")
		}
		return ok
	}
	if open("t2") {
		t.Fatal("offered in a chat that has nothing to revoke")
	}
	if !open("t1") {
		t.Fatalf("no item: %v", tt.Texts())
	}
	if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
		for i := 0; i < 10; i++ { // the menu opened
			tt.Advance(50 * time.Millisecond)
			tt.Frame()
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, tt.Image()); err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "revoke-tools.png"), buf.Bytes(), 0o644)
	}
	tt.Click("Revoke Tool Access")
	for i := 0; i < 100; i++ {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
		if !a.sb.toolGrants["t1"] {
			break
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if revoked != "t1" || a.sb.toolGrants["t1"] {
		t.Fatalf("revoked %q, still marked %v", revoked, a.sb.toolGrants["t1"])
	}
}
