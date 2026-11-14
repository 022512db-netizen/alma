package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestUx9FmtElapsed(t *testing.T) {
	for sec, want := range map[int64]string{-3: "0s", 0: "0s", 45: "45s", 60: "1m 00s", 185: "3m 05s", 3720: "1h 02m", 36000: "10h 00m"} {
		if got := fmtElapsed(sec); got != want {
			t.Errorf("fmtElapsed(%d) = %q, want %q", sec, got, want)
		}
	}
}

// A sidebar title cut short shows itself whole on hover; one that fits
// shows no tooltip repeating it.
func TestUx9TitleTipOnlyWhenCut(t *testing.T) {
	for _, tc := range []struct {
		title string
		tip   bool
	}{{"Short", false}, {"A thread title far too long to fit in this narrow sidebar row at all", true}} {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Padding(40, 40, 40, 40).Width(240).Children(func() {
				row := ui.ButtonBase(c.Key("r")).Height(28).AlignItems(ui.Center).Label(tc.title)
				row.Children(func() {
					txt := ui.Text(c, tc.title).Grow(1).MaxLines(1).Ellipsis("…").FontSize(textSm).FontWeight(500)
					ux9TitleTip(c, row, txt, tc.title)
				})
			})
		}, 600, 300)
		tt.Frame()
		tt.Frame()
		before := len(tt.FindAll(tc.title))
		tt.Move(80, 54)
		for i := 0; i < 60; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		if got := len(tt.FindAll(tc.title)) > before; got != tc.tip {
			t.Errorf("%q: tooltip shown %v, want %v (texts %q)", tc.title, got, tc.tip, tt.Texts())
		}
	}
}
