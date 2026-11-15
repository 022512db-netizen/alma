package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUx38ArchiveHides(t *testing.T) {
	a := &App{unread: map[string]bool{}, states: map[string]*threadState{}, generating: map[string]bool{}}
	meta, _ := json.Marshal(map[string]any{"gtdStatus": "next"})
	a.threads = []api.Thread{{ID: "x", Title: "X", Metadata: meta}, {ID: "y", Title: "Y"}}
	a.ux38Archive("x")
	if !ux38Archived(a.threadByID("x")) {
		t.Fatal("not archived")
	}
	a.sidebarMode = "chrono"
	if v := a.sbVisible(); len(v) != 1 || a.threads[v[0]].ID != "y" {
		t.Fatalf("visible %v", v)
	}
	if l := a.ux38List(); len(l) != 1 || l[0].ID != "x" {
		t.Fatalf("list %v", l)
	}
	a.sidebarMode = "gtd"
	if v := a.sbVisible(); len(v) != 2 {
		t.Fatalf("gtd keeps archived: %v", v)
	}
	a.ux38Revive("x")
	if got := sbThreadMeta(a.threadByID("x")).GtdStatus; got != "next" {
		t.Fatalf("restored to %q", got)
	}
	a.generating["y"] = true
	a.ux38Archive("y")
	if ux38Archived(a.threadByID("y")) {
		t.Fatal("a running thread was archived")
	}
}
