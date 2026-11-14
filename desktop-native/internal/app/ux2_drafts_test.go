package app

import (
	"fmt"
	"testing"
)

func init() { uxDraftPersist = false }

func TestUx2DraftTrimKeepsNewest(t *testing.T) {
	all := map[string]uxDraft{}
	for i := 0; i < uxDraftCap+5; i++ {
		all[fmt.Sprint(i)] = uxDraft{Text: "x", At: int64(i)}
	}
	got := uxDraftTrim(all)
	if len(got) != uxDraftCap {
		t.Fatalf("%d kept", len(got))
	}
	for i := 0; i < 5; i++ {
		if _, ok := got[fmt.Sprint(i)]; ok {
			t.Fatalf("oldest %d kept", i)
		}
	}
}

func TestUx2DraftLoadSave(t *testing.T) {
	a := &App{}
	a.ux2.drafts.loaded = true
	a.ux2.drafts.all = map[string]uxDraft{"T": {Text: "half a thought", At: 1}}
	a.ux2.drafts.seen = map[string]bool{}

	if got := a.uxDraftLoad("T", ""); got != "half a thought" {
		t.Fatalf("load %q", got)
	}
	if got := a.uxDraftLoad("T", ""); got != "" {
		t.Fatalf("second build reloaded %q", got)
	}
	a.uxDraftSave("T", "")
	if _, ok := a.ux2.drafts.all["T"]; ok {
		t.Fatal("an emptied composer kept its draft")
	}
	a.uxDraftSave("U", "never loaded")
	if _, ok := a.ux2.drafts.all["U"]; ok {
		t.Fatal("saved before the saved draft was offered")
	}
	a.uxDraftLoad("U", "")
	a.uxDraftSave("U", "typed")
	if a.ux2.drafts.all["U"].Text != "typed" {
		t.Fatal("not saved")
	}
}
