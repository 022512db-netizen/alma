package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// settingsHarness is a Settings window against a stand-in server that
// records each PUT /api/settings.
type settingsHarness struct {
	a  *App
	tt *ui.Tester
	ch chan func()

	mu   sync.Mutex
	puts []map[string]any
}

func newSettingsHarness(t *testing.T, tab string, h int) *settingsHarness {
	t.Helper()
	prev := i18n.Language()
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	sh := &settingsHarness{ch: make(chan func(), 256)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.Path == "/api/settings" {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			sh.mu.Lock()
			sh.puts = append(sh.puts, body)
			sh.mu.Unlock()
		}
		w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	a := New()
	a.client = api.NewClient(srv.URL)
	a.post = func(fn func()) { sh.ch <- fn }
	a.settingsTree = map[string]any{"general": map[string]any{"theme": "light"}}
	a.showSettings(tab, "")
	sh.a = a
	sh.tt = ui.NewTester(a.SettingsView, 980, h)
	return sh
}

// frames runs n frames 8ms apart, taking the posted callbacks between.
func (sh *settingsHarness) frames(n int) {
	for i := 0; i < n; i++ {
		for drained := false; !drained; {
			select {
			case fn := <-sh.ch:
				fn()
			default:
				drained = true
			}
		}
		time.Sleep(2 * time.Millisecond)
		sh.tt.Advance(8 * time.Millisecond)
		sh.tt.Frame()
	}
}

func (sh *settingsHarness) putCount() int {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	return len(sh.puts)
}

// waitPut runs frames until the server has had n saves.
func (sh *settingsHarness) waitPut(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < 300 && sh.putCount() < n; i++ {
		sh.frames(1)
	}
	if got := sh.putCount(); got < n {
		t.Fatalf("server had %d saves, want %d", got, n)
	}
}

func (sh *settingsHarness) click(t *testing.T, text string) {
	t.Helper()
	r, ok := sh.tt.Find(text)
	if !ok {
		t.Fatalf("no %q on screen: %q", text, sh.tt.Texts())
	}
	sh.tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
}

// clickSwitch clicks the switch of the row titled title: the last element
// showing or labeled it.
func (sh *settingsHarness) clickSwitch(t *testing.T, title string) {
	t.Helper()
	rs := sh.tt.FindAll(title)
	if len(rs) < 2 {
		t.Fatalf("no switch for %q: %q", title, sh.tt.Texts())
	}
	r := rs[len(rs)-1]
	sh.tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
}

// A click on a setting is written without Save, once, and the window has
// no Save bar or unsaved marker left.
func TestSettingsAutosave(t *testing.T) {
	sh := newSettingsHarness(t, "general", 2400)
	sh.frames(30)
	for _, gone := range []string{"Save", "Unsaved changes", "All changes saved"} {
		if sh.tt.HasText(gone) {
			t.Errorf("%q is still on screen", gone)
		}
	}
	sh.clickSwitch(t, "Close to system tray")
	sh.waitPut(t, 1)
	sh.frames(60)
	sh.mu.Lock()
	puts := append([]map[string]any(nil), sh.puts...)
	sh.mu.Unlock()
	if len(puts) != 1 {
		t.Fatalf("%d saves for one click: %v", len(puts), puts)
	}
	g, _ := puts[0]["general"].(map[string]any)
	if g["closeToTray"] != true {
		t.Fatalf("saved %v, want general.closeToTray true", puts[0])
	}
	if sh.a.sw.dirty() {
		t.Fatal("the window is still dirty after the save")
	}
	if v, _ := sh.a.settingsTree["general"].(map[string]any); v["closeToTray"] != true {
		t.Fatalf("main window's settings = %v", sh.a.settingsTree["general"])
	}

	// A change made in code (no text field focused) goes the next frame.
	sh.a.sw.set("chat.temperature", 0.5)
	sh.waitPut(t, 2)
	sh.mu.Lock()
	last := sh.puts[len(sh.puts)-1]
	sh.mu.Unlock()
	if _, ok := last["general"]; ok {
		t.Errorf("the second save sent the unchanged general section again: %v", last)
	}
}

// / focuses the search box; typing finds a setting by its title with its
// section under it; Enter opens that section on the setting's card.
func TestSettingsSearchJumps(t *testing.T) {
	sh := newSettingsHarness(t, "general", 1200)
	sh.frames(20)
	sh.tt.Key(0, ui.KeySlash)
	sh.frames(2)
	sh.tt.Type("proxy")
	sh.frames(10)
	if sh.a.sw.search != "proxy" {
		t.Fatalf("search = %q after / and typing", sh.a.sw.search)
	}
	if !sh.tt.HasText("Proxy Settings") || !sh.tt.HasText("Network") {
		t.Fatalf("no Proxy Settings result under Network: %q", sh.tt.Texts())
	}
	if got := sh.a.sw.srch.hits[0].title; got != "Proxy Settings" {
		t.Fatalf("first hit %q", got)
	}
	sh.tt.Key(0, ui.KeyEnter)
	sh.frames(3)
	if sh.a.sw.tab != "network" {
		t.Fatalf("tab = %q, want network", sh.a.sw.tab)
	}
	if a2Anc.id != "settings-network-proxy" || sh.a.settingsAnchor != "" {
		t.Fatalf("anchor = %q (pending %q)", a2Anc.id, sh.a.settingsAnchor)
	}
	if sh.a.sw.search != "" {
		t.Fatalf("search still %q", sh.a.sw.search)
	}

	// Down moves the selection; a query with no match says so.
	sh.a.sw.search = "tray"
	sh.frames(3)
	if !sh.tt.HasText("Minimize to system tray") {
		t.Fatalf("no Minimize to system tray for tray: %q", sh.tt.Texts())
	}
	sh.a.sw.search = "zzzqqq"
	sh.frames(3)
	if !sh.tt.HasText("No settings found") {
		t.Fatalf("no empty state: %q", sh.tt.Texts())
	}
}

// The section list sits under its group headings, every section once.
func TestSettingsSidebarGroups(t *testing.T) {
	seen := map[string]int{}
	for _, g := range settingsNavGroups {
		for _, id := range g.ids {
			seen[id]++
		}
	}
	for _, tab := range settingsTabs {
		if seen[tab.id] != 1 {
			t.Errorf("section %q is in %d groups", tab.id, seen[tab.id])
		}
		delete(seen, tab.id)
	}
	for id := range seen {
		t.Errorf("group names unknown section %q", id)
	}

	sh := newSettingsHarness(t, "general", 2400)
	sh.frames(20)
	firstComputer := "Computer Use" // macOS-only (settingsMacOnlyTabs)
	if runtime.GOOS != "darwin" {
		firstComputer = "Activity Recorder"
		for _, gone := range []string{"Computer Use", "Appshots"} {
			if sh.tt.HasText(gone) {
				t.Errorf("%q in the sidebar off macOS", gone)
			}
		}
	}
	order := []string{"Text-to-Speech", "AI", "Providers", "Scheduled Tasks", "Computer", firstComputer, "Connect", "Channels", "Code", "Projects", "Git", "Network", "About"}
	prev := float32(-1)
	for _, s := range order {
		r, ok := sh.tt.Find(s)
		if !ok {
			t.Fatalf("no %q in the sidebar: %q", s, sh.tt.Texts())
		}
		if r.Y <= prev {
			t.Errorf("%q at y=%v is not below the row before (y=%v)", s, r.Y, prev)
		}
		prev = r.Y
	}
}
