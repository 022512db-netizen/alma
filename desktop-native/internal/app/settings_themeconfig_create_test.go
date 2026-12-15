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

func TestSettingsThemeConfigCreateWithAI(t *testing.T) {
	a := New()
	a.current = "t1"
	a.draft["t1"] = "existing"
	a.settingsOpen = true

	a.tcCreateWithAI()

	if a.settingsOpen {
		t.Fatal("settingsOpen should be false after tcCreateWithAI")
	}
	if a.current != "" {
		t.Fatalf("current = %q, want empty (new chat)", a.current)
	}
	got := a.draft[""]
	if !strings.Contains(got, "theme-creator") {
		t.Fatalf("new chat draft = %q, want mention of theme-creator skill", got)
	}
	if a.draft["t1"] != "existing" {
		t.Fatal("existing thread draft should remain intact")
	}
	if a.cmp.refFocus == nil || *a.cmp.refFocus != "" || a.cmp.caret != len([]rune(got)) {
		t.Fatalf("expected composer focus on new chat with caret at %d, got focus=%v caret=%d", len([]rune(got)), a.cmp.refFocus, a.cmp.caret)
	}
	if a.generating[""] || a.cmp.submitting {
		t.Fatal("tcCreateWithAI should stage prompt for user review rather than auto-sending")
	}
}

func TestSettingsThemeConfigLiveCustomThemeReload(t *testing.T) {
	var mu sync.Mutex
	themes := []api.CustomTheme{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/custom-themes" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewEncoder(w).Encode(themes)
	}))
	t.Cleanup(srv.Close)

	a := New()
	t.Cleanup(func() {
		a.Close()
		delete(tcStores, a)
	})
	a.client = api.NewClient(srv.URL)
	done := make(chan struct{}, 4)
	a.post = func(fn func()) {
		fn()
		select {
		case done <- struct{}{}:
		default:
		}
	}

	// Simulate Settings -> Color Scheme already loaded an empty custom theme list.
	d := a.tcStore()
	d.customsState = 2
	d.customs = nil
	a.settingsTree = map[string]any{
		"themeConfig": map[string]any{
			"darkTheme": "custom:kyoto-matcha",
		},
	}
	if pal, _ := a.tcPalette(true); pal != nil {
		t.Fatalf("expected nil palette before theme exists, got %+v", pal)
	}

	// 1. Agent creates the theme via POST /api/custom-themes -> WS emits custom_themes_updated.
	b30 := tcDefaultBase30()
	b30["one_bg"] = "#252d28"
	mu.Lock()
	themes = []api.CustomTheme{{
		ID:          "ct-1",
		Name:        "kyoto-matcha",
		DisplayName: "Kyoto Matcha",
		Type:        "dark",
		Base30:      b30,
		Base16:      tcDefaultBase16(),
	}}
	mu.Unlock()

	a.syncSettingsEvent(a.client, api.Event{Type: "custom_themes_updated"})
	waitFor := func(want ui.Color) {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for {
			if pal, _ := a.tcPalette(true); pal != nil && pal.Background == want {
				return
			}
			select {
			case <-done:
			case <-deadline:
				pal, _ := a.tcPalette(true)
				t.Fatalf("timed out waiting for background %v, got pal=%v", want, pal)
			}
		}
	}
	waitFor(tcC("#252d28"))

	// 2. Agent refines the active theme via PUT /api/custom-themes/:id -> WS emits custom_themes_updated again.
	b30Refined := tcCopyMap(b30)
	b30Refined["one_bg"] = "#1f2622"
	mu.Lock()
	themes[0].Base30 = b30Refined
	mu.Unlock()

	a.syncSettingsEvent(a.client, api.Event{Type: "custom_themes_updated"})
	waitFor(tcC("#1f2622"))
}

func TestSettingsThemeConfigEnsureSelectedCustoms(t *testing.T) {
	b30 := tcDefaultBase30()
	b30["black"] = "#faf4ed"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/custom-themes" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]api.CustomTheme{{
			ID:          "ct-2",
			Name:        "warm-paper",
			DisplayName: "Warm Paper",
			Type:        "light",
			Base30:      b30,
			Base16:      tcDefaultBase16(),
		}})
	}))
	t.Cleanup(srv.Close)

	a := New()
	t.Cleanup(func() {
		a.Close()
		delete(tcStores, a)
	})
	a.client = api.NewClient(srv.URL)
	done := make(chan struct{}, 2)
	a.post = func(fn func()) {
		fn()
		select {
		case done <- struct{}{}:
		default:
		}
	}

	d := a.tcStore()
	d.customsState = 2
	d.customs = nil
	tree := map[string]any{
		"themeConfig": map[string]any{
			"lightTheme": "custom:warm-paper",
		},
	}
	a.settingsTree = tree
	a.tcEnsureSelectedCustoms(tree)

	deadline := time.After(2 * time.Second)
	for {
		if pal, _ := a.tcPalette(false); pal != nil && pal.Background == tcC("#faf4ed") {
			return
		}
		select {
		case <-done:
		case <-deadline:
			pal, _ := a.tcPalette(false)
			t.Fatalf("timed out waiting for light custom theme palette, got %+v", pal)
		}
	}
}
