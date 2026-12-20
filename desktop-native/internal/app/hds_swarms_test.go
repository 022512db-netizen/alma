package app

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// hdsParentUnderRef is hdsParentUnder as it was before it skipped the
// tabs that cannot be under another (9df533d4d), without dropping loops:
// which tab of a loop it drops hangs on map order.
func hdsParentUnderRef(snap herdr.Snapshot) map[string]string {
	var under map[string]string
	for i, p := range herdr.Leads(snap) {
		t := snap.Tabs[i]
		if p == nil || p.Parent == "" {
			continue
		}
		par := snap.FindPane(p.Parent)
		if par == nil || par.TabID == "" || par.TabID == t.ID || snap.FindTab(par.TabID) == nil {
			continue
		}
		if under == nil {
			under = map[string]string{}
		}
		under[t.ID] = par.TabID
	}
	return under
}

// Random snapshots: panes started from panes of their own tab, of other
// tabs, of panes gone, of tabs gone, duplicate ids and loops now and then.
func TestHdsParentUnderMatchesReference(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for n := range 20000 {
		tabs := 1 + r.Intn(16)
		var snap herdr.Snapshot
		for i := range tabs {
			snap.Tabs = append(snap.Tabs, herdr.Tab{ID: fmt.Sprintf("t%d", i)})
		}
		panes := r.Intn(40)
		par := []int{0, 0, 1, 1, 1, 3}[r.Intn(6)] // how often a pane has a parent
		for i := range panes {
			p := herdr.Pane{ID: fmt.Sprintf("p%d", i), TabID: fmt.Sprintf("t%d", r.Intn(tabs+1))}
			if r.Intn(8) == 0 {
				p.ID = fmt.Sprintf("p%d", r.Intn(i+1))
			}
			if r.Intn(2) == 0 {
				p.Agent = "claude"
			}
			if par > 0 && r.Intn(4) < par {
				p.Parent = fmt.Sprintf("p%d", r.Intn(panes+2))
			}
			snap.Panes = append(snap.Panes, p)
		}
		got, raw := hdsParentUnder(snap), hdsParentUnderRef(snap)
		if !hdsUnderLoops(raw) {
			if !reflect.DeepEqual(got, raw) {
				t.Fatalf("snapshot %d: got %v, want %v\n%+v", n, got, raw, snap)
			}
			continue
		}
		for k, v := range got {
			if raw[k] != v {
				t.Fatalf("snapshot %d: %s under %s, not in %v", n, k, v, raw)
			}
		}
		if hdsUnderLoops(got) {
			t.Fatalf("snapshot %d: %v loops", n, got)
		}
	}
}

func TestHdsSwarmTabsRemembered(t *testing.T) {
	var h hdsSwarmHost
	tabs := func(ids ...string) herdr.Snapshot {
		var s herdr.Snapshot
		for _, id := range ids {
			s.Tabs = append(s.Tabs, herdr.Tab{ID: id})
		}
		return s
	}
	for _, s := range []herdr.Snapshot{tabs(), tabs("b", "a"), tabs("b", "a"), tabs("a", "b"), tabs("a", "c"), tabs("a"), tabs(), tabs("a", "a")} {
		if got, want := h.tabsOf(s), hdsSwarmTabs(s); got != want {
			t.Fatalf("tabsOf %v = %q, want %q", s.Tabs, got, want)
		}
	}
}

func hdsUnderLoops(under map[string]string) bool {
	for id := range under {
		seen := map[string]bool{id: true}
		for cur := under[id]; cur != ""; cur = under[cur] {
			if seen[cur] {
				return true
			}
			seen[cur] = true
		}
	}
	return false
}
