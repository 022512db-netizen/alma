package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// jym: with the sidebar on computer B, Settings edited this computer's
// settings. A remote chat's Settings are now B's: its sections, its tree,
// its save; this computer's tree is untouched.
func TestRcSettingsAreTheHosts(t *testing.T) {
	r := New()
	k := New()
	k.rc.parent = r
	k.client = api.NewClient("http://127.0.0.1:1")

	if _, ok := k.rcSettingsTab("about"); ok {
		t.Fatal("About is this computer's: it must open this computer's Settings")
	}
	if tab, ok := k.rcSettingsTab("providers"); !ok || tab != "providers" {
		t.Fatalf("providers on the host: %q %v", tab, ok)
	}
	k.settingsTab = "keybindings"
	if tab, ok := k.rcSettingsTab(""); !ok || tab != "general" {
		t.Fatalf("a remembered local-only tab falls back to general: %q %v", tab, ok)
	}
	if k.swTabShown("keybindings") || !k.swTabShown("providers") {
		t.Fatal("the remote Settings list only the host's sections")
	}
	// jym: its About is the host's Alma, so its updates run from here.
	if !k.swTabShown("about") {
		t.Fatal("the remote Settings list the host's About")
	}
	if !r.swTabShown("keybindings") {
		t.Fatal("this computer's Settings keep every section")
	}
	if k.swTree() != nil {
		t.Fatal("the host's tree is nil until read")
	}

	r.settingsTree = map[string]any{"general": map[string]any{"theme": "dark"}}
	k.settingsTree = r.settingsTree
	k.applySettings(map[string]any{
		"chat":           map[string]any{"defaultModel": "p:m"},
		"favoriteModels": []any{"p:m", "q:n"},
	})
	if k.defaultModel != "p:m" || len(k.favoriteModel) != 2 {
		t.Fatalf("the chat reads the host's saved models: %q %v", k.defaultModel, k.favoriteModel)
	}
	if k.swTree()["chat"] == nil {
		t.Fatal("the saved tree is the host's Settings tree")
	}
	if r.settingsTree["chat"] != nil || k.settingsTree["chat"] != nil {
		t.Fatal("a save on the host must not touch this computer's settings")
	}
}
