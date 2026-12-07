package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// In a window too narrow for the year's calendar, only the days scroll:
// the total and the Less/More legend stay in view under them, clear of
// the scroll bar's strip, instead of riding along with the grid under
// the bar. (Discord: Freedom)
func TestUsageHeatmapFooterStaysInView(t *testing.T) {
	a := New()
	a.settingsTree = map[string]any{}
	a.showSettings("usage", "")
	const w, h = 760, 900
	tt := ui.NewTester(a.SettingsView, w, h)
	tt.Frame()
	st := pageState[usSState](&a.sw, "usage")
	var days []api.UsageActivity
	end := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	for d := end.AddDate(-1, 0, 0); !d.After(end); d = d.AddDate(0, 0, 1) {
		days = append(days, api.UsageActivity{Date: d.Format("2006-01-02"), Count: 100, Level: 2})
	}
	st.stats = map[string]*api.UsageStats{usSKey(st.period, st.filter): {ActivityData: days}}
	st.errs = map[string]error{}
	for range 4 {
		tt.Frame()
	}
	total, ok := tt.Find(fmt.Sprintf("%s tokens in the past year", usSLocale(float64(100*len(days)))))
	if !ok {
		t.Fatalf("no total; %q", tt.Texts())
	}
	// The legend's words on the total's row (the sidebar has a More too).
	onRow := func(s string) (ui.Rect, bool) {
		for _, r := range tt.FindAll(s) {
			if absf(r.Y-total.Y) <= 2 {
				return r, true
			}
		}
		return ui.Rect{}, false
	}
	less, okL := onRow("Less")
	more, okM := onRow("More")
	if !okL || !okM {
		t.Fatalf("legend not on the total's row: total %+v, Less %v, More %v", total, tt.FindAll("Less"), tt.FindAll("More"))
	}
	if more.X+more.W > w || less.X < total.X+total.W {
		t.Fatalf("footer runs out of the window: total %+v, Less %+v, More %+v", total, less, more)
	}
	// Scrolling the calendar leaves the footer where it was.
	tt.Wheel(total.X+20, total.Y-40, -400, 0)
	for range 3 {
		tt.Frame()
	}
	if m2, _ := onRow("More"); m2 != more {
		t.Fatalf("footer scrolled with the grid: More %+v → %+v", more, m2)
	}
}

func absf(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
