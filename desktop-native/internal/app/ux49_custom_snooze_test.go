package app

import (
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUx49At(t *testing.T) {
	now := time.Date(2026, 11, 15, 10, 0, 0, 0, time.Local)
	for _, c := range []struct {
		date, clock string
		ok          bool
		want        string
	}{
		{"2026-11-15", "18:30", true, "2026-11-15 18:30"},
		{"2026-11-15", "9:00", false, "2026-11-15 09:00"}, // past
		{"2026-11-20", "0930", true, "2026-11-20 09:30"},
		{"2026-11-16", "9", true, "2026-11-16 09:00"},
		{"2026-11-16", "25:00", false, ""},
		{"", "10:00", false, ""},
	} {
		at, ok := ux49At(c.date, c.clock, now)
		if ok != c.ok || c.want != "" && at.Format("2006-01-02 15:04") != c.want {
			t.Errorf("%s %s: %v %v", c.date, c.clock, at, ok)
		}
	}
}

// Snooze → Custom… opens the dialog; a time ahead snoozes until it.
func TestUx49CustomSnoozeUI(t *testing.T) {
	a, _ := liveApp()
	now := time.Now().UTC().Format(time.RFC3339)
	a.threads = append(a.threads, api.Thread{ID: "t2", Title: "Second thread", UpdatedAt: now})
	a.goneThreads = map[string]bool{}
	for _, dark := range []bool{false, true} {
		tt := ui.NewTester(a.View, 1100, 760)
		tt.SetScale(2)
		tt.SetDark(dark)
		frames := func() {
			for i := 0; i < 20; i++ {
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
		}
		snap := func(name string) {
			dir := os.Getenv("UX49_SHOTS")
			if dir == "" {
				return
			}
			if dark {
				name += "-dark"
			}
			f, _ := os.Create(dir + "/" + name + ".png")
			png.Encode(f, tt.Image())
			f.Close()
		}
		frames()
		if err := tt.RightClick("Second thread"); err != nil {
			t.Fatal(err)
		}
		frames()
		sn := tt.FindAll("Snooze")
		m := sn[len(sn)-1]
		tt.ClickAt(m.X+m.W/2, m.Y+m.H/2)
		frames()
		r, ok := tt.Find("Custom…")
		if !ok {
			t.Fatalf("no Custom…: %v", tt.Texts())
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		frames()
		snap("ux49-1-menu")
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		frames()
		if !ux49.open || !tt.HasText("Snooze until") {
			t.Fatalf("dialog: %v", tt.Texts())
		}
		snap("ux49-2-dialog")
		if dark {
			ux49.open = false
			frames()
			break
		}
		at := time.Now().Add(26 * time.Hour)
		ux49.date, ux49.time = at.Format("2006-01-02"), at.Format("15:04")
		frames()
		bs := tt.FindAll("Snooze")
		b := bs[len(bs)-1]
		tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
		frames()
		if ux49.open {
			t.Fatal("dialog still open")
		}
		got := ux28Until(a.threadByID("t2"))
		if got.Local().Format("2006-01-02 15:04") != at.Format("2006-01-02 15:04") {
			t.Fatalf("snoozed until %v, want %v", got, at)
		}
		a.ux28Unsnooze("t2", false)
		tt.Advance(6 * time.Second)
		frames()
	}
}
