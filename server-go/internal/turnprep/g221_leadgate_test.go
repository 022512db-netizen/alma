package turnprep

import (
	"slices"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G221: leadToolGate over Go's gated tools.
func TestG221LeadGate(t *testing.T) {
	q := &Request{Lead: true, Tools: []string{"Bash", "Read", "KillShell", "Task", "Skill", "pieChart"}, Keys: []string{"Bash", "Read", "Skill", "Task"}}
	for range 2 { // applyChosen runs again at turn_run: the same cut
		q.applyChosen()
		if got := q.Tools; !slices.Equal(got, []string{"Bash", "KillShell", "Skill", "pieChart"}) {
			t.Fatalf("tools %v", got)
		}
		if got := q.effectiveKeys(); !slices.Equal(got, []string{"Bash", "Skill"}) {
			t.Fatalf("keys %v", got)
		}
	}
	other := &Request{Tools: []string{"Bash", "Read"}, Keys: []string{"Bash", "Read"}}
	other.applyChosen()
	if !slices.Equal(other.Tools, []string{"Bash", "Read"}) || !slices.Equal(other.effectiveKeys(), []string{"Bash", "Read"}) {
		t.Fatalf("not a lead: %v %v", other.Tools, other.effectiveKeys())
	}
	// A cut that already failed stays failed.
	failed := &Request{Lead: true, Tools: nil, ToolsWhy: "no catalog"}
	failed.applyChosen()
	if failed.leadGated {
		t.Fatal("gated with no tools")
	}
}

// The lead's send picks LeadToolKeys by hand: gateChosenTools, then the
// lead's cut of what it let in.
func TestG221LeadGateChosen(t *testing.T) {
	no := false
	cat := []string{"Bash", "BashOutput", "KillShell", "Read", "Write", "Skill", "WebSearch", "WebFetch", "AskUserQuestion", "Task", "pieChart"}
	mk := func(lead bool) *Request {
		return &Request{Lead: lead, Provider: jsonx.NewObject(), Artifacts: &no, Keys: append([]string{}, cat...), ActiveTools: append([]string{}, cat...),
			Chosen: &ChosenGate{Catalog: cat, ToolKeys: LeadToolKeys, SkillRequired: []string{"Read"}}}
	}
	base := mk(false)
	base.applyChosen()
	q := mk(true)
	q.applyChosen()
	if !q.chosenGated || !q.leadGated {
		t.Fatalf("gates: chosen %v lead %v (%s)", q.chosenGated, q.leadGated, q.chosenWhy)
	}
	want := []string{}
	for _, n := range base.Tools {
		if leadHolds(n) {
			want = append(want, n)
		}
	}
	if !slices.Equal(q.Tools, want) || slices.Contains(q.Tools, "Read") {
		t.Fatalf("tools %v, want %v", q.Tools, want)
	}
	if got := q.effectiveKeys(); !slices.Equal(got, keptIn(base.chosenKeys, want)) {
		t.Fatalf("keys %v", got)
	}
	if !slices.Equal(q.chosenActive, keptIn(base.chosenActive, want)) {
		t.Fatalf("active %v", q.chosenActive)
	}
	c := Compose(q)
	if p := c.P; c.Owned["effectiveToolKeys"] && !slices.Equal(p.EffectiveToolKeys, keptIn(base.chosenKeys, want)) {
		t.Fatalf("composed keys %v", p.EffectiveToolKeys)
	}
}
