package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A provider's header in the model picker folds its models away, and the
// fold is kept; a search still shows every match (Discord: lxcontract).
func TestModelPickerFoldsProvider(t *testing.T) {
	a := New()
	defer a.Close()
	a.cmp.models = []api.CmpModel{
		{ID: "a1", ProviderID: "pa", ProviderName: "A"},
		{ID: "a2", ProviderID: "pa", ProviderName: "A"},
		{ID: "b1", ProviderID: "pb", ProviderName: "B"},
	}
	count := func() (headers, models int, folded []string) {
		for _, it := range a.cmpModelItems("") {
			if it.m == nil {
				headers++
				if it.collapsed {
					folded = append(folded, it.pid)
				}
			} else {
				models++
			}
		}
		return
	}
	if h, m, f := count(); h != 2 || m != 3 || len(f) != 0 {
		t.Fatalf("unfolded: %d headers, %d models, folded %v", h, m, f)
	}
	a.cmpToggleProvider("pa")
	if h, m, f := count(); h != 2 || m != 1 || len(f) != 1 || f[0] != "pa" {
		t.Fatalf("A folded: %d headers, %d models, folded %v", h, m, f)
	}
	a.cmp.modelQ = "a"
	if _, m, f := count(); m < 2 || len(f) != 0 {
		t.Fatalf("searching: %d models, folded %v; a search shows every match", m, f)
	}
	a.cmp.modelQ = ""
	a.cmpToggleProvider("pa")
	if _, m, _ := count(); m != 3 {
		t.Fatalf("unfolded again: %d models", m)
	}
	// ⌘⇧↓ steps past a folded provider's empty section.
	m := &api.CmpModel{}
	items := []cmpModelItem{{header: "A"}, {m: m}, {header: "B", collapsed: true}, {header: "C"}, {m: m}}
	if got := cmpModelSectionStep(items, []int{1, 4}, 0, 1); got != 1 {
		t.Fatalf("step over the folded B = %d, want 1", got)
	}
	if got := cmpModelSectionStep(items, []int{1, 4}, 1, -1); got != 0 {
		t.Fatalf("step back over the folded B = %d, want 0", got)
	}
}
