package app

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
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

// This computer's whole screen is not streamed on any system: the picture
// would hold the window holding the picture, without end (X:
// @MindfulReturn), and keeping the window out of the capture took it off
// a captured display altogether, Back button and all (Discord: Been on
// macOS, Sloan on Windows). A note stands in its place; another computer,
// or one window alone, still shows.
func TestHdtSelfScreenNoMirror(t *testing.T) {
	theme.RegisterFonts()
	if hdtShieldSupported {
		t.Fatal("this computer's screen streams with Alma's window hidden from captures")
	}

	a := &App{}
	defer func() { hdtMu.Lock(); delete(hdtStates, a); hdtMu.Unlock() }()
	self := &hdtPane{HostID: "local", HostName: "This computer"}
	if !a.hdtSelfMirrors(self) {
		t.Fatal("this computer's whole screen should mirror here")
	}
	if a.hdtSelfMirrors(&hdtPane{HostID: "hq", HostName: "hq", Remote: true}) {
		t.Fatal("another computer's screen was taken for this one")
	}
	a.hdt().remoteWin["local"] = 42
	if a.hdtSelfMirrors(self) {
		t.Fatal("one window alone was taken for the whole screen")
	}
	delete(a.hdt().remoteWin, "local")

	for _, dark := range []bool{false, true} {
		tt := ui.NewTester(func(c *ui.Context) {
			p := a.palette(c)
			ui.Row(c).Fill().Background(p.Background).TextColor(p.Foreground).Children(func() {
				a.hdtRemoteScreen(c, p, self, func() {})
			})
		}, 900, 560)
		tt.SetScale(2)
		tt.SetDark(dark)
		tt.Frame()
		if n := len(a.hdt().remotes); n != 0 {
			t.Fatalf("this computer's screen opened %d stream(s), want none", n)
		}
		if !tt.HasText(i18n.T("herdr.remoteScreen.thisComputer", "This is the computer you're on")) {
			t.Fatal("no note in place of the picture")
		}
		if tt.HasText(i18n.T("herdr.remoteScreen.clickToControl", "Click to control")) {
			t.Fatal("this computer's screen offers control it doesn't take")
		}
		if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
			var buf bytes.Buffer
			_ = png.Encode(&buf, tt.Image())
			_ = os.WriteFile(fmt.Sprintf("%s/self-screen-note-dark%v.png", dir, dark), buf.Bytes(), 0o644)
		}
	}
}
