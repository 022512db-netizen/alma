package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// ⌘⇧1–5 on the Usage tab pick the period, in the menu's order.
func TestUx17UsagePeriodKeys(t *testing.T) {
	a := New()
	a.settingsTree = map[string]any{}
	a.showSettings("usage", "")
	tt := ui.NewTester(a.SettingsView, 980, 740)
	tt.Frame()
	st := pageState[usSState](&a.sw, "usage")
	if st.period != "month" {
		t.Fatalf("period %q", st.period)
	}
	for i, want := range usSPeriods {
		tt.Key(ui.Cmd|ui.Shift, ui.Key1+ui.Key(i))
		tt.Frame()
		if st.period != want {
			t.Fatalf("⌘⇧%d: period %q, want %q", i+1, st.period, want)
		}
	}
}
