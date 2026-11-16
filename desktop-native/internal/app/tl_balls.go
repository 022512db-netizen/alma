package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The macOS main window's traffic lights, as origin's WindowControls.tsx
// draws them in overlay mode: the balls are the window's own (w-3, 9.75
// at the 13px rem, mr-2 apart, in Layout.tsx's `fixed top-1 left-2 h-12
// px-3` strip), and AppKit's buttons sit on them nearly transparent
// (mygo SetTrafficLightFrames), keeping the clicks, the zoom button's
// tiling menu and the accessibility.
const (
	tlBall = 9.75                 // w-3
	tlGap  = 6.5                  // mr-2
	tlLeft = 6.5 + 9.75           // left-2 + px-3
	tlTop  = 3.25 + (39-tlBall)/2 // top-1, centred in h-12
	tlW    = 3*tlBall + 2*tlGap   // the strip
)

var (
	tlMinus     = lucide(`<path d="M5 12h14"/>`)
	tlMaximize2 = lucide(`<path d="M15 3h6v6"/><path d="m21 3-7 7"/><path d="m3 21 7-7"/><path d="M9 21H3v-6"/>`)

	// bg-{red,yellow,green}-500 / -600 hover, text-*-900 glyphs; gray-400
	// and text-gray-700 while the window is in the background.
	tlBase  = [3]ui.Color{ui.Hex("#fb2c36"), ui.Hex("#f0b100"), ui.Hex("#00c950")}
	tlHover = [3]ui.Color{ui.Hex("#e7000b"), ui.Hex("#d08700"), ui.Hex("#00a63e")}
	tlGlyph = [3]ui.Color{ui.Hex("#82181a"), ui.Hex("#733e0a"), ui.Hex("#0d542b")}
	tlDim   = ui.Hex("#99a1af")
	tlDimFg = ui.Hex("#364153")
)

// tlPlaced is the window whose buttons were moved onto the balls, and
// tlPlacedZoom the ui zoom they were placed at: the balls are laid out in
// zoomed points (ui.fontSize over 13px, times the View menu's zoom), the
// buttons' frames are window points, so a zoom change moves them again.
var (
	tlPlaced     *mygo.Window
	tlPlacedZoom float32
)

// tlFrames are the buttons' frames over the balls at zoom z, in window
// points from the content's top-left.
func tlFrames(z float32) []mygo.TrafficLightFrame {
	s := float64(z)
	if s <= 0 {
		s = 1
	}
	fr := make([]mygo.TrafficLightFrame, 3)
	for i := range fr {
		fr[i] = mygo.TrafficLightFrame{
			X:      (tlLeft + float64(i)*(tlBall+tlGap)) * s,
			Y:      tlTop * s,
			Width:  tlBall * s,
			Height: tlBall * s,
		}
	}
	return fr
}

// tlBalls draws the balls and moves the native buttons onto them, again
// whenever the window or the zoom changes.
func (a *App) tlBalls(c *ui.Context, p *theme.Palette) {
	if a.win == nil || a.win.IsFullScreen() {
		return // AppKit hides its own in full screen
	}
	if z := c.Zoom(); tlPlaced != a.win || tlPlacedZoom != z {
		tlPlaced, tlPlacedZoom = a.win, z
		a.win.SetTrafficLightFrames(tlFrames(z))
	}
	focused := c.WindowFocused()
	strip := ui.Row(c.Key("tlBalls")).Absolute().Left(tlLeft).Top(tlTop).Size(tlW, tlBall).Gap(tlGap)
	a.cgRevealFade(c, strip, cgRevButtons) // cg_reveal.go
	hover := strip.Hovered()
	strip.Children(func() {
		for i, icon := range [3]*ui.SVG{luX, tlMinus, tlMaximize2} {
			bg, fg := tlDim, tlDimFg
			if focused {
				bg, fg = tlBase[i], tlGlyph[i]
				if hover {
					bg = tlHover[i]
				}
			}
			ball := ui.Box(c).Size(tlBall, tlBall).Radius(tlBall / 2).Background(bg).Justify(ui.Center).AlignItems(ui.Center)
			if hover {
				sz := float32(8)
				if i == 2 {
					sz = 6
				}
				ball.Children(func() {
					ui.Icon(c, icon).Size(sz, sz).TextColor(fg)
				})
			}
		}
	})
}
