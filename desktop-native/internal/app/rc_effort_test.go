package app

import (
	"os"
	"path/filepath"
	"testing"
)

// A remote chat starts at the level its host published, not this
// computer's; a level picked there never becomes this computer's default
// (Discord: Alex).
func TestRcEffortIsTheHosts(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ALMA_DATA_DIR", dir)
	_ = os.WriteFile(filepath.Join(dir, "native-composer.json"), []byte(`{"lastReasoningEffort":"low"}`), 0o600)

	root := New()
	root.cmpInit()
	if root.cmp.lastEffort != "low" {
		t.Fatalf("this computer starts at %q, want its own low", root.cmp.lastEffort)
	}

	kid := New()
	kid.rc.parent = root
	kid.rcTakeHostEffort(map[string]any{"lastReasoningEffort": "xhigh"})
	kid.cmpInit()
	if got := kid.cmpEffort("", nil); got != "xhigh" {
		t.Fatalf("remote chat starts at %q, want the host's xhigh", got)
	}

	// A host that publishes nothing (older Alma) leaves this computer's.
	old := New()
	old.rc.parent = root
	old.cmpInit()
	old.rcTakeHostEffort(map[string]any{})
	if old.cmp.lastEffort != "low" {
		t.Fatalf("older host: %q, want low", old.cmp.lastEffort)
	}

	// Settings read after the composer started still move it.
	late := New()
	late.rc.parent = root
	late.cmpInit()
	late.rcTakeHostEffort(map[string]any{"lastReasoningEffort": "high"})
	if late.cmp.lastEffort != "high" {
		t.Fatalf("late host settings: %q, want high", late.cmp.lastEffort)
	}

	kid.cmpSetEffort("", "medium")
	cmpPrefsW.wg.Wait()
	b, _ := os.ReadFile(filepath.Join(dir, "native-composer.json"))
	if string(b) != `{"lastReasoningEffort":"low"}` {
		t.Fatalf("a remote pick moved this computer's default: %s", b)
	}
	if root.cmp.lastEffort != "low" {
		t.Fatalf("root now %q", root.cmp.lastEffort)
	}
}
