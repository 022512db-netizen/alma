package app

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// ⌘⇧K copies the open chat's PR number as #N, asking gh when the dock
// does not know it; a chat with no project says it has no PR.
func TestUx51CopyPR(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/github/pr") {
			w.Write([]byte(`{"number":42,"state":"OPEN","title":"x"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	a, _ := liveApp()
	a.client = api.NewClient(srv.URL)
	tt := ui.NewTester(a.View, 1100, 760)
	frames := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(3)

	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	frames(3)
	if tt.Clipboard() != "" || len(a.toasts) == 0 || !strings.Contains(a.toasts[0].title, "no pull request") {
		t.Fatalf("no project: clipboard %q toasts %+v", tt.Clipboard(), a.toasts)
	}

	ws := "w1"
	if len(a.threads) == 0 {
		t.Fatal("the thread list was emptied")
	}
	a.threads[0].WorkspaceID = &ws
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	deadline := time.Now().Add(5 * time.Second)
	copied := false
	for tt.Clipboard() != "#42" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		frames(1)
	}
	for _, it := range a.toasts {
		copied = copied || strings.Contains(it.title, "PR number copied") && it.desc == "#42"
	}
	if got := tt.Clipboard(); got != "#42" {
		t.Fatalf("clipboard = %q", got)
	}
	if !copied && !a.w7SettingsAlive() {
		t.Fatalf("no copied toast: %+v", a.toasts)
	}
}
