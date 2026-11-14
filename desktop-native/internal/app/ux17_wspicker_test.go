package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// ⌘⇧X opens the new chat's project picker with its search focused; Enter
// takes the first match, Escape closes it, and ⌘⇧X again closes it too.
func TestUx17WorkspacePicker(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	a, _ := liveApp()
	a.cmpInit()
	a.cmp.models = []api.CmpModel{{ProviderID: "p", ProviderName: "P", ProviderType: "openai", ID: "m", Name: "M",
		Capabilities: api.CmpCaps{FunctionCalling: true}}}
	a.defaultModel = "p:m"
	w := a.cmpWs()
	w.list = []api.CmpWorkspace{{ID: "w1", Name: "alpha", Path: "/tmp/alpha"}, {ID: "w2", Name: "beta", Path: "/tmp/beta"}}
	w.at = time.Now()
	a.newChat()
	tt := ui.NewTester(a.View, 1100, 760)
	frames := func() {
		for i := 0; i < 4; i++ {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	if w.p.open {
		t.Fatal("the picker opened by itself")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyX)
	frames()
	if !w.p.open {
		t.Fatal("⌘⇧X did not open the project picker")
	}
	if _, ok := tt.Find("Search projects..."); !ok {
		t.Fatalf("no search field: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	frames()
	if w.p.open {
		t.Fatal("Escape did not close it")
	}

	tt.Key(ui.Cmd|ui.Shift, ui.KeyX)
	frames()
	tt.Type("bet")
	tt.Key(0, ui.KeyEnter)
	frames()
	if w.p.open {
		t.Fatal("Enter did not close it")
	}
	if sel := a.cmpWsSelection(""); sel.id != "w2" {
		t.Fatalf("Enter took %q, want w2", sel.id)
	}

	tt.Key(ui.Cmd|ui.Shift, ui.KeyX)
	frames()
	if !w.p.open {
		t.Fatal("⌘⇧X did not open it again")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyX) // from its search field
	frames()
	if w.p.open {
		t.Fatal("⌘⇧X again did not close it")
	}
}
