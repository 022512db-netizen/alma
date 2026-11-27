package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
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
