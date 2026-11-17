package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The shadcn/ui pieces the settings sections are built from, at the
// Settings window's geometry: the compact density (root font 13px) and
// .settings-shell's 12px corners.

// sCard is Card className="p-6": bg-card, 1px border, 12px corners,
// shadow-sm, the density's 1.25rem padding and gap-6 between children.
func sCard(c *ui.Context, p *theme.Palette, fn func()) ui.Element {
	bg := p.Card
	if !p.Dark {
		bg = ui.Hex("#f8fafc") // :root:not(.dark) .settings-shell { --card }
	}
	return w3Etched(ui.Column(c).Padding(sxCardPad()).Gap(swCardGap).Radius(swCardRadius).Border(1, p.Border).Background(bg).
		Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 1, 2, -1, ui.RGBA(0, 0, 0, 0.1))).Children(fn) // w3_retro.go
}

// sStack is space-y-N: a column whose children are gap apart.
func sStack(c *ui.Context, gap float32, fn func()) ui.Element {
	return ui.Column(c).Gap(gap).Children(fn)
}

// sH3 is h3 text-lg font-medium mb-N.
func sH3(c *ui.Context, p *theme.Palette, s string, mb float32) ui.Element {
	return ui.Text(c, s).FontSize(swTitleSize).FontWeight(500).LineHeight(swTitleLH/swTitleSize).TextColor(p.Foreground).Margin(0, 0, mb, 0)
}

// sDesc is p text-xs text-muted-foreground mb-N.
func sDesc(c *ui.Context, p *theme.Palette, s string, mb float32) ui.Element {
	return ui.Text(c, s).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Margin(0, 0, mb, 0)
}

// sLabel is label text-sm font-medium. Stacked over a field it gets
// index.css's 0.75rem caption margin (fieldLabel).
func sLabel(c *ui.Context, p *theme.Palette, s string) ui.Element {
	return ui.Text(c, s).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
}

// sFieldLabel is a label stacked over its control.
func sFieldLabel(c *ui.Context, p *theme.Palette, s string) ui.Element {
	return sLabel(c, p, s).Margin(0, 0, 9.75, 0)
}

// sLink is the inline text-primary "Learn more" link with its
// external-link icon (hover:text-primary/80, transition-colors).
func sLink(c *ui.Context, p *theme.Palette, s string) ui.Element {
	b := ui.ButtonBase(c).Gap(3.25).AlignItems(ui.Center).Label(s).AlignSelf(ui.Start)
	fg := p.Primary
	if b.Hovered() {
		fg = p.Primary.Alpha(0.8)
	}
	fg = fadeColor(b, fgKey{}, fg, hoverDuration)
	return b.Children(func() {
		ui.Text(c, s).FontSize(textXs).LineHeight(lhXs).TextColor(fg)
		ui.Icon(c, siExternalLink).Size(9.75, 9.75).TextColor(fg)
	})
}

// ---- Button ----

type btnVariant int

const (
	btnPrimary btnVariant = iota
	btnOutline
	btnOutlineSm
	btnGhost
)

type btnBgKey struct{}

// sButton is Button with text: default h-9 (density 2.25rem, 0.9rem
// sides) or sm (h-8 → 26, px-3), transition-all 150ms, disabled
// opacity-50.
func sButton(c *ui.Context, p *theme.Palette, v btnVariant, label string, disabled bool) ui.Element {
	h, px := float32(swControlH), float32(11.7)
	if v == btnOutlineSm {
		h, px = 26, 9.75
	}
	b := ui.ButtonBase(c).Height(h).Padding(0, px).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).Gap(6.5).
		Label(label).Disabled(disabled)
	polDenBtn(b, h, false) // ui.density (sx)
	hovered := b.Hovered() && !disabled
	fg := p.Foreground
	switch v {
	case btnPrimary:
		bg := p.Primary
		if hovered {
			bg = p.Primary.Alpha(0.9)
		}
		b.Background(bg).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
		fg = p.PrimaryForeground
	case btnOutline, btnOutlineSm:
		if p.Dark {
			bg := p.Input.Alpha(0.3)
			if hovered {
				bg = p.Input.Alpha(0.5)
			}
			b.Background(bg).Border(1, p.Input)
		} else {
			b.Border(1, p.Border)
			if hovered {
				b.Background(p.Accent)
			}
		}
		b.Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
	case btnGhost:
		if hovered {
			b.Background(p.Muted.Alpha(0.5))
		}
	}
	// mygo's Disabled paints the element at half opacity, which is
	// disabled:opacity-50; another Opacity here would dim it to a quarter.
	fg = w3Button(b, v, hovered, b.Pressed() && !disabled, fg) // w3_retro.go
	b.Transition(colorFade(hoverDuration))
	return b.Children(func() {
		ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(fg).MaxLines(1)
	})
}

// sIconButton is Button variant="outline" holding one 13px icon, w×h.
func sIconButton(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, w, h float32) ui.Element {
	b := ui.ButtonBase(c).Size(w, h).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).Label(label).Tooltip(label)
	if p.Dark {
		bg := p.Input.Alpha(0.3)
		if b.Hovered() {
			bg = p.Input.Alpha(0.5)
		}
		b.Background(bg).Border(1, p.Input)
	} else {
		b.Border(1, p.Border)
		if b.Hovered() {
			b.Background(p.Accent)
		}
	}
	b.Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05)).Transition(colorFade(hoverDuration))
	w3Button(b, btnOutline, b.Hovered(), b.Pressed(), p.Foreground) // w3_retro.go
	return b.Children(func() { ui.Icon(c, icon).Size(13, 13).TextColor(p.Foreground) })
}

// ---- Switch ----

type switchThumbKey struct{}

// sSwitch is the Radix Switch: a 35.75×19.5 pill (h-6 w-11 at the
// density, border-2 transparent), bg-primary checked and bg-input not,
// with a 16.25 bg-background shadow-lg thumb that slides 16.25 in 150ms.
// It reports whether it was toggled.
func sSwitch(c *ui.Context, p *theme.Palette, label string, on bool) bool {
	b := ui.ButtonBase(c).Size(35.75, 19.5).Radius(9.75).Padding(1.625).Justify(ui.Start).AlignItems(ui.Center).Label(label).Shrink(0)
	if z6rSwitch(c, b, on) { // z6: the retro switch (z6r_controls.go)
		return b.Clicked()
	}
	bg := p.Input
	if on {
		bg = p.Primary
	}
	b.Background(bg).Transition(colorFade(hoverDuration))
	x := float32(0)
	if on {
		x = 16.25
	}
	x = fadeValue(b, switchThumbKey{}, x, hoverDuration)
	b.Children(func() {
		ui.Box(c).Size(16.25, 16.25).Radius(8.125).Background(p.Background).
			Shadow(0, 10, 15, -3, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 4, 6, -4, ui.RGBA(0, 0, 0, 0.1)).
			Translate(x, 0)
	})
	return b.Clicked()
}

// ---- Checkbox ----

// sCheckbox is a label.flex.items-center.gap-3 around the Radix Checkbox
// (size-4, rounded 4px, border-foreground/50, checked bg-primary) and its
// text-sm font-medium caption. It reports whether it was toggled.
func sCheckbox(c *ui.Context, p *theme.Palette, label string, on, dim bool) bool {
	row := ui.ButtonBase(c).Gap(9.75).AlignItems(ui.Center).Label(label).AlignSelf(ui.Start)
	if dim {
		row.Opacity(0.5)
	}
	row.Children(func() {
		box := ui.Box(c).Size(13, 13).Radius(4).Justify(ui.Center).AlignItems(ui.Center).Shrink(0).
			Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
		if on {
			box.Background(p.Primary).Border(1, p.Primary)
		} else {
			box.Border(1, p.Foreground.Alpha(0.5))
			if p.Dark {
				box.Background(p.Input.Alpha(0.3))
			}
		}
		if !z6rCheckbox(c, box, on) { // z6: the retro checkbox (z6r_controls.go)
			box.Children(func() {
				if on {
					ui.Icon(c, siCheck).Size(11.375, 11.375).TextColor(p.PrimaryForeground)
				}
			})
		}
		ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
	})
	return row.Clicked()
}

// sHint is a checkbox's text-xs muted hint, indented under its caption
// (ml-7) with a top margin of mt.
func sHint(c *ui.Context, p *theme.Palette, s string, mt float32) ui.Element {
	return sDesc(c, p, s, 0).Margin(mt, 0, 0, 22.75)
}

// ---- Select ----

type selOpt struct{ value, label string }

type selectState struct {
	open bool
	pres presence
	h    float32
	spin bool // a Loader2 before the value (the Appshots hotkey select)
}

func (s *settingsWindow) anySelectOpen() bool {
	for _, st := range s.sel {
		if st.open {
			return true
		}
	}
	return false
}

func (s *settingsWindow) selState(id string) *selectState {
	if s.sel == nil {
		s.sel = map[string]*selectState{}
	}
	st := s.sel[id]
	if st == nil {
		st = &selectState{}
		s.sel[id] = st
	}
	return st
}

type selItemKey struct{}

// sSelect is SelectTrigger className="w-full" with its popper
// SelectContent: a 29.25 bordered trigger (px-3 py-2, 12px corners,
// chevron opacity-50) over a bg-popover list of 26px items that opens
// below it, 4px off and translate-y-1, with tw-animate-css's fade + zoom
// + slide-in-from-top-2. It returns the picked value and whether one was
// picked.
func (s *settingsWindow) sSelect(c *ui.Context, p *theme.Palette, id, value string, opts []selOpt) (string, bool) {
	st := s.selState(id)
	cur := value
	for _, o := range opts {
		if o.value == value {
			cur = o.label
		}
	}
	r := float32(swCardRadius)
	if s.m2SelRadius > 0 { // m2: outside .settings-shell
		r = s.m2SelRadius
	}
	trig := ui.ButtonBase(c.Key("select-"+id)).Height(swControlH).Padding(6.5, 9.75).Radius(r).
		Border(1, p.Input).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(6.5).Label(cur).
		Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
	if p.Dark {
		bg := p.Input.Alpha(0.3)
		if trig.Hovered() {
			bg = p.Input.Alpha(0.5)
		}
		trig.Background(bg)
	}
	z6rSelect(trig) // z6: the retro white field (z6r_controls.go)
	trig.Children(func() {
		if st.spin {
			g4Spin(trig, ui.Icon(c, siLoaderCircle).Size(9.75, 9.75).TextColor(p.Foreground).Opacity(0.6).Margin(0, -1.625, 0, 0)) // gap-1.5 inside the gap-2 trigger
		}
		// data-[placeholder]:text-muted-foreground: Radix items can't have an
		// empty value, so an empty value is always the SelectValue placeholder.
		fg := p.Foreground
		if value == "" {
			fg = p.MutedForeground
		}
		ui.Text(c, cur).FontSize(textSm).LineHeight(lhSm).TextColor(fg).MaxLines(1).Ellipsis("…").Grow(1).TextAlign(ui.Start)
		ui.Icon(c, siChevronDown).Size(13, 13).TextColor(p.MutedForeground).Opacity(0.5)
	})
	if trig.Clicked() {
		st.open = !st.open
	}
	picked, ok := "", false
	shown := mpSelectShown(&st.pres, st.open) // mp_settings.go: Radix Select closes at once
	if !shown {
		return picked, ok
	}
	open := st.open
	ui.PopoverBase(c, trig, &shown, func(panel ui.Element) {
		// sideOffset 4 plus data-[side=bottom]:translate-y-1.
		panel.Margin(4+3.25, 0, 0, 0)
		tw := trig.Bounds().W
		panel.MinWidth(max(tw, 104)).MaxHeight(300).Padding(3.25).Radius(radiusMd).Clip().
			Background(p.Popover).Border(1, p.Border).
			Shadow(0, 4, 6, -1, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 2, 4, -2, ui.RGBA(0, 0, 0, 0.1))
		_, wh := c.Size()
		ab := trig.Bounds()
		if h := panel.Bounds().H; h > 0 {
			st.h = h
		}
		if st.h > 0 && ab.Y+ab.H+7.25+st.h > wh {
			st.pres.radix(panel, open, 0, slide, 0, 1)
		} else {
			st.pres.radix(panel, open, 0, -slide, 0, 0)
		}
		panel.Children(func() {
			ui.Scroll(c).Children(func() {
				for i, o := range opts {
					checked := o.value == value
					it := ui.ButtonBase(c.Key(o.value)).Height(26).Padding(0, 26, 0, 6.5).Radius(radiusSm).AlignItems(ui.Center).Label(o.label)
					if i < len(opts)-1 {
						it.Margin(0, 0, 1.625, 0)
					}
					hi, ch := float32(0.15), float32(0.2)
					if p.Dark {
						hi, ch = 0.25, 0.3
					}
					switch {
					case it.Hovered():
						it.Background(p.Primary.Alpha(hi))
					case checked:
						it.Background(p.Primary.Alpha(ch))
					}
					it.Transition(colorFade(hoverDuration))
					it.Children(func() {
						ui.Text(c, o.label).Grow(1).TextAlign(ui.Start).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(1)
						if checked {
							ui.Icon(c, siCheck).Size(13, 13).TextColor(p.MutedForeground).Absolute().Right(6.5).Top(6.5)
						}
					})
					if it.Clicked() && open {
						picked, ok = o.value, true
						st.open = false
					}
				}
			})
		})
	})
	if open && !shown {
		st.open = false
	}
	return picked, ok
}

// settingsSelectMenus is a hook for window-level popups; Selects place
// their own lists with PopoverBase.
func (a *App) settingsSelectMenus(c *ui.Context, p *theme.Palette) {}

// ---- grouped rows (after T3Code's SettingsSection / SettingsRow) ----

// sGroupRows counts the rows drawn in the group being drawn, so each row
// after the first draws the hairline above it.
var sGroupRows *int

// sGroup is a section title above one rounded card whose rows are divided
// by hairlines; an empty title draws the card alone.
func sGroup(c *ui.Context, p *theme.Palette, title string, fn func()) ui.Element {
	return ui.Column(c).Gap(8.125).Children(func() {
		if title != "" {
			ui.Text(c, title).Padding(0, 13).FontSize(13).FontWeight(600).LineHeight(1.5).TextColor(p.Foreground).
				TextAlign(ui.Start)
		}
		bg := p.Card
		if !p.Dark {
			bg = ui.Hex("#f8fafc") // the settings card's --card
		}
		card := w3Etched(ui.Column(c).Radius(swCardRadius).Border(1, p.Border).Background(bg).
			Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05)))
		prev, n := sGroupRows, 0
		sGroupRows = &n
		card.Children(fn)
		sGroupRows = prev
	})
}

// sRowSpec is one row: the title (with an optional one-line description
// and "Learn more" link) on the left, the control on the right, and
// anything full-width (a model picker, a text area) below. badge draws
// after the title (a "Custom" pill); reset, when set, is a ↺ before the
// control that puts the default back (settings_reset.go resetFor); alert
// is a line in the destructive tone under the description.
type sRowSpec struct {
	title, desc, link string
	alert             string
	control, below    func()
	badge, reset      func()
}

// sRow is a title on the left and its control on the right.
func sRow(c *ui.Context, p *theme.Palette, title, desc string, control func()) ui.Element {
	return sRowOf(c, p, sRowSpec{title: title, desc: desc, control: control})
}

// sRowOf draws spec as a row of the group being drawn.
func sRowOf(c *ui.Context, p *theme.Palette, spec sRowSpec) ui.Element {
	if sGroupRows != nil {
		if *sGroupRows > 0 {
			ui.Box(c).Height(1).Shrink(0).Background(p.Border.Alpha(0.6))
		}
		*sGroupRows++
	}
	row := ui.Column(c).Padding(9.75, 13).Gap(9.75).Radius(swCardRadius)
	return row.Children(func() {
		ui.Row(c).Gap(19.5).AlignItems(ui.Center).Justify(ui.SpaceBetween).MinHeight(swControlH).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1.625).Children(func() {
				if spec.badge != nil {
					ui.Row(c).Gap(6.5).AlignItems(ui.Center).Wrap().Children(func() {
						ui.Text(c, spec.title).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).TextAlign(ui.Start)
						spec.badge()
					})
				} else {
					ui.Text(c, spec.title).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).TextAlign(ui.Start)
				}
				if spec.alert != "" {
					defer func() {
						ui.Text(c, spec.alert).FontSize(textXs).FontWeight(500).LineHeight(lhXs).TextColor(p.Destructive).TextAlign(ui.Start)
					}()
				}
				if spec.desc == "" && spec.link == "" {
					return
				}
				ui.Row(c).Wrap().GapX(6.5).AlignItems(ui.Center).Children(func() {
					if spec.desc != "" {
						sDesc(c, p, spec.desc, 0).TextAlign(ui.Start)
					}
					if spec.link != "" && sLink(c, p, i18n.T("common.learnMore", "Learn more")).Clicked() {
						openExternal(spec.link)
					}
				})
			})
			if spec.control != nil || spec.reset != nil {
				ui.Row(c).Shrink(0).Gap(6.5).AlignItems(ui.Center).Justify(ui.End).Children(func() {
					if spec.reset != nil && sResetButton(c.Key("row-reset"), p).Clicked() {
						spec.reset()
					}
					if spec.control != nil {
						spec.control()
					}
				})
			}
		})
		if spec.below != nil {
			spec.below()
		}
	})
}

// sBlock is free-form content as one row of the group being drawn: the
// row's padding and hairline, without the title / control split.
func sBlock(c *ui.Context, p *theme.Palette, fn func()) ui.Element {
	if sGroupRows != nil {
		if *sGroupRows > 0 {
			ui.Box(c).Height(1).Shrink(0).Background(p.Border.Alpha(0.6))
		}
		*sGroupRows++
	}
	return ui.Column(c).Padding(9.75, 13).Gap(9.75).Children(fn)
}

// rowSelect is sSelect as a row's control: at least 160 wide.
func (s *settingsWindow) rowSelect(c *ui.Context, p *theme.Palette, id, value string, opts []selOpt) (v string, ok bool) {
	ui.Column(c).MinWidth(160).AlignItems(ui.Stretch).Children(func() {
		v, ok = s.sSelect(c, p, id, value, opts)
	})
	return v, ok
}

// sAdvOpen is which Advanced folds are open, for this run of the app.
var sAdvOpen = map[string]bool{}

type advChevKey struct{}

// sAdvanced is the Advanced fold at the bottom of a page, closed until
// opened: a muted "Advanced" with a chevron that turns down as it opens
// (150ms, strong ease-out) over a group of its rows, which appear at once.
// A search jump to one of anchors opens it first.
func sAdvanced(c *ui.Context, p *theme.Palette, id string, anchors map[string]bool, fn func()) {
	if a2Anc.reveal && anchors[a2Anc.id] {
		sAdvOpen[id] = true
	}
	open := sAdvOpen[id]
	label := i18n.T("settings.advanced.title", "Advanced")
	ui.Column(c.Key("advanced-" + id)).Gap(8.125).Children(func() {
		b := ui.ButtonBase(c.Key("toggle")).Gap(4.875).Padding(3.25, 13).AlignItems(ui.Center).AlignSelf(ui.Start).Label(label)
		fg := p.MutedForeground
		if b.Hovered() || open {
			fg = p.Foreground
		}
		fg = fadeColor(b, fgKey{}, fg, hoverDuration)
		deg := float32(-90)
		if open {
			deg = 0
		}
		deg = b.AnimateWith(advChevKey{}, deg, hoverDuration, a2PulseEase)
		b.Children(func() {
			ui.Icon(c, siChevronDown).Size(13, 13).TextColor(fg).Rotate(deg)
			ui.Text(c, label).FontSize(13).FontWeight(600).LineHeight(1.5).TextColor(fg)
		})
		if b.Clicked() {
			sAdvOpen[id] = !open
			open = !open
		}
		if open {
			sGroup(c, p, "", fn)
		}
	})
}
