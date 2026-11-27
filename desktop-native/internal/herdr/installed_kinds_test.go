package herdr

import (
	"slices"
	"testing"
)

// The New Tab menus list the agents installed on the host, and every kind
// when the host can't tell (Discord: flyingcrp).
func TestInstalledKinds(t *testing.T) {
	titles := func(l []AgentKindInfo) []AgentKind {
		out := []AgentKind{}
		for _, k := range l {
			out = append(out, k.Kind)
		}
		return out
	}
	if got := titles(InstalledKinds([]AgentKind{"agy", "claude", "codex"})); !slices.Equal(got, []AgentKind{"claude", "codex", "agy"}) {
		t.Fatalf("installed, in menu order = %v", got)
	}
	if got := InstalledKinds(nil); len(got) != len(AgentKinds) {
		t.Fatalf("unknown must list every kind, got %d", len(got))
	}
	if got := InstalledKinds([]AgentKind{"gemini"}); len(got) != len(AgentKinds) {
		t.Fatalf("none of ours must list every kind, got %d", len(got))
	}

	s := NewStore(nil)
	s.takeAgents(map[string]any{"installed": []any{"claude", "pi"}})
	if got := s.State().Installed; !slices.Equal(got, []AgentKind{"claude", "pi"}) {
		t.Fatalf("installed = %v", got)
	}
	s.takeAgents(map[string]any{"installed": nil})
	if s.State().Installed != nil {
		t.Fatal("null must be unknown")
	}
}
