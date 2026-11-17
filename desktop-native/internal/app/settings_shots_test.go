package app

import (
	"bytes"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// TestSettingsShots writes the Settings window's General page and a
// search for "dock", light and dark, into $ALMA_SETTINGS_SHOTS (for
// design review); without it the test only draws them.
func TestSettingsShots(t *testing.T) {
	dir := os.Getenv("ALMA_SETTINGS_SHOTS")
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	for _, mode := range []string{"light", "dark"} {
		a := New()
		a.client = api.NewClient(srv.URL)
		a.settingsTree = map[string]any{"general": map[string]any{"theme": mode}}
		a.themeSetting = mode
		a.showSettings("general", "")
		tt := ui.NewTester(a.SettingsView, 980, 740)
		tt.SetScale(2)
		tt.SetDark(mode == "dark")
		settle := func() {
			for i := 0; i < 60; i++ {
				time.Sleep(2 * time.Millisecond)
				tt.Advance(8 * time.Millisecond)
				tt.Frame()
			}
		}
		save := func(name string) {
			if dir == "" {
				return
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, tt.Image()); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name+"-"+mode+".png"), buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		settle()
		save("general")
		// The foot of General: jump to its last setting (inside Advanced,
		// which the jump opens), and wait out the highlight.
		for _, q := range []string{"title instructions", "start minimized"} {
			if hits := a.settingsSearch(q); len(hits) > 0 {
				a.settingsJump(hits[0])
				break
			}
		}
		for i := 0; i < 5; i++ {
			settle()
		}
		save("advanced")
		a.sw.search = "dock"
		settle()
		save("search")
	}
}
