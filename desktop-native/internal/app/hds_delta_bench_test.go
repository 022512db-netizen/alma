package app

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/herdr/herdrsynth"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdsWire is v as it comes off the wire: JSON numbers are float64s.
func hdsWire[T any](v any) T {
	b, _ := json.Marshal(v)
	var out T
	_ = json.Unmarshal(b, &out)
	return out
}

// BenchmarkHdsListDelta is one herdr change, a working agent's terminal
// title moving as herdr-core sends it, applied to the 480-agent snapshot
// held and the agents list (hdsNav) built for it: the snapshot read again, its
// conversations worked out, the list built, laid out and painted (not
// drawn, as a GPU draws a window's). What every delta costs while agents
// work (TestHerdrIdle measures the same in the whole window, over time).
func BenchmarkHdsListDelta(b *testing.B) {
	f := herdrsynth.Feed{Panes: 480, Spaces: 11, Working: 11}
	raw := hdsWire[map[string]any](f.Snapshot())
	var ticks [][]any // a working pane at each tick, off the wire
	for tick := range 110 {
		i := tick % f.Working
		ticks = append(ticks, []any{i, hdsWire[map[string]any](f.Pane(i, tick))})
	}
	tt, sel := newHdsListBench(b, raw)
	panes := raw["panes"].([]any)
	b.ReportAllocs()
	n := 0
	for b.Loop() {
		d := ticks[n%len(ticks)]
		n++
		// The delta applied as the store applies it: the snapshot held,
		// with the one pane upserted, read again.
		next := maps.Clone(raw)
		ps := slices.Clone(panes)
		ps[d[0].(int)] = d[1]
		next["panes"] = ps
		sel.State.Snapshot = herdr.ParseSnapshot(next)
		sel.State.Seq++
		tt.Invalidate()
		tt.Frame()
	}
}

// BenchmarkHdsListStill is the same list built again with nothing changed
// in it, as every letter typed in the composer, every frame of a click's
// slide and every turn of a working mark builds it.
func BenchmarkHdsListStill(b *testing.B) {
	f := herdrsynth.Feed{Panes: 480, Spaces: 11, Working: 11}
	tt, _ := newHdsListBench(b, hdsWire[map[string]any](f.Snapshot()))
	b.ReportAllocs()
	for b.Loop() {
		tt.Invalidate()
		tt.Frame()
	}
}

// newHdsListBench is the agents list over raw, every workspace's shown.
func newHdsListBench(b *testing.B, raw map[string]any) (*ui.Tester, *hdsSel) {
	b.Setenv("ALMA_NATIVE_PREFS", filepath.Join(b.TempDir(), "ui-prefs.json"))
	store := herdr.NewStore(&herdr.Backend{HostID: herdr.LocalHostID})
	act := herdr.NewActivity(store, nil)
	a, _ := tlApp(40, 0)
	p := theme.Dark()
	sel := hdsSel{Host: &herdr.Host{ID: herdr.LocalHostID}, Store: store, Activity: act,
		State: herdr.State{Connected: true, Live: true, HerdrOnline: true, Available: herdr.AvailYes, Snapshot: herdr.ParseSnapshot(raw), Seq: 1}}
	tt := ui.NewTester(func(c *ui.Context) {
		a.ux3Begin()
		ui.Column(c).Size(300, 900).Background(p.Sidebar).Children(func() { a.hdsNav(c, p, sel) })
	}, 300, 900)
	tt.SetRendering(false)
	tt.SetAccessibility(false) // a tester has a screen reader on
	tt.Frame()
	if err := tt.Click("All"); err != nil { // every workspace's
		b.Fatal(err)
	}
	tt.Advance(time.Second)
	if _, ok := tt.Find("Refactor module 0"); !ok && len(tt.FindAll("Working…")) == 0 {
		b.Fatal("the list shows none of the agents")
	}
	return tt, &sel
}
