//go:build e2e

package app

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestE2ESettingsTabBoundary: a settings page that panics shows the
// per-tab ErrorBoundary card instead of taking the window down; Try again
// re-renders it, and switching tabs resets the boundary.
func TestE2ESettingsTabBoundary(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.SettingsView, 980, 740)
	a.Connect(base)
	defer a.Close()
	p.until(t, "settings", 20*time.Second, tt, func() bool { return a.settingsTree != nil })
	settle := func(d time.Duration) {
		for i := time.Duration(0); i < d; i += 8 * time.Millisecond {
			select {
			case fn := <-p.ch:
				fn()
			default:
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
	}
	orig := settingsPages["about"]
	defer func() { settingsPages["about"] = orig }()
	boom := true
	settingsPages["about"] = func(a *App, c *ui.Context, p *theme.Palette) {
		if boom {
			panic("boom in about")
		}
		orig(a, c, p)
	}
	a.sw.tab = "about"
	settle(800 * time.Millisecond)
	if _, ok := tt.Find("boom in about"); !ok {
		t.Fatalf("no error card; texts %q", tt.Texts())
	}
	if _, ok := tt.Find("General"); !ok {
		t.Fatal("the sidebar went down with the page")
	}
	boom = false
	if err := tt.Click("Try again"); err != nil {
		t.Fatal(err)
	}
	settle(800 * time.Millisecond)
	if _, ok := tt.Find("boom in about"); ok {
		t.Fatal("Try again did not re-render the page")
	}
	// Switching tabs resets a caught error.
	boom = true
	settle(100 * time.Millisecond)
	a.sw.tab = "ui"
	settle(400 * time.Millisecond)
	if _, ok := settingsTabErrs[a]; ok {
		t.Fatal("tab switch kept the boundary")
	}
}
