package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Discard draft drops another thread's unsent text, saved or typed this
// session; the toast's Undo brings it back. The open thread isn't offered.
func TestUx47DiscardDraft(t *testing.T) {
	a, _ := liveApp()
	a.current = "t1"
	a.threads = append(a.threads, api.Thread{ID: "t2", Title: "Saved"}, api.Thread{ID: "t3", Title: "Typed"})
	d := a.uxDrafts()
	d.all["t2"] = uxDraft{Text: "half a thought"}
	d.seen["t3"] = true
	a.draft["t3"] = "typed here"
	a.draft["t1"] = "open"
	d.seen["t1"] = true
	if a.ux47Offer(a.threadByID("t1")) {
		t.Fatal("the open thread offers Discard draft")
	}
	for id, want := range map[string]string{"t2": "half a thought", "t3": "typed here"} {
		if !a.ux47Offer(a.threadByID(id)) {
			t.Fatalf("%s: not offered", id)
		}
		a.ux47Discard(id)
		if a.sbHasDraft(id) || a.ux47Offer(a.threadByID(id)) {
			t.Fatalf("%s: draft still there", id)
		}
		it := a.toasts[0]
		if it.action != "Undo" || it.onAction == nil {
			t.Fatalf("%s: toast %+v", id, it)
		}
		it.onAction()
		if !a.sbHasDraft(id) || a.ux47Text(id) != want || d.all[id].Text != want {
			t.Fatalf("%s: undo gave %q / %q", id, a.ux47Text(id), d.all[id].Text)
		}
	}
	// Undo leaves alone what was typed since.
	a.ux47Discard("t3")
	undo := a.toasts[0].onAction
	a.draft["t3"] = "new"
	undo()
	if a.draft["t3"] != "new" {
		t.Fatalf("undo overwrote new text: %q", a.draft["t3"])
	}
}
