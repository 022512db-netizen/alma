//go:build e2e

package app

// d1: origin/main 5fd539b2..fa36d670 catch-up.
//   - TestE2ED1Ambient*: 2cdc7e3e, looping indicators rest in a background
//     window, the shared clock slows to 10 fps, shimmers share one phase,
//     the herdr "needs input" ping stops after 4 pulses.
//   - TestE2ED1HerdrNotify: ce7e9fa3, General › Notifications.
//   - TestE2ED1HdsBrowse: f660c43b, New workspace › Choose….
//   - TestE2ED1LongImage: ecab774a, a long image attached as slices.

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// d1Count counts what happens over d of the tester's clock.
func d1Count(tt *ui.Tester, n *int, d time.Duration) int {
	*n = 0
	tt.Advance(d)
	return *n
}

// d1Moves reports whether the window's picture changes as the tester's
// clock moves on 100ms: what moves by painting alone builds no frame.
func d1Moves(tt *ui.Tester) bool {
	var a, b bytes.Buffer
	_ = png.Encode(&a, tt.Image())
	tt.Advance(100 * time.Millisecond)
	_ = png.Encode(&b, tt.Image())
	return !bytes.Equal(a.Bytes(), b.Bytes())
}

// TestE2ED1Ambient: busy decorations move while the window is focused, the
// shimmers and the sprite by painting themselves alone, and ask for nothing
// once it is behind another app.
func TestE2ED1Ambient(t *testing.T) {
	a := New()
	p := theme.Light()
	builds := 0
	view := func(c *ui.Context) {
		builds++
		ui.Column(c).Gap(8).Padding(16).Background(p.Background).Children(func() {
			hdcShimmer(c, p, "d1-shim", "Thinking about the build…", 13)
			a.msgLabel(c, p, "Reading", "internal/app/view.go", p.Foreground, true)
			ui.Row(c).Gap(12).Children(func() {
				tkWorkingDots(c, p.Foreground)
				hdcBusy(c)
				hdsStatusDot(c, p, herdr.StatusBlocked)
			})
		})
	}
	tt := ui.NewTester(view, 360, 160)
	tt.SetScale(2)
	tt.Frame()
	shot(t, tt, "d1-ambient-0")
	// The ping's 4 pulses are over by 4s; the shimmer goes on.
	tt.Advance(4200 * time.Millisecond)
	// The endless animations' rate (ui's LoopFrame), not one a refresh:
	// each frame builds the whole window again (X: susie3306). The working
	// dots still build; the shimmers and the sprite only paint.
	tt.SetRefreshRate(120)
	if n := d1Count(tt, &builds, time.Second); n > 35 {
		t.Errorf("focused: %d builds in 1s at 120 Hz, want at most the endless animations' ~30", n)
	}
	if !d1Moves(tt) {
		t.Error("focused: the decorations stood still")
	}
	shot(t, tt, "d1-ambient-focused")

	tt.SetFocused(false)
	tt.Advance(50 * time.Millisecond)
	shot(t, tt, "d1-ambient-inactive")
	if n := d1Count(tt, &builds, 2*time.Second); n != 0 {
		t.Errorf("background window: %d builds in 2s, want 0", n)
	}
	if tt.FramePending() {
		t.Error("background window still asks for a frame")
	}
	if d1Moves(tt) {
		t.Error("background window: the decorations still paint as they move")
	}

	tt.SetFocused(true)
	tt.Advance(50 * time.Millisecond)
	if !d1Moves(tt) {
		t.Error("refocused: the shimmer did not come back")
	}
}

// TestE2ED1AmbientPing: the blocked dot pings 4 times, then holds still.
func TestE2ED1AmbientPing(t *testing.T) {
	p := theme.Light()
	builds := 0
	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		ui.Box(c).Padding(12).Background(p.Background).Children(func() { hdsStatusDot(c, p, herdr.StatusBlocked) })
	}, 40, 40)
	tt.SetScale(2)
	tt.Frame()
	if !tt.FramePending() {
		t.Fatal("no ping")
	}
	if n := d1Count(tt, &builds, 3800*time.Millisecond); n < 100 {
		t.Errorf("pinging: %d builds in 3.8s", n)
	}
	tt.Advance(400 * time.Millisecond)
	if n := d1Count(tt, &builds, 2*time.Second); n != 0 || tt.FramePending() {
		t.Errorf("after 4 pulses: %d builds in 2s (pending %v), want a still dot", n, tt.FramePending())
	}
	// Reduced motion: no ping at all (motion-reduce:hidden).
	tt2 := ui.NewTester(func(c *ui.Context) { hdsStatusDot(c, p, herdr.StatusBlocked) }, 40, 40)
	tt2.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
	tt2.Frame()
	if tt2.FramePending() {
		t.Error("reduced motion still pings")
	}
}

// TestE2ED1AmbientClock: the shared clock ticks 25×/s, 10×/s behind
// another app, for the view (p3ClockLoop) and the painted orb alike.
func TestE2ED1AmbientClock(t *testing.T) {
	p := theme.Light()
	builds, paints := 0, 0
	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		_ = p3ClockLoop(c, 2*time.Second)
		tick := d1ClockTickOf(c)
		ui.Box(c).Size(20, 20).Background(p.Background).Draw(func(pt *ui.Painter, r ui.Rect) {
			paints++
			cvOrbDraw(pt, r, false, tick)
		})
	}, 40, 40)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	b := d1Count(tt, &builds, time.Second)
	paints = 0
	tt.Advance(time.Second)
	if b < 22 || b > 28 || paints < 22 || paints > 28 {
		t.Errorf("focused: %d builds, %d paints a second, want 25", b, paints)
	}
	tt.SetFocused(false)
	tt.Advance(200 * time.Millisecond)
	b = d1Count(tt, &builds, time.Second)
	paints = 0
	tt.Advance(time.Second)
	if b < 8 || b > 12 || paints < 8 || paints > 12 {
		t.Errorf("background: %d builds, %d paints a second, want 10", b, paints)
	}
}

// TestE2ED1AmbientPhase: two shimmer labels shown 370ms apart sweep in step.
func TestE2ED1AmbientPhase(t *testing.T) {
	p := theme.Light()
	second := false
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Gap(8).Padding(8).Background(p.Background).Children(func() {
			ui.Box(c).Width(220).Children(func() { hdcShimmer(c, p, "a", "Thinking…", 13) })
			if second {
				ui.Box(c).Width(220).Children(func() { hdcShimmer(c, p, "b", "Thinking…", 13) })
			}
		})
	}, 240, 80)
	tt.SetScale(2)
	tt.Frame()
	tt.Advance(370 * time.Millisecond)
	second = true
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	rs := tt.FindAll("Thinking…")
	if len(rs) != 2 {
		t.Fatalf("labels: %v", rs)
	}
	img := tt.Image()
	diff := 0
	for y := 0; y < int(rs[0].H*2); y++ {
		for x := 0; x < int(rs[0].W*2); x++ {
			c0 := img.RGBAAt(int(rs[0].X*2)+x, int(rs[0].Y*2)+y)
			c1 := img.RGBAAt(int(rs[1].X*2)+x, int(rs[1].Y*2)+y)
			if c0 != c1 {
				diff++
			}
		}
	}
	shot(t, tt, "d1-ambient-phase")
	if diff > 0 {
		t.Errorf("the two shimmers differ in %d pixels: out of phase", diff)
	}
}

// TestE2ED1HerdrNotify: General › Notifications, on by default; off
// is saved and gates the herdr desktop alerts.
func TestE2ED1HerdrNotify(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.SettingsView, 980, 740)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "settings", 20*time.Second, tt, func() bool { return a.settingsTree != nil })
	settle := func(d time.Duration) {
		end := time.Now().Add(d)
		for time.Now().Before(end) {
			select {
			case fn := <-p.ch:
				fn()
			default:
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
			time.Sleep(2 * time.Millisecond)
		}
	}
	settle(800 * time.Millisecond)
	if !a.d1HerdrNotificationsEnabled() {
		t.Error("herdr notifications off by default")
	}
	const label = "Notify when an agent asks or finishes"
	for i := 0; i < 40; i++ {
		if r, ok := tt.Find(label); ok && r.Y > 60 && r.Y < 500 {
			break
		}
		tt.Scroll(600, 400, 0, 120)
		settle(60 * time.Millisecond)
	}
	if _, ok := tt.Find(label); !ok {
		t.Fatalf("no Notifications card: %v", tt.Texts())
	}
	tt.Move(1, 1)
	settle(1400 * time.Millisecond)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		settle(400 * time.Millisecond)
		shot(t, tt, artScheme(dark)+"-d1-herdr-notify")
	}
	tt.SetDark(false)
	// The switch is the rightmost element labelled with the row's text.
	all := tt.FindAll(label)
	if len(all) == 0 {
		t.Fatal("no switch")
	}
	sw := all[0]
	for _, r := range all {
		if r.X > sw.X {
			sw = r
		}
	}
	tt.ClickAt(sw.X+sw.W/2, sw.Y+sw.H/2)
	settle(300 * time.Millisecond)
	if a.sw.on("general.herdrNotifications") {
		t.Fatal("switch did not turn off")
	}
	tt.Move(1, 1)
	settle(400 * time.Millisecond)
	shot(t, tt, "light-d1-herdr-notify-off")
	a.saveSettings()
	p.until(t, "saved", 10*time.Second, tt, func() bool { return !a.sw.saving && !a.sw.dirty() })
	if a.d1HerdrNotificationsEnabled() {
		t.Error("main window still notifies after the switch was saved off")
	}
	raw, err := api.NewClient(base).Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var g map[string]any
	_ = json.Unmarshal(raw["general"], &g)
	if v, ok := g["herdrNotifications"].(bool); !ok || v {
		t.Errorf("saved general.herdrNotifications = %v", g["herdrNotifications"])
	}
	// The gate: an alert while off is dropped before the dedupe sees it.
	a.hdsAlert(herdr.Alert{Key: "h:p1:blocked", Title: "Fix", Body: "Needs input", Path: "/agents/local/p1"})
	if a.hds.gate.Allow(herdr.Alert{Key: "h:p1:blocked", Title: "Fix", Body: "Needs input", Path: "/agents/local/p1"}, "") == false {
		t.Error("the alert reached the gate while notifications were off")
	}
}

// TestE2ED1HdsBrowse: New workspace's folder row gets "Choose…" on this
// computer, which fills the field from the native folder picker.
func TestE2ED1HdsBrowse(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	if err := api.NewClient(base).UpdateSettings(context.Background(), map[string]any{
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true},
	}); err != nil {
		t.Fatal(err)
	}
	fake := hdsFakeHerdr(t)
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.hdsConnect(fake)
	a.Connect(base)
	t.Cleanup(a.Close)
	e := &artE2E{a: a, tt: tt, p: p, base: base}
	e.settle(t, "connect", func() bool { return a.connected && a.threadsReady && a.hds.reg != nil })
	e.wait(t, "herdr live", func() bool {
		sel := a.hdsSelected()
		return sel.Store != nil && sel.State.Live && len(sel.State.Snapshot.Panes) == 5
	})
	if err := tt.Click("Herdr"); err != nil {
		t.Fatal(err)
	}
	e.idle(600 * time.Millisecond)
	picked := "/Users/me/code/picked"
	d1HdsPickHook = func() string { return picked }
	t.Cleanup(func() { d1HdsPickHook = nil })
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		a.hdsOpenNewWorkspace(a.hdsSelected())
		tt.Move(900, 780)
		e.idle(800 * time.Millisecond)
		shot(t, tt, artScheme(dark)+"-d1-newws")
		if dark {
			break
		}
		r, ok := tt.Find("Choose…")
		if !ok {
			t.Fatalf("no Choose… button: %v", tt.Texts())
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		e.idle(300 * time.Millisecond)
		shot(t, tt, "light-d1-newws-hover")
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		e.idle(300 * time.Millisecond)
		if a.hds.newWsFolder != picked {
			t.Errorf("folder %q after Choose…, want %q", a.hds.newWsFolder, picked)
		}
		tt.Move(900, 780)
		e.idle(300 * time.Millisecond)
		shot(t, tt, "light-d1-newws-picked")
		tt.Key(0, ui.KeyEscape)
		e.idle(600 * time.Millisecond)
	}
	// A remote computer's folders are browsed in the dialog, not this Mac's picker.
	rt := ui.NewTester(func(c *ui.Context) {
		a.d1HdsFolderRow(c, theme.Light(), nil, false, func() { ui.Text(c, "~/projects/app") })
	}, 400, 60)
	rt.Frame()
	if !rt.HasText("Choose…") {
		t.Error("no Choose… on a remote computer")
	}
}

// TestE2ED1LongImage: a 300×4000 screenshot is attached as its slices, in
// order, each named "<name> (i of n).jpg".
func TestE2ED1LongImage(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	if err := api.NewClient(base).UpdateSettings(context.Background(), map[string]any{
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true},
	}); err != nil {
		t.Fatal(err)
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady })
	tt.Move(700, 60)
	tt.Advance(800 * time.Millisecond)

	const w, h = 300, 4000
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(y * 255 / h), 120, uint8(255 - y*255/h), 255})
		}
	}
	fp := filepath.Join(t.TempDir(), "chat log.png")
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	_ = os.WriteFile(fp, buf.Bytes(), 0o644)
	want := len(d1PlanImageSlices(w, h))
	if want < 2 {
		t.Fatalf("plan has %d slices", want)
	}
	go a.cmpAddPath("", fp)
	p.until(t, "slices uploaded", 20*time.Second, tt, func() bool {
		at := a.cmp.atts[""]
		return len(at) == 1 && !at[0].uploading && len(at[0].slices) == want
	})
	// One chip for one image (Lifesign); its slices go out in its place.
	parts := cmpParts("", a.cmp.atts[""])
	if len(parts) != want {
		t.Fatalf("sent %d parts, want %d", len(parts), want)
	}
	for i, pt := range parts {
		if name := d1SliceName("chat log.png", i, want, "image/jpeg"); pt.Filename != name || pt.MediaType != "image/jpeg" || pt.URL == "" {
			t.Errorf("slice %d: %q %q %q, want %q image/jpeg", i, pt.Filename, pt.MediaType, pt.URL, name)
		}
	}
	tt.Move(700, 60)
	tt.Advance(800 * time.Millisecond)
	shot(t, tt, "light-d1-long-image")
}
