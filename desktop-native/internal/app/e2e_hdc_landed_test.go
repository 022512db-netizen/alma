//go:build e2e

package app

import (
	"testing"
	"time"
)

// TestE2EHdcLanded: a chat whose work isn't in origin's default branch wears
// the orange branch on its row, one whose work is wears the quiet merge,
// and a PR's badge stands in for both unless there are uncommitted changes.
func TestE2EHdcLanded(t *testing.T) {
	oldPRs := hdcFakePRs
	t.Cleanup(func() { hdcFakePRs, hdcFakeLanded = oldPRs, "" })
	ahead := "Not merged into origin/main: 3 commits ahead"
	merged := "Merged into origin/main"
	dirty := "Uncommitted changes in 2 files, not in origin/main yet"

	hdcFakePRs = `{"prs":{}}`
	hdcFakeLanded = `{"landed":{` +
		`"p1":{"state":"ahead","branch":"ledger","base":"origin/main","ahead":3,"changes":0},` +
		`"p2":{"state":"landed","branch":"main","base":"origin/main","ahead":0,"changes":0}}}`
	for _, dark := range []bool{false, true} {
		e := hdcE2ESetup(t, dark)
		tt := e.tt
		e.until(t, "landed marks", func() bool { return tt.HasText(ahead) && tt.HasText(merged) })
		tt.Move(640, 5)
		e.idle(900 * time.Millisecond)
		shot(t, tt, "landed-"+map[bool]string{false: "light", true: "dark"}[dark])
		a, m := e.find(t, ahead), e.find(t, merged)
		if a.X > 300 || m.X > 300 || a.W > 16 || m.W > 16 {
			t.Fatalf("marks off the sidebar rows: %+v %+v", a, m)
		}
		e.a.Close()
	}

	// With PRs: the badge speaks for the branch; uncommitted changes still show.
	hdcFakePRs = oldPRs
	hdcFakeLanded = `{"landed":{` +
		`"p1":{"state":"dirty","branch":"ledger","base":"origin/main","ahead":1,"changes":2},` +
		`"p2":{"state":"ahead","branch":"settings","base":"origin/main","ahead":1,"changes":0}}}`
	e := hdcE2ESetup(t, false)
	tt := e.tt
	e.until(t, "PR badges and a dirty mark", func() bool { return tt.HasText("#812") && tt.HasText("#808") && tt.HasText(dirty) })
	tt.Move(640, 5)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "landed-with-prs")
	if tt.HasText("Not merged into origin/main: 1 commits ahead") {
		t.Fatal("an open PR's row also wears the unmerged mark")
	}
}
