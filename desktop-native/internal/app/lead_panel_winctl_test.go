package app

import (
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// WuSix (Windows 11): the Lead panel open at the window's right edge put
// its X under the window's own close, so a click on it closed Alma and
// the panel stayed. Its X ends before the window's Minimize.
func TestLeadPanelCloseClearsWindowControls(t *testing.T) {
	gwmGOOS = "windows"
	defer func() { gwmGOOS = "darwin" }()
	if gwmHideWindowControls() {
		t.Skip("window controls hidden here (ALMA_WINDOW_CONTROLS)")
	}
	a, _ := liveApp()
	r := &leadRef{ref: "t:lead", links: &api.LeadLinks{Lead: &api.LeadInfo{Goal: "Ship it"}}}
	p := canvasPalette(theme.Dark())
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(p.Background).Children(func() {
			ui.Row(c).Fill().Children(func() {
				ui.Box(c).Grow(1)
				ui.Column(c).Width(leadPanelW).FillHeight().Shrink(0).Children(func() {
					a.leadPanelBody(c, p, r)
				})
			})
			a.gwmChrome(c, p)
		})
	}, 900, 400)
	tt.SetScale(2)
	for i := 0; i < 4; i++ {
		tt.Advance(500e6)
		tt.Frame()
	}
	mins := tt.FindAll(i18n.T("windowControls.minimize", "Minimize"))
	if len(mins) == 0 {
		t.Fatal("no window controls")
	}
	var panelX *ui.Rect
	for _, b := range tt.FindAll(i18n.T("common.close", "Close")) {
		if b.Y < 50 && b.X < mins[0].X && (panelX == nil || b.X < panelX.X) {
			b := b
			panelX = &b
		}
	}
	if panelX == nil {
		t.Fatalf("the panel's X is not left of Minimize (%+v): %v", mins[0], tt.FindAll("Close"))
	}
	if panelX.X+panelX.W > mins[0].X-6 {
		t.Fatalf("the panel's X %+v runs into Minimize %+v", *panelX, mins[0])
	}
	// On one line with the window's controls (Discord: WuSix, 12-10).
	if d := (panelX.Y + panelX.H/2) - (mins[0].Y + mins[0].H/2); d > 1 || d < -1 {
		t.Fatalf("the panel's X %+v is %.2f off Minimize's line %+v", *panelX, d, mins[0])
	}
	if ts := tt.FindAll(i18n.T("lead.title", "Lead")); len(ts) > 0 {
		if d := (ts[0].Y + ts[0].H/2) - (mins[0].Y + mins[0].H/2); d > 1.5 || d < -1.5 {
			t.Fatalf("the panel's title %+v is %.2f off Minimize's line %+v", ts[0], d, mins[0])
		}
	}
	if os.Getenv("LEAD_SHOT") != "" {
		f, _ := os.Create(os.Getenv("LEAD_SHOT"))
		png.Encode(f, tt.Image())
		f.Close()
	}
}
