package app

import (
	"testing"
	"time"
)

func TestBpRebuildTabResetsDeadAndPreservesTabMetadata(t *testing.T) {
	a := &App{}
	w := a.bpWorkspace("ws-rebuild")
	tab := a.bpOpenURL(w, "https://example.com/app", "user")
	tab.title = "Example App"
	tab.envID = "work"
	tab.pinned = true
	tab.dead = true
	tab.gone = time.Now()
	tab.loaded = "https://example.com/app"
	tab.painted = true

	a.bpRebuildTab(w, tab)

	if tab.dead {
		t.Fatal("bpRebuildTab left tab.dead=true")
	}
	if !tab.gone.IsZero() {
		t.Fatalf("bpRebuildTab left tab.gone=%v, want zero", tab.gone)
	}
	if tab.painted || tab.loaded != "" {
		t.Fatalf("bpRebuildTab did not reset view state: painted=%v loaded=%q", tab.painted, tab.loaded)
	}
	if tab.url != "https://example.com/app" || tab.title != "Example App" || tab.envID != "work" || !tab.pinned {
		t.Fatalf("bpRebuildTab altered metadata: %+v", tab)
	}
}

func TestBpReloadTabOnDeadTabClearsDeadFlag(t *testing.T) {
	a := &App{}
	w := a.bpWorkspace("ws-reload-dead")
	tab := a.bpOpenURL(w, "https://example.com/", "user")
	tab.dead = true
	tab.gone = time.Now()

	a.bpReloadTab(w, tab)

	if tab.dead || !tab.gone.IsZero() {
		t.Fatalf("bpReloadTab on dead tab did not reset crash state: dead=%v gone=%v", tab.dead, tab.gone)
	}
}
