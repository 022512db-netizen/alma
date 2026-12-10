package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestMcCopySweepAlpha(t *testing.T) {
	// Top line starts fading in ahead of the bottom line during the cascade.
	top := mcCopySweepAlpha(100*time.Millisecond, 0, 6, false)
	bot := mcCopySweepAlpha(100*time.Millisecond, 5, 6, false)
	if top <= 0.8 || bot != 0 {
		t.Fatalf("at 100ms: top=%.3f bot=%.3f, want top>0.8 and bot==0", top, bot)
	}
	// Every band is fully lit during the calm hold window.
	holdAt := mcSweepCascade + mcSweepHold/2
	for i := range 6 {
		if a := mcCopySweepAlpha(holdAt, i, 6, false); a < 0.99 {
			t.Fatalf("hold band %d = %.3f, want 1", i, a)
		}
	}
	// Releases smoothly back to 0 at completion.
	midOut := mcCopySweepAlpha(mcSweepCascade+mcSweepHold+mcSweepOut/2, 2, 6, false)
	if midOut <= 0 || midOut >= 1 {
		t.Fatalf("mid fade-out = %.3f, want (0, 1)", midOut)
	}
	if end := mcCopySweepAlpha(mcSweepTotal, 5, 6, false); end != 0 {
		t.Fatalf("end = %.3f, want 0", end)
	}
	// Reduced motion uses a gentle uniform fade that ends by 320ms.
	r0 := mcCopySweepAlpha(0, 0, 6, true)
	r5 := mcCopySweepAlpha(0, 5, 6, true)
	if r0 != r5 || r0 <= 0 {
		t.Fatalf("reduce motion at 0ms: top=%.3f bot=%.3f", r0, r5)
	}
	if rend := mcCopySweepAlpha(320*time.Millisecond, 0, 6, true); rend != 0 {
		t.Fatalf("reduce motion end = %.3f, want 0", rend)
	}
}

func TestMcIsCountdownTick(t *testing.T) {
	cases := []struct {
		prev, cur string
		want      bool
	}{
		{"Resend in 29s", "Resend in 28s", true},
		{"Running 9s", "Running 10s", true},
		{"00:12", "00:13", true},
		{"3 秒", "2 秒", true},
		{"Start", "Verifying…", false},
		{"Pause 1 month", "Pause 2 months", false},
		{"go", "Copied", false},
		{"same", "same", false},
	}
	for _, tc := range cases {
		if got := mcIsCountdownTick(tc.prev, tc.cur); got != tc.want {
			t.Errorf("mcIsCountdownTick(%q, %q) = %v, want %v", tc.prev, tc.cur, got, tc.want)
		}
	}
}

func TestMcSegmentedPillSlidesOnFirstSwitchAndSettles(t *testing.T) {
	theme.RegisterFonts()
	p := theme.Light()
	val := "a"
	opts := []selOpt{
		{value: "a", label: "First"},
		{value: "b", label: "Second"},
		{value: "c", label: "Third"},
	}
	var pill *mcPillState
	view := func(c *ui.Context) {
		ui.Row(c).Padding(16).Gap(12).Children(func() {
			row := ui.Row(c.Key("mc-track")).Padding(2).Gap(2)
			pill = mcBeginPill(row, 5, p.Background, false)
			row.Children(func() {
				for _, o := range opts {
					b := ui.ButtonBase(c.Key(o.value)).Height(22).Padding(0, 10).Label(o.label)
					pill.item(b, o.value == val)
				}
			})
			pill.end(c, row)
			if next, ok := sSegmented(c, p, "mc-test", val, opts); ok {
				val = next
			}
		})
	}
	tt := ui.NewTester(view, 560, 100)
	tt.Frame()
	if !pill.painted {
		t.Fatal("pill did not paint on frame 1")
	}
	startX := pill.lastRel.X
	// Switch straight away without any extra idle frame in between.
	val = "c"
	tt.Frame()
	tt.Advance(48 * time.Millisecond)
	tt.Frame()
	midX := pill.lastRel.X
	for range 60 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	endX := pill.lastRel.X
	if !(startX < midX && midX < endX) {
		t.Fatalf("expected pill to glide smoothly from first click: start=%.2f mid=%.2f end=%.2f", startX, midX, endX)
	}
	if tt.FramePending() {
		t.Fatal("segmented pill still requests frames after settling")
	}
}

func TestMcIconSwapIdleOnMountAndSettles(t *testing.T) {
	p := theme.Light()
	copied := false
	view := func(c *ui.Context) {
		ic := luCopy
		if copied {
			ic = luCheck
		}
		ui.Row(c).Padding(16).Children(func() {
			mcIconSwap(c, "swap", ic, 14, p.Foreground, 0, 0, 0)
		})
	}
	tt := ui.NewTester(view, 120, 80)
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("mcIconSwap scheduled a frame on initial mount")
	}
	copied = true
	tt.Frame()
	if !tt.FramePending() {
		t.Fatal("mcIconSwap did not animate when SVG changed")
	}
	for range 45 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if tt.FramePending() {
		t.Fatal("mcIconSwap still requests frames after settling")
	}
}

func TestMcCheckboxSwitchAndSourcesSettle(t *testing.T) {
	theme.RegisterFonts()
	a := New()
	defer a.Close()
	p := theme.Light()
	checked, on := false, false
	results := []srcResult{
		{Title: "Kyoto Guide", URL: "https://example.com/kyoto"},
		{Title: "Foliage Forecast", URL: "https://example.org/leaves"},
	}
	view := func(c *ui.Context) {
		ui.Column(c).Padding(16).Gap(8).Children(func() {
			if sCheckbox(c.Key("cb"), p, "Enable polish", checked, false) {
				checked = !checked
			}
			if sSwitch(c.Key("sw"), p, "Smooth switch", on) {
				on = !on
			}
			a.srcSourcesList(c, p, "t-mc", results, 0)
		})
	}
	tt := ui.NewTester(view, 420, 260)
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("controls scheduled frames at rest on mount")
	}
	checked, on = true, true
	a.srcS().sources["t-mc"].open = true
	tt.Frame()
	if !tt.FramePending() {
		t.Fatal("controls did not animate after toggling")
	}
	for range 60 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("Kyoto Guide") {
		t.Fatal("expected expanded source row to be visible")
	}
	if tt.FramePending() {
		t.Fatal("controls still request frames after settling")
	}
}

func TestMcProgressRingAnimatesAndSettles(t *testing.T) {
	p := theme.Light()
	done, total := 2, 5
	view := func(c *ui.Context) {
		ui.Row(c).Padding(12).Children(func() {
			mcProgressRing(c, "ring", 16, done, total, p.Foreground.Alpha(0.14), p.Foreground, msgGreen(p))
		})
	}
	tt := ui.NewTester(view, 80, 60)
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("mcProgressRing scheduled a frame on initial mount")
	}
	done = 5
	tt.Frame()
	if !tt.FramePending() {
		t.Fatal("mcProgressRing did not animate when progress advanced")
	}
	for range 60 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if tt.FramePending() {
		t.Fatal("mcProgressRing still requests frames after settling")
	}
}
