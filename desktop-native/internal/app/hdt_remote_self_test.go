package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type hdtFakeDriver struct{ sent []string }

func (d *hdtFakeDriver) Pointer(action string, x, y float64) {
	d.sent = append(d.sent, fmt.Sprintf("pointer %s %.2f %.2f", action, x, y))
}
func (d *hdtFakeDriver) Scroll(x, y, dx, dy float64) {
	d.sent = append(d.sent, fmt.Sprintf("scroll %.0f %.0f", dx, dy))
}
func (d *hdtFakeDriver) Key(key string)   { d.sent = append(d.sent, "key "+key) }
func (d *hdtFakeDriver) Text(text string) { d.sent = append(d.sent, "text "+text) }

// hdtRemoteDrive sends a hover, a click, a scroll and typed text through
// the surface's input handler and returns what reached the driver.
func hdtRemoteDrive(self bool) []string {
	st := &hdtRemoteState{self: self}
	drv := &hdtFakeDriver{}
	h := hdtRemoteInput(st, drv, 200, 100)
	t0 := time.Unix(1000, 0)
	for _, ev := range []ui.InputEvent{
		{Kind: ui.InputPointerMove, X: 50, Y: 50, Time: t0},
		{Kind: ui.InputPointerMove, X: 100, Y: 50, Time: t0.Add(time.Second)},
		{Kind: ui.InputPointerDown, X: 100, Y: 50, Time: t0.Add(2 * time.Second)},
		{Kind: ui.InputPointerUp, X: 100, Y: 50, Clicks: 1, Time: t0.Add(2 * time.Second)},
		{Kind: ui.InputScroll, X: 100, Y: 50, DY: 3},
		{Kind: ui.InputText, Text: "a"},
	} {
		h(ev)
	}
	return drv.sent
}

// A remote computer's screen is driven by hovering, clicking, scrolling
// and typing over it.
func TestHdtRemoteInputDrivesRemote(t *testing.T) {
	got := hdtRemoteDrive(false)
	want := []string{"pointer move 0.25 0.50", "pointer move 0.50 0.50", "pointer click 0.50 0.50", "scroll 0 -3", "text a"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("remote input = %q, want %q", got, want)
	}
}

// This computer's own screen takes no input: a hover there warped the
// real cursor out of the picture so the mouse could never enter it, and
// a click or key would land on Alma's window and come back again
// (X: @Xezn_w).
func TestHdtRemoteInputSelfIsWatchOnly(t *testing.T) {
	if got := hdtRemoteDrive(true); len(got) != 0 {
		t.Fatalf("own screen sent %q, want nothing", got)
	}
}
