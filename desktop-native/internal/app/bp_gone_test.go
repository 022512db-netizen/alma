package app

import (
	"testing"
	"time"
)

// A page whose process died goes as a sleeping tab's does, so showing the
// tab loads it again; one that dies again at once keeps its dead view,
// which Refresh or a new address replaces (Discord: Ray).
func TestBpPageGoneReloadsOnceThenKeeps(t *testing.T) {
	a := &App{}
	tab := &bpTab{url: "https://example.com"}
	now := time.Now()
	a.bpPageGone(tab, "crashed", now)
	if !tab.slept || tab.dead || tab.view != nil {
		t.Fatalf("first death: slept=%v dead=%v, want asleep for a fresh view", tab.slept, tab.dead)
	}
	tab.slept = false // bpEnsureView made a new view
	a.bpPageGone(tab, "crashed", now.Add(5*time.Second))
	if !tab.dead || tab.slept {
		t.Fatalf("died again at once: dead=%v slept=%v, want kept dead", tab.dead, tab.slept)
	}
	a.bpDropView(tab)
	if tab.dead {
		t.Fatal("a dropped view still marked dead")
	}
	a.bpPageGone(tab, "browser-exited", now.Add(5*time.Second+bpGoneAgain))
	if !tab.slept {
		t.Fatal("a death long after the last one reloads again")
	}
}
