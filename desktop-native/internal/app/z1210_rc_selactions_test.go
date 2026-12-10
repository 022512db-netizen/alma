package app

import "testing"

// A remote chat's selection pill offers its host's quick actions, which
// that chat's Settings edits, not this computer's (Discord: jym).
func TestRemoteChatSelectionActionsAreTheHosts(t *testing.T) {
	act := func(l string) map[string]any { return map[string]any{"label": l, "prompt": l + "?"} }
	root := New()
	root.settingsTree = map[string]any{"chat": map[string]any{"selectionActions": []any{act("Local")}}}
	k := New()
	k.rc.parent = root
	k.settingsTree = root.settingsTree
	if got := k.msgSelectionActions(); len(got) != 1 || got[0].label != "Local" {
		t.Fatalf("before the host's are read: %+v", got)
	}
	k.rcAdoptSettings(map[string]any{"chat": map[string]any{"selectionActions": []any{act("Explain"), act("Translate")}}})
	got := k.msgSelectionActions()
	if len(got) != 2 || got[0].label != "Explain" || got[1].label != "Translate" {
		t.Fatalf("host's: %+v", got)
	}
	if got := root.msgSelectionActions(); len(got) != 1 || got[0].label != "Local" {
		t.Fatalf("this computer's chat: %+v", got)
	}
}
