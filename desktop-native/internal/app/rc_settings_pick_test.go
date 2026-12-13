package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// The Settings window names its computer and switches it: the name next
// to the traffic lights opens the remembered computers, and a pick opens
// that computer's Settings on the same section (General when the section
// is this computer's own).
func TestSettingsWindowSwitchesComputer(t *testing.T) {
	dir, _ := os.MkdirTemp("", "swpick")
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(dir, "prefs.json"))

	r := New()
	r.post = func(func()) {}
	r.hds.reg = herdr.NewRegistry("http://127.0.0.1:1", rcFakeRemote{[]herdr.RemoteHost{{ID: "pc", Label: "hq"}}}, hdsPrefs{})
	r.hds.reg.Refresh()
	r.rc.loaded = true
	k := New()
	k.rc.parent, k.rc.host = r, "pc"
	k.client = api.NewClient("http://127.0.0.1:1")
	r.rc.kids = map[string]*App{"pc": k}

	if !r.swHostShown() || !k.swHostShown() {
		t.Fatal("with another computer remembered both Settings name their computer")
	}
	lone := New()
	lone.hds.reg = herdr.NewRegistry("http://127.0.0.1:1", rcFakeRemote{}, hdsPrefs{})
	lone.hds.reg.Refresh()
	if lone.swHostShown() {
		t.Fatal("no other computer: nothing to switch to, no name")
	}

	// This computer's Settings, on a section of its own: the menu lists
	// both computers, and hq opens on General there.
	r.settingsTree = map[string]any{}
	r.sw.tab, r.settingsTab = "keybindings", "keybindings"
	tt := ui.NewTester(r.SettingsView, 980, 740)
	for range 5 {
		tt.Frame()
	}
	name := hdsHostName(nil)
	if err := tt.Click("Computers: " + name); err != nil {
		t.Fatalf("no computer button: %v %q", err, tt.Texts())
	}
	for range 20 {
		tt.Frame()
	}
	if !r.sw.hostMenu || !tt.HasText("hq") {
		t.Fatalf("the menu lists the computers: open=%v %q", r.sw.hostMenu, tt.Texts())
	}
	if err := tt.Click("hq"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !k.settingsOpen || k.sw.tab != "general" {
		t.Fatalf("hq's Settings: open=%v tab=%q", k.settingsOpen, k.sw.tab)
	}
	if r.sw.hostMenu {
		t.Fatal("the menu closes on a pick")
	}

	// From hq's Settings on Providers back to this computer's: Providers.
	k.sw.tab = "providers"
	r.settingsOpen = false
	k.swSwitchHost(herdr.LocalHostID)
	if !r.settingsOpen || r.sw.tab != "providers" {
		t.Fatalf("this computer's Settings: open=%v tab=%q", r.settingsOpen, r.sw.tab)
	}
	// Its own computer: nothing to do.
	k.settingsOpen = false
	k.swSwitchHost("pc")
	if k.settingsOpen {
		t.Fatal("picking the computer shown reopened it")
	}
}
