// Package theme carries Alma's design tokens (src/index.css :root and
// .dark) into MyGo themes, so the native app looks like the Electron one.
package theme

import "github.com/egoist/mygo/ui"

// Palette is the set of Alma tokens the views use beyond ui.Theme's.
type Palette struct {
	Dark bool

	tip *ui.TooltipLook

	Background, Foreground      ui.Color
	Card, CardForeground        ui.Color
	Popover, PopoverForeground  ui.Color
	Primary, PrimaryForeground  ui.Color
	Secondary, SecondaryFg      ui.Color
	Muted, MutedForeground      ui.Color
	Accent, AccentForeground    ui.Color
	Destructive                 ui.Color
	Border, Input, Ring         ui.Color
	Sidebar, SidebarForeground  ui.Color
	SidebarAccent, SidebarAccFg ui.Color
	SidebarBorder               ui.Color
	ChatUserBg, ChatUserFg      ui.Color
	Scrollbar                   ui.Color

	// Measured from the Electron renderer (scripts/reference.mjs).
	CardEdge      ui.Color // the floating sidebar's and rail's 1px edge
	CardShadow    ui.Color // a floating pill's shadow (the sidebar card: sbCardShadow)
	RowFg         ui.Color // an unselected sidebar row's title
	CodeBlockBg   ui.Color
	CodeBlockEdge ui.Color
	ComposerBg    ui.Color // the home composer's muted wash

	Radius   float32
	FontSize float32
}

// Light is Alma's :root palette.
func Light() *Palette {
	return &Palette{
		Background: ui.Hex("#ffffff"), Foreground: ui.Hex("#1a1a1a"),
		Card: ui.Hex("#ffffff"), CardForeground: ui.Hex("#1a1a1a"),
		Popover: ui.Hex("#eef2f6"), PopoverForeground: ui.Hex("#1a1a1a"),
		Primary: ui.Hex("#7299a0"), PrimaryForeground: ui.Hex("#f8fafc"),
		Secondary: ui.Hex("#e8ecf1"), SecondaryFg: ui.Hex("#1e293b"),
		Muted: ui.Hex("#f1f5f9"), MutedForeground: ui.Hex("#64748b"),
		Accent: ui.Hex("#f1f5f9"), AccentForeground: ui.Hex("#1e293b"),
		Destructive: ui.Hex("#c45c5c"),
		Border:      ui.Hex("#e2e8f0"), Input: ui.Hex("#e2e8f0"), Ring: ui.Hex("#cbd5e1"),
		Sidebar: ui.Hex("#f8fafc"), SidebarForeground: ui.Hex("#1e293b"),
		SidebarAccent: ui.Hex("#f1f5f9"), SidebarAccFg: ui.Hex("#1e293b"),
		SidebarBorder: ui.Hex("#e2e8f0"),
		ChatUserBg:    ui.Hex("#7299a0"), ChatUserFg: ui.Hex("#f8fafc"),
		Scrollbar: ui.Hex("#1a1a1a").Alpha(0.18),
		CardEdge:  ui.Hex("#e2e8f0").Alpha(0.4), CardShadow: ui.RGBA(15, 23, 42, 0.35),
		RowFg:       ui.Hex("#1e293b"),
		CodeBlockBg: ui.Hex("#fafafa"), CodeBlockEdge: ui.Hex("#e2e8f0").Alpha(0.6),
		ComposerBg: ui.Hex("#f1f5f9").Alpha(0.4),
		Radius:     10, FontSize: 13,
	}
}

// Dark is Alma's .dark palette.
func Dark() *Palette {
	return &Palette{
		Dark:       true,
		Background: ui.Hex("#282c34"), Foreground: ui.Hex("#dcdfe4"),
		Card: ui.Hex("#21252b"), CardForeground: ui.Hex("#dcdfe4"),
		Popover: ui.Hex("#21252b"), PopoverForeground: ui.Hex("#dcdfe4"),
		Primary: ui.Hex("#61afef"), PrimaryForeground: ui.Hex("#0c111a"),
		Secondary: ui.Hex("#3e4451"), SecondaryFg: ui.Hex("#f2f4f8"),
		Muted: ui.Hex("#3b404c"), MutedForeground: ui.Hex("#8b92a4"),
		Accent: ui.Hex("#98c379"), AccentForeground: ui.Hex("#0f141b"),
		Destructive: ui.Hex("#b56b6f"),
		Border:      ui.Hex("#3e4451"), Input: ui.Hex("#4b5263"), Ring: ui.Hex("#61afef").Alpha(0.25),
		Sidebar: ui.Hex("#21252b"), SidebarForeground: ui.Hex("#e6ebf4"),
		SidebarAccent: ui.Hex("#2c313c"), SidebarAccFg: ui.Hex("#f8f9fc"),
		SidebarBorder: ui.Hex("#3e4451"),
		ChatUserBg:    ui.Hex("#2f3643"), ChatUserFg: ui.Hex("#f6f8fb"),
		Scrollbar: ui.Hex("#f5f7fb").Alpha(0.35),
		CardEdge:  ui.RGBA(255, 255, 255, 0.08), CardShadow: ui.RGBA(0, 0, 0, 0.6),
		RowFg:       ui.Hex("#dcdfe4").Alpha(0.8),
		CodeBlockBg: ui.Hex("#282c34"), CodeBlockEdge: ui.Hex("#3e4451").Alpha(0.6), // m2: async-code-block plainTextStyle (was --card)
		ComposerBg: ui.Hex("#3b404c").Alpha(0.4),
		Radius:     10, FontSize: 13,
	}
}

// For returns the palette for an appearance.
func For(dark bool) *Palette {
	if dark {
		return Dark()
	}
	return Light()
}

// UI builds the MyGo theme from a palette. Menu/dropdown hovers use Muted,
// never Accent (CLAUDE.md: the dark accent is a bright green).
func (p *Palette) UI() *ui.Theme {
	var t *ui.Theme
	if p.Dark {
		t = ui.DarkTheme()
	} else {
		t = ui.LightTheme()
	}
	t.Background = p.Background
	t.Surface = p.Card
	t.SurfaceHover = p.Muted
	t.SurfacePressed = p.Secondary
	t.Border = p.Border
	t.Text = p.Foreground
	t.TextMuted = p.MutedForeground
	t.Accent = p.Primary
	t.AccentHover = p.Primary.Mix(p.Foreground, 0.08)
	t.AccentPressed = p.Primary.Mix(p.Foreground, 0.16)
	t.AccentText = p.PrimaryForeground
	t.Danger = p.Destructive
	t.Selection = r3Selection(p)
	t.SelectionText = s1SelectionText(p)
	t.Focus = p.Ring
	t.Scrollbar = p.Scrollbar
	t.ScrollbarWidth = 8
	t.Radius = 6
	t.Spacing = 4
	t.FontSize = p.FontSize
	t.Tooltip = p.tipLook()
	return t
}

// Tooltip draws Element.Tooltip's tip in the app's look, set by package
// app; until then the same box without its motion. mygo's own is the
// inverse box, light in a dark theme, unlike every TooltipContent origin
// draws.
var Tooltip func(c *ui.Context, p *Palette, anchor ui.Element, text string)

// tipLook is the palette's Element.Tooltip look, made once so the themes
// UI builds from one palette stay equal.
func (p *Palette) tipLook() *ui.TooltipLook {
	if p.tip == nil {
		p.tip = &ui.TooltipLook{Show: func(c *ui.Context, anchor ui.Element, text string) {
			if Tooltip != nil { // read late: package vars build themes before init runs
				Tooltip(c, p, anchor, text)
				return
			}
			ui.TooltipBase(c, anchor, func(tip ui.Element) {
				tip.Margin(0, 0, 6, 0).MaxWidth(320).Padding(4.875, 9.75).Radius(6.5).
					Background(p.Popover).Border(1, p.Border).Shadow(0, 4, 6, -1, ui.RGBA(0, 0, 0, 0.1))
				tip.Children(func() { ui.Text(c, text).FontSize(p.FontSize * 0.75).TextColor(p.PopoverForeground) })
			})
		}}
	}
	return p.tip
}
