package app

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// The project sidebar's first row sits as far under the Alma/Herdr tabs as
// the Simple sidebar's first chat: a leftover spacer for the Projects
// header it no longer has made the gap 19.9 there against 13.4 (the user).
func TestSbProjGapUnderTabs(t *testing.T) {
	gap := map[string]float32{}
	for _, mode := range []string{"project", "simple"} {
		s := func(v string) *string { return &v }
		a, _ := liveApp()
		a.hds.reg = herdr.NewRegistry("http://127.0.0.1:1", hdmRemote(), hdsPrefs{})
		a.settingsTree = map[string]any{}
		a.sidebarMode = mode
		a.sb.projFilter = map[string]uint8{}
		a.sb.workspaces = []api.Workspace{{ID: "p1", Name: "Website"}}
		now := time.Now().UTC()
		a.threads = nil
		for i := range 2 {
			a.threads = append(a.threads, api.Thread{ID: fmt.Sprintf("c%d", i), Title: fmt.Sprintf("Chat %d", i), WorkspaceID: s("p1"),
				UpdatedAt: now.Add(-time.Duration(i) * time.Minute).Format(time.RFC3339)})
		}
		a.current = "c0"
		a.sidebarShown = true
		a.sbTouch()
		tt := ui.NewTester(a.View, 1100, 760)
		tt.SetScale(2)
		for range 30 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		tab, ok := tt.Find("Herdr")
		if !ok {
			t.Fatalf("%s: no Herdr tab; texts %q", mode, tt.Texts())
		}
		first := "Chat 0"
		if mode == "project" {
			first = "Website"
		}
		var top float32 = -1
		for _, r := range tt.FindAll(first) {
			if r.X < tab.X+tab.W && r.Y > tab.Y && (top < 0 || r.Y < top) {
				top = r.Y
			}
		}
		if top < 0 {
			t.Fatalf("%s: no %q row under the tabs", mode, first)
		}
		gap[mode] = top - (tab.Y + tab.H)
	}
	if d := gap["project"] - gap["simple"]; math.Abs(float64(d)) > 0.5 {
		t.Fatalf("first row %.3f under the tabs in the project sidebar, %.3f in Simple", gap["project"], gap["simple"])
	}
}
