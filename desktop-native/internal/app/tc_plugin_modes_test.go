package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A theme pack's dark and light themes are picked one for each mode, and
// following the system's appearance switches between them (X: @Orz_C).
func TestThemePluginPerMode(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		fxWithLang(t, "en")
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/plugin-themes":
				w.Write([]byte(`{"themes":[],"darkThemes":[{"id":"p1","pluginId":"cat","name":"mocha","displayName":"Plugin Mocha","type":"dark","previewColors":["#1e1e2e","#cba6f7"]}],
"lightThemes":[{"id":"p2","pluginId":"cat","name":"latte","displayName":"Plugin Latte","type":"light","previewColors":["#eff1f5","#8839ef"]}],"currentThemeId":null}`))
			case "/api/plugin-themes/p1":
				w.Write([]byte(`{"id":"p1","pluginId":"cat","name":"mocha","displayName":"Plugin Mocha","type":"dark","previewColors":[],"colors":{"background":"#1e1e2e","primary":"#cba6f7"}}`))
			case "/api/plugin-themes/p2":
				w.Write([]byte(`{"id":"p2","pluginId":"cat","name":"latte","displayName":"Plugin Latte","type":"light","previewColors":[],"colors":{"background":"#eff1f5","primary":"#8839ef"}}`))
			case "/api/custom-themes":
				w.Write([]byte(`[]`))
			default:
				w.Write([]byte(`{}`))
			}
		}))
		a := New()
		a.client = api.NewClient(srv.URL)
		a.settingsTree = map[string]any{}
		if legacy { // one plugin theme for both modes, as saved before
			a.settingsTree["themeConfig"] = map[string]any{"pluginThemeId": "p1", "lightTheme": "github_light"}
		}
		a.showSettings("themeConfig", "")
		tt := ui.NewTester(a.SettingsView, 1000, 1400)
		tt.SetDark(true)
		frames := func(d time.Duration) {
			for end := tt.Now().Add(d); tt.Now().Before(end); {
				time.Sleep(2 * time.Millisecond)
				tt.Advance(10 * time.Millisecond)
				tt.Frame()
			}
		}
		frames(300 * time.Millisecond)
		click := func(s string) {
			t.Helper()
			r, ok := tt.Find(s)
			if !ok {
				t.Fatalf("no %q: %q", s, tt.Texts())
			}
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			tt.Move(2, 2)
			frames(300 * time.Millisecond)
		}
		if !legacy {
			click("Plugin Mocha")
		}
		click("Plugin Latte")

		cfg := a.tcConfig()
		if cfg["darkTheme"] != "plugin:p1" || cfg["lightTheme"] != "plugin:p2" || cfg["pluginThemeId"] != nil {
			t.Fatalf("legacy=%v: saved %v, want Mocha for dark and Latte for light", legacy, cfg)
		}
		if pal, _ := a.tcPalette(true); pal == nil || pal.Primary != tcC("#cba6f7") {
			t.Fatalf("legacy=%v: dark mode does not wear Mocha: %+v", legacy, pal)
		}
		if pal, _ := a.tcPalette(false); pal == nil || pal.Primary != tcC("#8839ef") {
			t.Fatalf("legacy=%v: light mode does not wear Latte: %+v", legacy, pal)
		}

		// A built-in theme for dark leaves light's plugin theme alone.
		a.tcSet(a.tcPickKV(a.tcConfig(), "darkTheme", "onedark")...)
		frames(50 * time.Millisecond)
		if p, n := a.tcModeTheme(a.tcConfig(), true); p != "" || n != "onedark" {
			t.Fatalf("legacy=%v: dark is %q/%q after picking onedark", legacy, p, n)
		}
		if p, _ := a.tcModeTheme(a.tcConfig(), false); p != "p2" {
			t.Fatalf("legacy=%v: light lost Latte: %q", legacy, p)
		}

		// Clear takes the plugin themes off.
		click("Clear")
		if p, _ := a.tcModeTheme(a.tcConfig(), false); p != "" {
			t.Fatalf("legacy=%v: Clear left %q on light", legacy, p)
		}
		srv.Close()
	}
}

// A light plugin theme (from legacy pluginThemeId or a pre-fix migration
// into darkTheme) must never paint dark mode light, and migrating a legacy
// light plugin theme on a light-mode pick must not copy it into darkTheme
// (Discord: 弗利萨大王).
func TestPluginThemePolarityGuard(t *testing.T) {
	fxWithLang(t, "en")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/plugin-themes":
			w.Write([]byte(`{"themes":[],"darkThemes":[{"id":"p1","pluginId":"cat","name":"mocha","displayName":"Plugin Mocha","type":"dark","previewColors":["#1e1e2e","#cba6f7"]}],
"lightThemes":[{"id":"p2","pluginId":"cat","name":"latte","displayName":"Plugin Latte","type":"light","previewColors":["#eff1f5","#8839ef"]}],"currentThemeId":null}`))
		case "/api/plugin-themes/p1":
			w.Write([]byte(`{"id":"p1","pluginId":"cat","name":"mocha","displayName":"Plugin Mocha","type":"dark","previewColors":[],"colors":{"background":"#1e1e2e","primary":"#cba6f7"}}`))
		case "/api/plugin-themes/p2":
			w.Write([]byte(`{"id":"p2","pluginId":"cat","name":"latte","displayName":"Plugin Latte","type":"light","previewColors":[],"colors":{"background":"#eff1f5","primary":"#8839ef"}}`))
		case "/api/custom-themes":
			w.Write([]byte(`[]`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	waitPalette := func(a *App, dark bool) {
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			a.tcPalette(dark)
			if len(a.tcStore().full) > 0 {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	t.Run("legacy_light_does_not_override_dark", func(t *testing.T) {
		a := New()
		a.client = api.NewClient(srv.URL)
		a.themeSetting = "dark"
		a.settingsTree = map[string]any{
			"general":     map[string]any{"theme": "dark"},
			"themeConfig": map[string]any{"pluginThemeId": "p2", "darkTheme": "onedark"},
		}
		waitPalette(a, true)
		if p, n := a.tcModeTheme(a.tcConfig(), true); p != "" || n != "onedark" {
			t.Fatalf("dark mode resolved to plugin=%q name=%q, want built-in onedark", p, n)
		}
		if pal, _ := a.tcPalette(true); pal == nil || pal.Background == tcC("#eff1f5") {
			t.Fatalf("dark mode rendered light plugin theme: %+v", pal)
		}
		if pal, _ := a.tcPalette(false); pal == nil || pal.Background != tcC("#eff1f5") {
			t.Fatalf("light mode lost Latte: %+v", pal)
		}
	})

	t.Run("poisoned_dark_slot_with_light_plugin_falls_back_to_dark", func(t *testing.T) {
		a := New()
		a.client = api.NewClient(srv.URL)
		a.themeSetting = "dark"
		a.settingsTree = map[string]any{
			"general":     map[string]any{"theme": "dark"},
			"themeConfig": map[string]any{"darkTheme": "plugin:p2", "lightTheme": "plugin:p2"},
		}
		waitPalette(a, true)
		if p, n := a.tcModeTheme(a.tcConfig(), true); p != "" || n != "" {
			t.Fatalf("poisoned dark slot resolved to plugin=%q name=%q, want built-in dark", p, n)
		}
		if pal, _ := a.tcPalette(true); pal != nil {
			t.Fatalf("poisoned dark slot should return nil (built-in dark), got bg=%v", pal.Background)
		}
		if pal, _ := a.tcPalette(false); pal == nil || pal.Background != tcC("#eff1f5") {
			t.Fatalf("light mode should keep Latte, got %+v", pal)
		}
	})

	t.Run("legacy_light_migration_does_not_copy_into_darkTheme", func(t *testing.T) {
		a := New()
		a.client = api.NewClient(srv.URL)
		a.settingsTree = map[string]any{
			"themeConfig": map[string]any{"pluginThemeId": "p2"},
		}
		a.showSettings("themeConfig", "")
		tt := ui.NewTester(a.SettingsView, 1000, 1400)
		tt.SetDark(false)
		for end := tt.Now().Add(300 * time.Millisecond); tt.Now().Before(end); {
			time.Sleep(2 * time.Millisecond)
			tt.Advance(10 * time.Millisecond)
			tt.Frame()
		}
		r, ok := tt.Find("Plugin Latte")
		if !ok {
			t.Fatalf("no Plugin Latte card: %q", tt.Texts())
		}
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		tt.Move(2, 2)
		for end := tt.Now().Add(150 * time.Millisecond); tt.Now().Before(end); {
			time.Sleep(2 * time.Millisecond)
			tt.Advance(10 * time.Millisecond)
			tt.Frame()
		}
		cfg := a.tcConfig()
		if cfg["lightTheme"] != "plugin:p2" {
			t.Fatalf("lightTheme = %v, want plugin:p2", cfg["lightTheme"])
		}
		if cfg["darkTheme"] != nil && cfg["darkTheme"] != "" {
			t.Fatalf("migrated light legacy plugin into darkTheme: %v", cfg)
		}
		if cfg["pluginThemeId"] != nil {
			t.Fatalf("pluginThemeId not cleared: %v", cfg)
		}
	})

	t.Run("legacy_dark_does_not_override_light", func(t *testing.T) {
		a := New()
		a.client = api.NewClient(srv.URL)
		a.settingsTree = map[string]any{
			"themeConfig": map[string]any{"pluginThemeId": "p1", "lightTheme": "github_light"},
		}
		waitPalette(a, false)
		if p, n := a.tcModeTheme(a.tcConfig(), false); p != "" || n != "github_light" {
			t.Fatalf("light mode resolved to plugin=%q name=%q, want github_light", p, n)
		}
		if pal, _ := a.tcPalette(true); pal == nil || pal.Background != tcC("#1e1e2e") {
			t.Fatalf("dark mode lost Mocha: %+v", pal)
		}
	})
}
