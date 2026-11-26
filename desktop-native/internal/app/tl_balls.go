package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The macOS main window's traffic lights, as origin's WindowControls.tsx
// draws them in overlay mode: the balls are the window's own, and AppKit's
// buttons sit on them nearly transparent (mygo SetTrafficLightFrames),
// keeping the clicks, the zoom button's tiling menu and the accessibility.
//
// Before macOS 26 they are WindowControls.tsx's: w-3 (9.75 at the 13px
// rem), mr-2 apart, in Layout.tsx's `fixed top-1 left-2 h-12 px-3` strip.
// From macOS 26 they are the system's size: AppKit's buttons are 14
// across, 23 apart (Discord: suspen), here centred in the same strip and
// as far from the left as from the top, as AppKit sets them in a corner.
type tlGeom struct {
	ball, gap, left, top float64
	icon                 [3]float32 // the hover glyphs: x, minus, maximize
}

// tlStripTop and tlStripH are the strip: top-1, h-12.
const (
	tlStripTop = 3.25
	tlStripH   = 39.0
)

var (
	tlClassic = tlGeom{ball: 9.75, gap: 6.5, left: 6.5 + 9.75, top: tlStripTop + (tlStripH-9.75)/2, icon: [3]float32{8, 8, 6}}
	tlTahoe   = tlGeom{ball: 14, gap: 9, left: tlStripTop + (tlStripH-14)/2, top: tlStripTop + (tlStripH-14)/2, icon: [3]float32{11.5, 11.5, 8.5}}
)

// tlGeometry is the balls' geometry on this macOS.
func tlGeometry() tlGeom {
	if m := n1MacMajor(); m == 0 || m >= 26 {
		return tlTahoe
	}
	return tlClassic
}

// w is the strip's width; end where it ends.
func (g tlGeom) w() float64   { return 3*g.ball + 2*g.gap }
func (g tlGeom) end() float64 { return g.left + g.w() }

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
func tlFrames(g tlGeom, z float32) []mygo.TrafficLightFrame {
	s := float64(z)
	if s <= 0 {
		s = 1
	}
	fr := make([]mygo.TrafficLightFrame, 3)
	for i := range fr {
		fr[i] = mygo.TrafficLightFrame{
			X:      (g.left + float64(i)*(g.ball+g.gap)) * s,
			Y:      g.top * s,
			Width:  g.ball * s,
			Height: g.ball * s,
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
	g := tlGeometry()
	if z := c.Zoom(); tlPlaced != a.win || tlPlacedZoom != z {
		tlPlaced, tlPlacedZoom = a.win, z
		a.win.SetTrafficLightFrames(tlFrames(g, z))
	}
	focused := c.WindowFocused()
	ball := float32(g.ball)
	strip := ui.Row(c.Key("tlBalls")).Absolute().Left(float32(g.left)).Top(float32(g.top)).Size(float32(g.w()), ball).Gap(float32(g.gap))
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
			b := ui.Box(c).Size(ball, ball).Radius(ball / 2).Background(bg).Justify(ui.Center).AlignItems(ui.Center)
			if hover {
				sz := g.icon[i]
				b.Children(func() {
					ui.Icon(c, icon).Size(sz, sz).TextColor(fg)
				})
			}
		}
	})
}
