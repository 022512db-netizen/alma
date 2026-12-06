package app

// w3: the Settings window as a property sheet under the retro themes
// (SettingsWindow.tsx's win98 branch, .win98-tab-strip): the floating
// section list gives way to a wrapping strip of tabs under the title
// band, led by a small search field.

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// w3TabSkin is a retro tab's look, rest and active.
type w3TabSkin struct {
	stops, activeStops []ui.GradientStop
	active             ui.Color // a solid active ground, when activeStops is nil
	border, activeEdge ui.Color
	accent, accentIn   ui.Color // the hot top edge and the line under it
	fg                 ui.Color
	boldActive         bool
}

var w3TabSkins = map[string]*w3TabSkin{
	"winxp": {
		stops:  w3Stops("#ffffff", 0.0, "#fafaf9", 0.26, "#f0f0ea", 0.95, "#ecebe5", 1.0),
		active: ui.Hex("#fcfcfe"), border: ui.Hex("#91a7b4"), activeEdge: ui.Hex("#919b9c"),
		accent: ui.Hex("#e68b2c"), accentIn: ui.Hex("#ffc73c"), fg: ui.Hex("#1a1815"),
	},
	"longhorn": {
		stops:  w3Stops("#f4fcfc", 0.20, "#d7e4fb", 0.35),
		active: colorWhite, border: ui.Hex("#9aa5c0"), activeEdge: ui.Hex("#9aa5c0"),
		accent: ui.Hex("#4f88d6"), accentIn: ui.Hex("#a9c6ef"), fg: ui.Hex("#3a3f4a"), boldActive: true,
	},
	"longhorn-dark": {
		stops:  w3Stops("#2e2e36", 0.20, "#232329", 0.35),
		active: ui.Hex("#1a1a1f"), border: ui.Hex("#45454f"), activeEdge: ui.Hex("#45454f"),
		accent: ui.Hex("#8578c7"), accentIn: ui.Hex("#4a4160"), fg: ui.Hex("#e4e4ea"), boldActive: true,
	},
}

// w3SettingsStrip is the band's room (the hidden header's place) and the
// tab strip: the search, then every matching section as a tab, wrapping.
func (a *App) w3SettingsStrip(c *ui.Context, p *theme.Palette) {
	if !w3On() {
		return
	}
	s := &a.sw
	t := w3Cur.t
	band := float32(25)
	if w3Cur.name == "winxp" { // z6: XP's title bar is 29 tall (28 elsewhere), so its strip starts at 26
		band = 26
	}
	ui.Box(c.Key("w3-bandroom")).Height(band).Shrink(0).DragWindow()
	// z6: the strip is also a [role=tablist], so win98.css gives it margin-bottom -2px.
	// z6: every tab row in the refs (all four themes) ends flush at the window edge.
	ui.Row(c.Key("w3-strip")).Shrink(0).Wrap().Padding(6, 0, 0, 3).Margin(0, 0, -2, 0).Background(t.surface).Children(func() {
		in := ui.TextInputBase(c, &s.search).PlainSelection().Placeholder(i18n.T("settings.searchSettings", "Search")).
			PlaceholderColor(p.MutedForeground).TextColor(p.Foreground).FontSize(12).LineHeight(1.4).
			Size(150, 22).Margin(0, 6, 2, 0).Padding(2, 6).Shrink(0).Background(t.highlight).BorderWidth(0)
		w3Field(in)
		for _, tab := range settingsTabs {
			if a.swTabShown(tab.id) && settingsMatch(tab, s.search) {
				a.w3SettingsTab(c, tab)
			}
		}
	})
}

// w3SettingsTab is one .win98-tab: raised on three sides, the active one
// taller, bold, and pulled up and left over its neighbours' edges.
func (a *App) w3SettingsTab(c *ui.Context, tab settingsTab) {
	s := &a.sw
	t := w3Cur.t
	sk := w3TabSkins[w3Cur.name]
	if w3Cur.tab != nil {
		sk = w3Cur.tab // tc_style.go: in a worn chrome's colours
	}
	name := tab.name()
	active := s.tab == tab.id
	b := ui.ButtonBase(c.Key("w3-tab-"+tab.id)).Grow(1).Height(24.8).Padding(4, 10).Justify(ui.Center).AlignItems(ui.Center).Label(name)
	hov, down := b.Hovered(), b.Pressed()
	fg, weight := t.frame, 400
	if active {
		b.Height(26.8).Margin(-2, 0, 0, -3).Padding(4, 10, 6, 10)
	}
	// z6: flex-grow:1 from the content width (CSS basis auto), not from 0
	bw := 400
	if active && (sk == nil || sk.boldActive) {
		bw = 700
	}
	if w, _ := c.MeasureText(0, ui.Span{Text: name, Font: gwmTahoma, Size: 12, Weight: bw}); w > 0 {
		if sk != nil {
			w += 2 // the 1px side borders
		}
		b.Basis(w + 20)
	}
	if sk != nil { // z6: winxp/longhorn tabs add a 1px top border (25.8, active 27.8)
		b.Height(25.8)
		if active {
			b.Height(27.8)
		}
	}
	if sk == nil { // win98: --w98-border-tab
		b.Background(t.surface).InsetShadow(-1, 0, 0, 0, t.frame).InsetShadow(1, 1, 0, 0, t.face).
			InsetShadow(-2, 0, 0, 0, t.shadow).InsetShadow(2, 2, 0, 0, t.highlight)
		if active {
			weight = 700
		}
	} else {
		fg = sk.fg
		edge := sk.border
		switch {
		case active:
			edge = sk.activeEdge
			b.Background(sk.active)
			if sk.boldActive {
				weight = 700
			}
		case down && w3Cur.name == "winxp":
			b.LinearGradient(ui.LinearGradient{Angle: 180, Stops: w3XPPressed})
		default:
			b.LinearGradient(ui.LinearGradient{Angle: 180, Stops: sk.stops})
		}
		b.BorderWidth(1, 1, 0, 1).BorderColor(edge).ForceRadius(3, 3, 0, 0) // z6: .win98-tab 3 3 0 0
		if active || (hov && w3Cur.name == "winxp") {
			b.BorderWidth(1, 1, 0, 1).BorderColor(edge).InsetShadow(0, 2, 0, 0, sk.accentIn)
			b.Children(func() {
				ui.Box(c.Key("w3-hot")).Absolute().Left(-1).Right(-1).Top(-1).Height(3).ForceRadius(3, 3, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(sk.accent).PassThrough() // z6: follows the round
			})
		}
	}
	b.Children(func() {
		ui.Text(c, name).FontSize(12).LineHeight(1.4).FontWeight(weight).TextColor(fg).NoWrap()
	})
	if b.Clicked() {
		s.tab = tab.id
		a.settingsTab = tab.id
	}
}

// w3XPPressed is XP.css's pressed button ground.
var w3XPPressed = w3Stops("#cdcac3", 0.0, "#e3e3db", 0.08, "#e5e5de", 0.94, "#f2f2f1", 1.0)

// w3SettingsChrome is the Settings window's band, titled "Settings", with
// the retro window controls, and the frame over it all.
func (a *App) w3SettingsChrome(c *ui.Context) {
	gwmSyncTrafficLights(a.sw.win, w3On(), gwmGOOS == "darwin") // the traffic lights; elsewhere its own, below
	a.n1SyncCorners()                                           // n1_wincorners.go: a change shows at once
	if !w3On() {
		if a.swControlsRoom() > 0 {
			p := a.palette(c)
			ui.Row(c.Key("sw-ctl")).Absolute().Top(4.875).Right(6.5).AlignItems(ui.Center).Children(func() {
				gwmWindowControls(c, p, a.sw.win) // the main window's, in the theme's colors (Discord: Xylo)
			})
		}
		return
	}
	w3Band(c, i18n.T("settings.title", "Settings"))
	ui.Row(c.Key("w3-ctl")).Absolute().Top(2).Right(5).Height(26).AlignItems(ui.Center).Children(func() {
		gwmWin98Controls(c, w3Cur.name, a.sw.win)
	})
	w3Frame(c)
}

// swControlsRoom is the room the Settings window's own controls take at its
// top right: those of the main window, off macOS and the browser.
func (a *App) swControlsRoom() float32 {
	if gwmGOOS == "darwin" || webBuild || gwmHideWindowControls() {
		return 0
	}
	return 84.5
}
