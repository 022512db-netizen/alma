//go:build e2e

package app

// Herdr agents in Alma's sidebar (hds_merge.go, X: @xyb), against the faked
// herdr of e2e_hds_test.go: off, the sidebar is Alma's own; on, the agents
// sit above the threads, ⌘n counts across both, and an agent opened from
// there keeps Alma's sidebar beside its chat. On the Herdr side ⌘n counts
// its rows as drawn.

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestE2EHdsMerge(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	cl := api.NewClient(base)
	ctx := context.Background()
	set := func(on bool) {
		t.Helper()
		if err := cl.UpdateSettings(ctx, map[string]any{"ui": map[string]any{"sidebarMergeAgents": on}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := cl.UpdateSettings(ctx, map[string]any{
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true},
	}); err != nil {
		t.Fatal(err)
	}
	set(false)
	t.Cleanup(func() { set(false) })
	for _, title := range []string{"Plan the spring trip", "Notes on the garden"} {
		if _, err := cl.CreateThread(ctx, map[string]any{"title": title}); err != nil {
			t.Fatal(err)
		}
	}
	fake := hdsFakeHerdr(t)

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.hdsConnect(fake)
	a.Connect(base)
	t.Cleanup(a.Close)
	e := &artE2E{a: a, tt: tt, p: p, base: base}
	e.settle(t, "connect", func() bool { return a.connected && a.threadsReady && a.hds.reg != nil })
	e.wait(t, "herdr done", func() bool {
		pn := a.hdsSelected().State.Snapshot.FindPane("p4")
		return pn != nil && pn.AgentStatus == herdr.StatusDone
	})
	time.Sleep(600 * time.Millisecond)
	away := func() { tt.Move(900, 780) }
	away()
	e.idle(1200 * time.Millisecond)

	for _, scheme := range []string{"light", "dark"} {
		dark := scheme == "dark"
		a.themeSetting = scheme
		tt.SetDark(dark)
		name := func(s string) string { return "merge-" + scheme + "-" + s }
		set(false)
		e.wait(t, "merge off", func() bool { return !a.hdsMergeOn() })
		a.navigate("")
		e.idle(800 * time.Millisecond)
		if _, ok := tt.Find("Refactor the hosts list"); ok {
			t.Fatal("off: an agent in Alma's sidebar")
		}
		shot(t, tt, name("1-off"))

		set(true)
		e.wait(t, "merge on", func() bool { return a.hdsMergeShows() })
		away()
		e.idle(1200 * time.Millisecond)
		if _, ok := tt.Find("Notes on the garden"); !ok {
			t.Fatal("on: Alma's threads gone")
		}
		if _, ok := tt.Find("Refactor the hosts list"); !ok {
			t.Fatal("on: no agent rows")
		}
		shot(t, tt, name("2-on"))

		// ⌘ held: the numbers run from the agents on into the threads.
		tt.HoldModifiers(ui.Cmd)
		e.idle(300 * time.Millisecond)
		shot(t, tt, name("3-held"))
		tt.HoldModifiers(0)
		if len(a.ux3.order) < 6 || a.ux3.order[0].Pane == "" || a.ux3.order[0].Pane != "p1" {
			t.Fatalf("merged order %+v: blocked p1 first", a.ux3.order)
		}
		var firstThread int
		for i, tg := range a.ux3.order {
			if tg.Thread != "" {
				firstThread = i + 1
				break
			}
		}
		if firstThread == 0 {
			t.Fatalf("no thread numbered: %+v", a.ux3.order)
		}
		// ⌘1: the blocked agent's chat, Alma's sidebar kept.
		tt.Key(ui.Cmd, ui.Key1)
		e.idle(1200 * time.Millisecond)
		if got, want := a.cvRoute(), herdr.PaneRoute(herdr.LocalHostID, "p1"); got != want {
			t.Fatalf("⌘1 route %q, want %q", got, want)
		}
		if !a.hdsMergeHeld() {
			t.Fatal("⌘1: the Herdr sidebar took over")
		}
		away()
		e.idle(600 * time.Millisecond)
		shot(t, tt, name("4-agent-open"))
		// ⌘ the first thread's number: back to Alma.
		tt.Key(ui.Cmd, ui.Key1+ui.Key(firstThread-1))
		e.idle(800 * time.Millisecond)
		if a.cvRoute() != a.ux3.order[firstThread-1].Thread && a.current != a.ux3.order[firstThread-1].Thread {
			t.Fatalf("⌘%d: route %q", firstThread, a.cvRoute())
		}

		// The Herdr side: ⌘2 is its second row as drawn.
		a.navigate(a.hdsSidePath(true))
		e.idle(1200 * time.Millisecond)
		if !a.hdsSidebarOn() || len(a.ux3.order) < 2 {
			t.Fatalf("herdr side: on %v rows %+v", a.hdsSidebarOn(), a.ux3.order)
		}
		want := a.ux3.order[1]
		tt.HoldModifiers(ui.Cmd)
		e.idle(300 * time.Millisecond)
		shot(t, tt, name("5-herdr-held"))
		tt.HoldModifiers(0)
		tt.Key(ui.Cmd, ui.Key2)
		e.idle(1000 * time.Millisecond)
		if got := a.cvRoute(); got != herdr.PaneRoute(want.Host, want.Pane) || a.hdsMergeHeld() {
			t.Fatalf("herdr ⌘2 route %q held %v, want %s", got, a.hdsMergeHeld(), herdr.PaneRoute(want.Host, want.Pane))
		}
		away()
		e.idle(400 * time.Millisecond)
		shot(t, tt, name("6-herdr-open"))
	}
}
