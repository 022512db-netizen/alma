package app

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// hdsUnitsRef is hdsUnits as it was before it was made cheap (9df533d4d):
// the faster one has to give back the same units.
func hdsUnitsRef(rows []herdr.Conversation) []hdsUnit {
	led0 := map[string]bool{}
	under := map[string]string{}
	for _, cv := range rows {
		if hdsIsLead(cv) {
			led0[cv.Tab.ID] = true
		}
		if cv.Under != "" && cv.Under != cv.Tab.ID {
			under[cv.Tab.ID] = cv.Under
		}
	}
	home := func(cv herdr.Conversation) string {
		t := cv.Tab.ID
		for range 8 {
			u := under[t]
			if u == "" || !led0[u] {
				break
			}
			t = u
		}
		return t
	}
	led := map[string]bool{}
	for _, cv := range rows {
		if hdsIsLead(cv) && home(cv) == cv.Tab.ID {
			led[cv.Tab.ID] = true
		}
	}
	var units []hdsUnit
	at := map[string]int{}
	placed := make([]bool, len(rows))
	for i, cv := range rows {
		h := home(cv)
		switch {
		case hdsIsLead(cv) && h == cv.Tab.ID:
			placed[i] = true
			if _, ok := at[h]; ok {
				continue
			}
			at[h] = len(units)
			units = append(units, hdsUnit{Lead: cv})
		case !led[h]:
			placed[i] = true
			units = append(units, hdsUnit{Lead: cv})
		}
	}
	for i, cv := range rows {
		if placed[i] {
			continue
		}
		if j, ok := at[home(cv)]; ok {
			units[j].Kids = append(units[j].Kids, cv)
		} else {
			units = append(units, hdsUnit{Lead: cv})
		}
	}
	return units
}

// hdsUnitsFeed is a random list: leads and further agents of a few tabs,
// some tabs listed under another (swarm workers, follow-ups, chains of
// them), some leads left out, a duplicate lead now and then. Under is the
// tab's, as hdsSwarmRows fills it in. No loops: with one, which lead the
// old walk ended on hung on its step limit's parity (see
// TestHdsUnitsUnderLoop).
func hdsUnitsFeed(r *rand.Rand) []herdr.Conversation {
	tabs := 1 + r.Intn(12)
	tab := func() string { return fmt.Sprintf("t%d", r.Intn(tabs)) }
	under := map[string]string{}
	for i := 1; i < tabs; i++ {
		if r.Intn(3) == 0 {
			under[fmt.Sprintf("t%d", i)] = fmt.Sprintf("t%d", r.Intn(i))
		}
	}
	n := r.Intn(30)
	rows := make([]herdr.Conversation, 0, n)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.Local).UnixMilli()
	for i := range n {
		var cv herdr.Conversation
		st := []herdr.AgentStatus{herdr.StatusIdle, herdr.StatusIdle, herdr.StatusWorking, herdr.StatusDone, herdr.StatusBlocked}[r.Intn(5)]
		if r.Intn(3) == 0 {
			cv = hdsConv(tab(), st)
		} else {
			cv = hdsKid(tab(), fmt.Sprintf("p%d", i), st, 0)
		}
		cv.Under = under[cv.Tab.ID]
		if r.Intn(5) != 0 {
			cv.Time = now - r.Int63n(int64(10*24*time.Hour/time.Millisecond))
		}
		rows = append(rows, cv)
	}
	return rows
}

func TestHdsUnitsMatchesReference(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.Local)
	for i := range 5000 {
		rows := hdsUnitsFeed(r)
		want := hdsUnitsRef(rows)
		got := hdsUnits(rows)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("feed %d: hdsUnits\n got %v\nwant %v", i, got, want)
		}
		// hdsAttention draws each time section from the settled units
		// sorted and cut into runs (hdsByTimeUnits), where it used to
		// group each section's rows again: the same units either way.
		sorted := hdsUnitsRef(rows)
		sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].time() > sorted[j].time() })
		var wantSec [hdsTCount][]herdr.Conversation
		for _, u := range sorted {
			sec := hdsTimeSection(u.time(), now)
			wantSec[sec] = append(wantSec[sec], u.rows()...)
		}
		// The sections hand back their units: hdsUnits of their rows.
		a := &App{}
		urgent := hdsUrgent(rows)
		wku, stu := a.hdsSectionUnits("", rows, urgent, "", nil)
		wk, st := a.hdsSectionsForHost("", rows, urgent, "", nil)
		if !reflect.DeepEqual(wku, hdsUnitsRef(wk)) || !reflect.DeepEqual(stu, hdsUnitsRef(st)) {
			t.Fatalf("feed %d: section units differ", i)
		}
		units := hdsUnits(rows)
		for sec, su := range hdsByTimeUnits(units, now) {
			if len(wantSec[sec]) == 0 {
				if len(su) != 0 {
					t.Fatalf("feed %d: section %d has %d units, want none", i, sec, len(su))
				}
				continue
			}
			if !reflect.DeepEqual(su, hdsUnitsRef(wantSec[sec])) {
				dump := func(us []hdsUnit) string {
					out := ""
					for _, u := range us {
						out += "[" + hdsUnitDump(u.Lead)
						for _, k := range u.Kids {
							out += " " + hdsUnitDump(k)
						}
						out += "] "
					}
					return out
				}
				all := ""
				for _, cv := range rows {
					all += hdsUnitDump(cv) + " "
				}
				t.Fatalf("feed %d: section %d units differ\nrows %s\n got %s\nwant %s", i, sec, all, dump(su), dump(hdsUnitsRef(wantSec[sec])))
			}
			if !reflect.DeepEqual(hdsUnitsRows(su), wantSec[sec]) {
				t.Fatalf("feed %d: section %d rows differ", i, sec)
			}
		}
		if got := hdsByTime(rows, now); !reflect.DeepEqual(got, wantSec) {
			t.Fatalf("feed %d: hdsByTime differs", i)
		}
	}
}

func hdsUnitDump(cv herdr.Conversation) string {
	return cv.RowID() + ">" + cv.Under
}

// Tabs listed under one another (never meant to happen) still draw every
// row once, in one section or another.
func TestHdsUnitsUnderLoop(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.Local)
	a, b := hdsConv("t3", herdr.StatusIdle), hdsConv("t6", herdr.StatusIdle)
	a.Under, b.Under = "t6", "t3"
	kid := hdsKid("t4", "p", herdr.StatusIdle, now.UnixMilli())
	kid.Under = "t6"
	a.Time, b.Time = now.UnixMilli(), now.Add(-30*time.Hour).UnixMilli()
	rows := []herdr.Conversation{a, b, kid}
	n := 0
	for _, su := range hdsByTimeUnits(hdsUnits(rows), now) {
		n += len(hdsUnitsRows(su))
	}
	if n != len(rows) {
		t.Fatalf("%d rows drawn, want %d", n, len(rows))
	}
}
