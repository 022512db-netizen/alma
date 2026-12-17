package app

// A custom menu drawn by the app, in place of the OS's: the browser page's
// guest menu (PreviewContainer's role="menu" over the <webview>) and the
// Prompt Apps result image menu (PromptAppRunnerContent's imageMenuPortal,
// the blurred one). Neither animates in Electron: both mount as they are.

import (
	"math"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

type bzMenuItem struct {
	icon  *ui.SVG
	label string
	run   func()
}

type bzMenuStyle int

const (
	// bzMenuGuest is the guest menu: min-w-44 rounded-md border
	// bg-popover p-1 text-xs shadow-md, rows px-2 py-1.5 gap-2.
	bzMenuGuest bzMenuStyle = iota
	// bzMenuBlur is the image menu: min-w-[200px] rounded-xl border
	// bg-popover/95 p-1 backdrop-blur-xl shadow-md text-ui-sm, rows h-9 px-3.
	bzMenuBlur
)

const (
	bzUiSm      = 13 * 0.8666666667 // text-ui-sm
	bzBlurSigma = 24                // backdrop-blur-xl
)

// bzMenu is one open-or-closed custom menu.
type bzMenu struct {
	open  bool
	x, y  float32
	area  ui.Rect // what the backdrop covers and the menu stays in; zero: the window
	items []bzMenuItem
	style bzMenuStyle
}

// show opens the menu at x, y (window coordinates) over area.
func (m *bzMenu) show(style bzMenuStyle, x, y float32, area ui.Rect, items []bzMenuItem) {
	*m = bzMenu{open: true, x: x, y: y, area: area, items: items, style: style}
}

func (m *bzMenu) close() { m.open = false }

// draw builds the open menu in an overlay: a backdrop over its area that
// closes it on a press (it also keeps the press from a web view under it),
// and the panel.
func (m *bzMenu) draw(c *ui.Context, p *theme.Palette, key string) {
	if !m.open || len(m.items) == 0 {
		return
	}
	ww, wh := c.Size()
	area := m.area
	if area.W <= 0 || area.H <= 0 {
		area = ui.Rect{W: ww, H: wh}
	}
	ui.Overlay(c, func() {
		bd := ui.Box(c.Key(key+"-bd")).Absolute().Left(area.X).Top(area.Y).Size(area.W, area.H)
		var panel ui.Element
		switch m.style {
		case bzMenuBlur:
			panel = ui.Scroll(c.Key(key)).MinWidth(200).Padding(3.25).Radius(radiusXl).Clip().
				Background(p.Popover.Alpha(0.95)).BackdropBlur(bzBlurSigma).Border(1, p.Border)
		default:
			panel = ui.Scroll(c.Key(key)).MinWidth(143).Padding(3.25).Radius(radiusMd).Clip().
				Background(p.Popover).Border(1, p.Border)
		}
		if maxH := mrCtxMaxH(c); maxH > 0 {
			panel.MaxHeight(maxH).ScrollbarInsets(4, 1, 4, 0)
		}
		popShadow(panel, p).Role(ui.RoleMenu)
		x, y := m.place(panel.LayoutBounds(), area, ww, wh)
		panel.Absolute().Left(x).Top(y)
		if pb := panel.LayoutBounds(); pb.W <= 0 {
			panel.Opacity(0) // measured first
			c.Invalidate()
		}
		panel.Children(func() {
			for i, it := range m.items {
				var b ui.Element
				if m.style == bzMenuBlur {
					b = bzBlurItem(c, p, i, it, i == len(m.items)-1)
				} else {
					b = bzGuestItem(c, p, i, it)
				}
				if b.Clicked() && m.open {
					m.open = false
					if it.run != nil {
						it.run()
					}
				}
			}
		})
		if bd.Pressed() || bd.RightClicked() {
			m.open = false
		}
		if panel.OverlayShortcut(0, ui.KeyEscape) || panel.PressedOutside() {
			m.open = false
		}
	})
}

// place is where the panel goes. The guest menu keeps Electron's
// clamp, left min(x, W-200) and top min(y, H-140) inside the pane; the
// image menu sits at the pointer, 8 below it, kept inside the window.
func (m *bzMenu) place(pb, area ui.Rect, ww, wh float32) (float32, float32) {
	x, y := float32(math.Floor(float64(m.x))), float32(math.Floor(float64(m.y)))
	if m.style == bzMenuGuest {
		x = area.X + min(x-area.X, max(0, area.W-200))
		y = area.Y + min(y-area.Y, max(0, area.H-140))
		if pb.H > 0 && y+pb.H > wh {
			y = max(0, wh-pb.H)
		}
		return x, y
	}
	y += 8
	if pb.W > 0 {
		x = min(x, max(4, ww-pb.W-4))
		y = min(y, max(4, wh-pb.H-4))
	}
	return x, y
}

// bzGuestItem is GUEST_MENU_ITEM: flex w-full items-center gap-2
// rounded-sm px-2 py-1.5 text-left transition-colors hover:bg-muted, the
// icon size-3.5.
func bzGuestItem(c *ui.Context, p *theme.Palette, i int, it bzMenuItem) ui.Element {
	b := ui.ButtonBase(c.Key(i)).FillWidth().Radius(radiusSm).Padding(4.875, 6.5).Gap(6.5).AlignItems(ui.Center).
		Label(it.label).Role(ui.RoleMenuItem).Transition(colorFade(hoverDuration))
	if b.Hovered() {
		b.Background(p.Muted)
	}
	return b.Children(func() {
		if it.icon != nil {
			ui.Icon(c, it.icon).Size(11.375, 11.375).Shrink(0).TextColor(p.PopoverForeground)
		}
		ui.Text(c, it.label).Grow(1).TextAlign(ui.Start).FontSize(textXs).LineHeight(lhXs).TextColor(p.PopoverForeground).NoWrap()
	})
}

// bzBlurItem is the image menu's row: w-full text-left px-3 h-9 leading-9
// hover:bg-muted/50 transition-all duration-200 flex items-center gap-2,
// rounded-md and mb-0.5 but the last; the icon w-3.5 h-3.5.
func bzBlurItem(c *ui.Context, p *theme.Palette, i int, it bzMenuItem, last bool) ui.Element {
	b := ui.ButtonBase(c.Key(i)).FillWidth().Height(29.25).Radius(radiusMd).Padding(0, 9.75).Gap(6.5).AlignItems(ui.Center).
		Label(it.label).Role(ui.RoleMenuItem).Transition(colorFade(rowDuration))
	if !last {
		b.Margin(0, 0, 1.625, 0)
	}
	if b.Hovered() {
		b.Background(rowHover(p))
	}
	return b.Children(func() {
		if it.icon != nil {
			ui.Icon(c, it.icon).Size(11.375, 11.375).Shrink(0).TextColor(p.PopoverForeground)
		}
		ui.Text(c, it.label).Grow(1).TextAlign(ui.Start).FontSize(bzUiSm).LineHeight(29.25 / bzUiSm).TextColor(p.PopoverForeground).NoWrap()
	})
}
