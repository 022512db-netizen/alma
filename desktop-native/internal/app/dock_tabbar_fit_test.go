package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// The dock header report (Windows, 0.4.499, "更新后右上角的选项挤在一起了"):
// with the thread's Outputs & Sources button docked in the header, the tab
// strip still sized itself as if only pin and close followed it, so with
// counted tabs (Commit, Changes) the last one ran under the button and its
// count badge instead of folding into "…". At every window and dock width,
// sidebar shown or not, each tab and the "…" must be whole and end left of
// the button, and the button left of close.
func TestDockTabBarLeavesRoomForResources(t *testing.T) {
	for _, sidebar := range []bool{true, false} {
		for _, win := range []int{820, 1000, 1280} {
			for _, dockW := range []float32{280, 320, 360, 420} {
				a, tt := narrowApp(t, win, true)
				a.sidebarShown = sidebar
				s := a.artS()
				s.width = dockW
				s.fileWrites = make([]json.RawMessage, 21)
				s.git = &api.ArtGitStatus{Staged: make([]api.ArtGitChange, 12), Unstaged: make([]api.ArtGitChange, 9)}
				for i := 0; i < 4; i++ {
					tt.Advance(500e6)
					tt.Frame()
				}
				res, ok := tt.Find("Outputs & Sources")
				if !ok {
					t.Fatalf("sidebar %v win %d dock %v: Outputs & Sources not in the dock header", sidebar, win, dockW)
				}
				cl, ok := tt.Find(i18n.T("common.close", "Close"))
				if !ok {
					t.Fatalf("sidebar %v win %d dock %v: dock close not rendered", sidebar, win, dockW)
				}
				if res.X+res.W > cl.X+0.5 {
					t.Errorf("sidebar %v win %d dock %v: Outputs %+v runs into close %+v", sidebar, win, dockW, res, cl)
				}
				labels := []string{i18n.T("artifactsUi.moreTabs", "More tabs")}
				for _, tab := range s.tabs() {
					labels = append(labels, tab.title())
				}
				for _, l := range labels {
					for _, r := range tt.FindAll(l) {
						if r.Y > res.Y+res.H || r.Y+r.H < res.Y {
							continue // not in the header row
						}
						// The strip clips: an overrun tab is reported cut to
						// a sliver, never a whole compact tab (26 wide).
						if r.W < artCompactTab-0.5 {
							t.Errorf("sidebar %v win %d dock %v: tab %q clipped to %+v beside Outputs %+v", sidebar, win, dockW, l, r, res)
						}
						if r.X+r.W > res.X+0.5 {
							t.Errorf("sidebar %v win %d dock %v: tab %q %+v runs under Outputs %+v", sidebar, win, dockW, l, r, res)
						}
					}
				}
			}
		}
	}
}
