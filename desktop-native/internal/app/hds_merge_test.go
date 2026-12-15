package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func hdsMergeConv(tab string, st herdr.AgentStatus, t int64) herdr.Conversation {
	cv := hdsConv(tab, st)
	cv.Pane.ID = "p-" + tab
	cv.Time = t
	return cv
}

func hdsMergeIDs(us []hdsUnit) string {
	s := ""
	for _, u := range us {
		s += u.Lead.Tab.ID + " "
	}
	return s
}

// The merged list: waiting on you, then working (in herdr's order, so they
// hold still while they run), then finished and unread, then the rest,
// newest first; a shell is left to the Herdr side.
func TestHdsMergeOrder(t *testing.T) {
	doneUnread := hdsMergeConv("du", herdr.StatusDone, 50)
	doneUnread.Unread = true
	list := []herdr.Conversation{
		hdsMergeConv("old", herdr.StatusIdle, 10),
		hdsMergeConv("w1", herdr.StatusWorking, 5),
		{Tab: herdr.Tab{ID: "sh"}, Pane: herdr.Pane{ID: "p-sh", AgentStatus: herdr.StatusWorking}, Time: 99}, // no agent
		hdsMergeConv("new", herdr.StatusIdle, 40),
		doneUnread,
		hdsMergeConv("w2", herdr.StatusWorking, 90),
		hdsMergeConv("b", herdr.StatusBlocked, 1),
		hdsMergeConv("read", herdr.StatusDone, 60), // read: settled, by its time
	}
	if got, want := hdsMergeIDs(hdsMergeOrder(list)), "b w1 w2 du read new old "; got != want {
		t.Fatalf("order %q, want %q", got, want)
	}
	if got := hdsMergeOrder([]herdr.Conversation{list[2]}); len(got) != 0 {
		t.Fatalf("shells only: %q", hdsMergeIDs(got))
	}
}

// The first few show; the open agent shows wherever it stands, and all
// show once opened.
func TestHdsMergeShown(t *testing.T) {
	var list []herdr.Conversation
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		list = append(list, hdsMergeConv(id, herdr.StatusIdle, 0))
	}
	units := hdsUnits(list)
	if got := hdsMergeIDs(hdsMergeShown(units, false, "")); got != "a b c d e " {
		t.Fatalf("tray %q", got)
	}
	if got := hdsMergeIDs(hdsMergeShown(units, false, "g")); got != "a b c d e g " {
		t.Fatalf("with the open one %q", got)
	}
	if got := hdsMergeIDs(units); got != "a b c d e f g " {
		t.Fatalf("hdsMergeShown changed its input: %q", got)
	}
	if got := hdsMergeIDs(hdsMergeShown(units, true, "")); got != "a b c d e f g " {
		t.Fatalf("all %q", got)
	}
}

// Off by default: Alma's sidebar is as it was until the switch is on, and
// it needs both sides in use. Without herdr there is nothing to merge.
func TestHdsMergeDefaultOff(t *testing.T) {
	if v, ok := settingsDefaults[hdsMergePath]; !ok || v != false || hdsMergeDefault {
		t.Fatalf("default %v (set %v)", v, ok)
	}
	a := &App{}
	if a.hdsMergeOn() {
		t.Fatal("on with nothing set")
	}
	a.settingsTree = map[string]any{"ui": map[string]any{"sidebarMergeAgents": true}}
	if !a.hdsMergeOn() {
		t.Fatal("off with the switch on")
	}
	if _, _, ok := a.hdsMergeUnits(); ok || a.hdsMergeShows() {
		t.Fatal("no herdr, yet agents to show")
	}
	a.settingsTree = map[string]any{"ui": map[string]any{"sidebarMergeAgents": true}, "general": map[string]any{"herdrEnabled": false}}
	if a.hdsMergeOn() {
		t.Fatal("on with Use Herdr off")
	}
}

// An agent opened from Alma's sidebar keeps it beside its chat; the hold
// ends once the route leaves the agent, or with the switch off.
func TestHdsMergeHeld(t *testing.T) {
	a, _ := liveApp()
	a.settingsTree = map[string]any{"ui": map[string]any{"sidebarMergeAgents": true}}
	a.ux3Open(ux3Target{Host: herdr.LocalHostID, Pane: "p1", Merged: true})
	if got, want := a.cvRoute(), herdr.PaneRoute(herdr.LocalHostID, "p1"); got != want {
		t.Fatalf("route %q, want %q", got, want)
	}
	if !a.hdsOn() || !a.hdsMergeHeld() || a.hdsSidebarOn() || a.hdsShownSide() != hdsSideAlma {
		t.Fatalf("held: on %v held %v herdr sidebar %v side %d", a.hdsOn(), a.hdsMergeHeld(), a.hdsSidebarOn(), a.hdsShownSide())
	}
	a.settingsTree = nil
	if a.hdsMergeHeld() || !a.hdsSidebarOn() {
		t.Fatal("held with the switch off")
	}
	a.settingsTree = map[string]any{"ui": map[string]any{"sidebarMergeAgents": true}}
	a.navigate("t1")
	if a.hdsMergeHeld() {
		t.Fatal("held on an Alma thread")
	}
	// From the Herdr side's own list: no hold.
	a.hds.mergeStay = false
	a.ux3Open(ux3Target{Host: herdr.LocalHostID, Pane: "p2"})
	if a.hdsMergeHeld() || !a.hdsSidebarOn() || a.hdsShownSide() != hdsSideHerdr {
		t.Fatal("an agent opened from the Herdr side turned the sidebar to Alma's")
	}
}

// ⌘n is the nth row as drawn, threads and agents alike: an agent drawn
// twice keeps its first number, and past nine there are none.
func TestUx3Targets(t *testing.T) {
	a, _ := liveApp()
	a.ux3Begin()
	if n := a.ux3Agent("h", "p1", true); n != 1 {
		t.Fatalf("first agent %d", n)
	}
	if n := a.ux3Agent("h", "p2", true); n != 2 {
		t.Fatalf("second agent %d", n)
	}
	if n := a.ux3Agent("h", "p1", true); n != 1 {
		t.Fatalf("again %d", n)
	}
	if n := a.ux3Row("t1"); n != 3 {
		t.Fatalf("thread after the agents %d", n)
	}
	for i := 0; i < 6; i++ {
		a.ux3Row("x" + itoa(i))
	}
	if n := a.ux3Row("tenth"); n != 0 {
		t.Fatalf("tenth row numbered %d", n)
	}
	a.ux3Begin()
	if tg, ok := ux3Pick(a.ux3.order, 2); !ok || tg.Pane != "p2" || !tg.Merged {
		t.Fatalf("⌘2 %+v %v", tg, ok)
	}
	if tg, ok := ux3Pick(a.ux3.order, 3); !ok || tg.Thread != "t1" {
		t.Fatalf("⌘3 %+v %v", tg, ok)
	}
	if _, ok := ux3Pick(a.ux3.order, 10); ok {
		t.Fatal("⌘10")
	}
	if _, ok := ux3Pick(nil, 1); ok {
		t.Fatal("⌘1 with no rows")
	}
	// ⌘3 opens the thread; ⌘1 the agent, with Alma's sidebar kept.
	a.current = "other"
	tg, _ := ux3Pick(a.ux3.order, 3)
	a.ux3Open(tg)
	if a.current != "t1" {
		t.Fatalf("⌘3 opened %q", a.current)
	}
	a.settingsTree = map[string]any{"ui": map[string]any{"sidebarMergeAgents": true}}
	tg, _ = ux3Pick(a.ux3.order, 1)
	a.ux3Open(tg)
	if a.cvRoute() != herdr.PaneRoute("h", "p1") || !a.hds.mergeStay {
		t.Fatalf("⌘1 route %q stay %v", a.cvRoute(), a.hds.mergeStay)
	}
}

func TestHdsAutoSwitchSidebarSetting(t *testing.T) {
	if v, ok := settingsDefaults[hdsAutoSwitchPath]; !ok || v != true {
		t.Fatalf("settingsDefaults[%q] = %v (ok=%v), want true", hdsAutoSwitchPath, v, ok)
	}
	a, _ := liveApp()
	if !a.hdsAutoSwitchOn() {
		t.Fatal("autoSwitchSidebar should default to true")
	}

	// Default on: opening a Herdr pane from Alma switches sidebar to Herdr,
	// and opening an Alma thread from Herdr switches sidebar to Alma.
	a.navigate("t1")
	a.leadOpen(api.LeadOpen{Pane: "p1"})
	if !a.hdsOn() || !a.hdsSidebarOn() || a.hdsShownSide() != hdsSideHerdr {
		t.Fatalf("default on Alma->Herdr: on=%v sidebar=%v shown=%d", a.hdsOn(), a.hdsSidebarOn(), a.hdsShownSide())
	}
	a.leadOpen(api.LeadOpen{ThreadID: "t1"})
	if a.hdsOn() || a.hdsSidebarOn() || a.hdsShownSide() != hdsSideAlma {
		t.Fatalf("default on Herdr->Alma: on=%v sidebar=%v shown=%d", a.hdsOn(), a.hdsSidebarOn(), a.hdsShownSide())
	}

	// Turned off: Herdr -> Alma opens the Alma thread while keeping Herdr's sidebar.
	a.settingsTree = map[string]any{"general": map[string]any{"autoSwitchSidebar": false}}
	if a.hdsAutoSwitchOn() {
		t.Fatal("autoSwitchSidebar should be false when disabled")
	}
	a.hdsOpenPane(herdr.LocalHostID, "p1")
	if !a.hdsSidebarOn() || a.hdsShownSide() != hdsSideHerdr {
		t.Fatalf("starting on Herdr: sidebar=%v shown=%d", a.hdsSidebarOn(), a.hdsShownSide())
	}
	a.leadOpen(api.LeadOpen{ThreadID: "t1"})
	if a.current != "t1" {
		t.Fatalf("current = %q, want t1", a.current)
	}
	if !a.hdsSidebarOn() || a.hdsShownSide() != hdsSideHerdr || a.hdsSideHold() != hdsHoldHerdr {
		t.Fatalf("off Herdr->Alma should hold Herdr sidebar: sidebar=%v shown=%d hold=%d", a.hdsSidebarOn(), a.hdsShownSide(), a.hdsSideHold())
	}
	// Opening a Herdr pane again clears hold and stays on Herdr.
	a.hdsOpenPane(herdr.LocalHostID, "p2")
	if a.hdsSideHold() != hdsHoldNone || !a.hdsSidebarOn() {
		t.Fatalf("back to Herdr pane: hold=%d sidebar=%v", a.hdsSideHold(), a.hdsSidebarOn())
	}

	// Turned off: Alma -> Herdr opens the Herdr pane while keeping Alma's sidebar.
	a.hds.sideHold = hdsHoldNone
	a.navigate("t1")
	if a.hdsSidebarOn() || a.hdsShownSide() != hdsSideAlma {
		t.Fatalf("starting on Alma: sidebar=%v shown=%d", a.hdsSidebarOn(), a.hdsShownSide())
	}
	a.leadOpen(api.LeadOpen{Pane: "p3"})
	if a.cvRoute() != herdr.PaneRoute(herdr.LocalHostID, "p3") {
		t.Fatalf("route = %q, want p3", a.cvRoute())
	}
	if a.hdsSidebarOn() || a.hdsShownSide() != hdsSideAlma || a.hdsSideHold() != hdsHoldAlma {
		t.Fatalf("off Alma->Herdr should hold Alma sidebar: sidebar=%v shown=%d hold=%d", a.hdsSidebarOn(), a.hdsShownSide(), a.hdsSideHold())
	}
	// Explicit release switches sidebar to match the open Herdr pane.
	a.hds.sideHold = hdsHoldNone
	if !a.hdsSidebarOn() || a.hdsShownSide() != hdsSideHerdr {
		t.Fatalf("after releasing hold: sidebar=%v shown=%d", a.hdsSidebarOn(), a.hdsShownSide())
	}
}
