package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The select offers Off, 1, 3, 7 and 30 days; Off is the default and
// Restore defaults puts it back.
func TestAutoArchiveSetting(t *testing.T) {
	fxWithLang(t, "en")
	var got []string
	for _, o := range autoArchiveOpts() {
		got = append(got, o.value+"="+o.label)
	}
	if want := "0=Off,1=1 day,3=3 days,7=7 days,30=30 days"; strings.Join(got, ",") != want {
		t.Fatalf("options %q, want %q", strings.Join(got, ","), want)
	}
	for v, want := range map[any]string{nil: "0", 0.0: "0", 7.0: "7", 30: "30", "3": "3", -1.0: "0", "off": "0", 14.0: "14"} {
		if c := autoArchiveCur(v); c != want {
			t.Errorf("cur(%v) = %q, want %q", v, c, want)
		}
	}
	if settingsDefaults[autoArchivePath] != 0.0 {
		t.Errorf("default %v", settingsDefaults[autoArchivePath])
	}
	found := false
	for _, p := range settingsResetPaths["chat"] {
		found = found || p == autoArchivePath
	}
	if !found {
		t.Error("Restore defaults leaves auto-archive")
	}
	var s settingsWindow
	if autoArchiveCur(s.get(autoArchivePath)) != "0" {
		t.Error("an unset value is not Off")
	}
	s.set(autoArchivePath, 7.0)
	if s.local["chat"].(map[string]any)["autoArchiveInactiveDays"] != 7.0 {
		t.Errorf("stored %v", s.local)
	}
}

// The row sits in Settings → Chat, with no description under it.
func TestAutoArchiveRow(t *testing.T) {
	fxWithLang(t, "en")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	a := New()
	a.client = api.NewClient(srv.URL)
	a.settingsTree = map[string]any{}
	a.showSettings("chat", "")
	tt := ui.NewTester(a.SettingsView, 1000, 4000)
	for i := 0; i < 30; i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Advance(8 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("Auto-archive inactive chats") {
		t.Fatalf("no auto-archive row in Settings → Chat: %q", tt.Texts())
	}
}

// Picking a window in the Settings → Chat select autosaves
// chat.autoArchiveInactiveDays to PUT /api/settings.
func TestAutoArchiveRowSavesSetting(t *testing.T) {
	fxWithLang(t, "en")
	var mu sync.Mutex
	var saved map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.Path == "/api/settings" {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
				mu.Lock()
				saved = body
				mu.Unlock()
			}
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	a := New()
	a.client = api.NewClient(srv.URL)
	// Give autoSettle a distinct value so the auto-archive trigger is the
	// only "Off" control on Settings → Chat.
	a.settingsTree = map[string]any{"chat": map[string]any{"autoSettleDays": 7.0}}
	a.showSettings("chat", "")
	tt := ui.NewTester(a.SettingsView, 1000, 4000)
	for i := 0; i < 30; i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Advance(8 * time.Millisecond)
		tt.Frame()
	}
	if err := tt.Click("Off"); err != nil {
		t.Fatalf("open auto-archive select: %v (%q)", err, tt.Texts())
	}
	for i := 0; i < 10; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if err := tt.Click("3 days"); err != nil {
		t.Fatalf("pick 3 days: %v (%q)", err, tt.Texts())
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		mu.Lock()
		got := saved
		mu.Unlock()
		if got != nil {
			chat, _ := got["chat"].(map[string]any)
			if chat["autoArchiveInactiveDays"] != 3.0 {
				t.Fatalf("PUT /api/settings chat = %v, want autoArchiveInactiveDays=3", chat)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("selecting 3 days did not PUT /api/settings")
}
