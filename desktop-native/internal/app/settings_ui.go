package app

import (
	"fmt"
	"runtime"
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// UISettings.tsx: the theme, font, layout, sidebar (with the GTD label
// manager), editor, trackpad haptics (macOS) and terminal Cards,
// space-y-6 apart.

const (
	uiSFontSizeDefault  = 13 // UI_FONT_SIZE_DEFAULT
	uiSSidebarWDefault  = 256
	uiSArtifactWDefault = 420 // ARTIFACT_PANEL_DEFAULTS.defaultWidth
	uiSTermFontDefault  = `Menlo, Monaco, "Courier New", monospace`
)

func init() {
	settingsPages["ui"] = (*App).settingsUI
	for k, v := range map[string]any{
		"ui.fontSize":               float64(uiSFontSizeDefault),
		"ui.fontFamily":             "",
		"ui.density":                "compact",
		"ui.sidebarWidth":           float64(uiSSidebarWDefault),
		"ui.artifactPanelWidth":     float64(uiSArtifactWDefault),
		"ui.showLineNumbers":        false,
		"ui.wordWrap":               true,
		"ui.showMinimap":            false,
		"ui.useSystemCaret":         false,
		"ui.showEditDiffPreview":    true,
		"ui.sidebarMode":            "simple",
		"ui.toolCardDefaultExpand":  "auto",
		"ui.haptics.enabled":        true,
		"ui.haptics.style":          "edc",
		"ui.haptics.strength":       "strong",
		"terminal.fontFamily":       uiSTermFontDefault,
		"terminal.fontSize":         float64(13),
		"terminal.persistTerminals": true,
		"terminal.cursorBlink":      true,
	} {
		settingsDefaults[k] = v
	}
}

// uiSPage is the section's own state: the system font list, the two font
// comboboxes, the sidebar slider's value and the label manager.
type uiSPage struct {
	fontsAsked   bool
	fontsLoading bool
	fonts        []string
	widths       map[string]float32 // each font's name measured in itself

	global, term uiSCombo
	sidebarW     float64

	labels uiSLabels
}

func uiSState(s *settingsWindow) *uiSPage { return pageState[uiSPage](s, "ui") }

// loadFonts fetches the system font list once per window; the comboboxes
// are disabled while it loads.
func (a *App) uiSLoadFonts(st *uiSPage) {
	if st.fontsAsked || a.client == nil {
		return
	}
	st.fontsAsked, st.fontsLoading = true, true
	client := a.client
	go func() {
		fonts, err := client.UISSystemFonts(a.ctx)
		a.update(func() {
			st.fontsLoading = false
			if err == nil {
				st.fonts = fonts
			}
		})
	}()
}

func (a *App) settingsUI(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := uiSState(s)
	a.uiSLoadFonts(st)
	T := i18n.T
	ui.Column(c).Gap(19.5).Children(func() {
		// Appearance: the theme tiles. They apply at once, as setTheme
		// does, and are saved with the rest.
		a2Card("settings-ui-theme", c.Key("theme"), p, func() { // a2_anchor.go
			sH3(c, p, T("settings.ui.title", "User Interface"), 13)
			sStack(c, 13, func() {
				ui.Column(c).Children(func() {
					sLabel(c, p, T("settings.theme", "Theme")).Margin(0, 0, 6.5, 0)
					cur := a.themeSetting
					if cur != "light" && cur != "dark" {
						cur = "system"
					}
					uiSGrid(c, 9.75, 3, []func(){
						func() { a.uiSThemeTile(c, p, "light", T("settings.appearance.light", "Light"), siUiSun, cur) },
						func() { a.uiSThemeTile(c, p, "dark", T("settings.appearance.dark", "Dark"), siUiMoon, cur) },
						func() {
							a.uiSThemeTile(c, p, "system", T("settings.appearance.system", "System"), siUiLaptopMinimal, cur)
						},
					})
				})
			})
		})

		// Font Settings
		a2Card("settings-ui-font", c.Key("font"), p, func() { // a2_anchor.go
			sH3(c, p, T("settings.ui.fontSettings", "Font Settings"), 13)
			sStack(c, 13, func() {
				ui.Column(c).Children(func() {
					sLabel(c, p, T("settings.ui.fontFamily", "Font Family")).Margin(0, 0, 6.5, 0)
					fam := s.str("ui.fontFamily")
					shown := fam
					if shown == "" {
						shown = T("settings.ui.systemDefault", "System Default")
					}
					a.uiSFontCombo(c.Key("global-font"), p, st, &st.global, shown, fam, fam, true, func(v string) { s.set("ui.fontFamily", v) })
					sDesc(c, p, T("settings.ui.fontFamilyDesc", ""), 0).Margin(6.5, 0, 0, 0)
				})
				uiSNumberBlock(c, p, s, "ui.fontSize", T("settings.ui.fontSize", "Font Size"), 10, 32)
			})
		})

		// Layout Settings
		a2Card("settings-ui-layout", c.Key("layout"), p, func() { // a2_anchor.go
			sH3(c, p, T("settings.ui.layoutSettings", "Layout Settings"), 13)
			sStack(c, 13, func() {
				ui.Column(c).Children(func() {
					sLabel(c, p, T("settings.ui.interfaceDensity", "Interface Density")).Margin(0, 0, 6.5, 0)
					cur := s.str("ui.density")
					var cells []func()
					for _, d := range []struct{ v, l, d string }{
						{"compact", T("settings.ui.compact", "Compact"), T("settings.ui.compactDesc", "")},
						{"comfortable", T("settings.ui.comfortable", "Comfortable"), T("settings.ui.comfortableDesc", "")},
						{"spacious", T("settings.ui.spacious", "Spacious"), T("settings.ui.spaciousDesc", "")},
					} {
						cells = append(cells, func() {
							if uiSTextTile(c.Key("density-"+d.v), p, d.l, d.d, cur == d.v) {
								s.set("ui.density", d.v)
							}
						})
					}
					uiSGrid(c, 9.75, 3, cells)
				})
				ui.Column(c).Children(func() {
					st.sidebarW = s.num("ui.sidebarWidth")
					label := T("settings.ui.sidebarWidth", "Sidebar Width") + ": " + strconv.FormatFloat(st.sidebarW, 'f', -1, 64) + "px"
					sLabel(c, p, label).Margin(0, 0, 6.5, 0)
					if netSSlider(c, p, "sidebar-width", T("settings.ui.sidebarWidth", "Sidebar Width"), &st.sidebarW, 200, 400, 10) {
						s.set("ui.sidebarWidth", st.sidebarW)
					}
					netSScale(c, p, "200px", "300px", "400px")
				})
				// Reset Layout: both divider widths back to stock.
				ui.Row(c.Key("reset")).Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(13).Children(func() {
					ui.Column(c).Shrink(1).MinWidth(0).Children(func() {
						ui.Text(c, T("layout.reset", "Reset Layout")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
						sDesc(c, p, T("layout.resetDesc", ""), 0).Margin(1.625, 0, 0, 0)
					})
					atDefaults := s.num("ui.sidebarWidth") == uiSSidebarWDefault && s.num("ui.artifactPanelWidth") == uiSArtifactWDefault
					if sButton(c, p, btnOutlineSm, T("layout.resetAction", "Reset"), atDefaults).Shrink(0).Clicked() && !atDefaults {
						s.set("ui.sidebarWidth", float64(uiSSidebarWDefault))
						s.set("ui.artifactPanelWidth", float64(uiSArtifactWDefault))
					}
				})
			})
		})

		// Sidebar Settings, with the label manager in GTD mode.
		a2Card("settings-ui-sidebar", c.Key("sidebar"), p, func() { // a2_anchor.go
			sH3(c, p, T("settings.ui.sidebarSettings", "Sidebar Settings"), 13)
			sStack(c, 13, func() {
				mode := s.str("ui.sidebarMode")
				ui.Column(c).Children(func() {
					sLabel(c, p, T("settings.ui.sidebarMode", "Sidebar Mode")).Margin(0, 0, 6.5, 0)
					var cells []func()
					for _, m := range []struct {
						v, l, d string
						icon    *ui.SVG
					}{
						{"project", T("settings.ui.sidebarProject", "Projects"), T("settings.ui.sidebarProjectDesc", ""), siUiFolderKanban},
						{"simple", T("settings.ui.sidebarSimple", "Simple"), T("settings.ui.sidebarSimpleDesc", ""), siUiList},
						{"gtd", T("settings.ui.sidebarGtd", "GTD"), T("settings.ui.sidebarGtdDesc", ""), siUiLayoutGrid},
					} {
						cells = append(cells, func() {
							if uiSModeTile(c.Key("mode-"+m.v), p, m.icon, m.l, m.d, mode == m.v) {
								s.set("ui.sidebarMode", m.v)
							}
						})
					}
					uiSGrid(c, 9.75, 3, cells)
				})
				if mode == "gtd" {
					a.uiSLabelSection(c, p, st)
				}
			})
		})

		// Editor Settings
		a2Card("settings-ui-editor", c.Key("editor"), p, func() { // a2_anchor.go
			sH3(c, p, T("settings.ui.editorSettings", "Editor Settings"), 13)
			sStack(c, 13, func() {
				for _, k := range []string{"showLineNumbers", "wordWrap", "showMinimap", "useSystemCaret", "showEditDiffPreview"} {
					s.checkbox(c, p, "ui."+k, T("settings.ui."+k, k), false)
					sHint(c.Key("hint-"+k), p, T("settings.ui."+k+"Desc", ""), 0)
				}
				ui.Column(c).Padding(6.5, 0, 0, 0).Children(func() {
					sLabel(c, p, T("settings.ui.toolCardDefaultExpand", "Tool Card Default Expand")).Margin(0, 0, 6.5, 0)
					cur := s.str("ui.toolCardDefaultExpand")
					if cur == "" {
						cur = "auto"
					}
					var cells []func()
					for _, o := range []struct{ v, l, d string }{
						{"auto", T("settings.ui.toolCardExpandAuto", "Auto"), T("settings.ui.toolCardExpandAutoDesc", "")},
						{"always", T("settings.ui.toolCardExpandAlways", "Always"), T("settings.ui.toolCardExpandAlwaysDesc", "")},
						{"never", T("settings.ui.toolCardExpandNever", "Never"), T("settings.ui.toolCardExpandNeverDesc", "")},
					} {
						cells = append(cells, func() {
							if uiSTextTile(c.Key("expand-"+o.v), p, o.l, o.d, cur == o.v) {
								s.set("ui.toolCardDefaultExpand", o.v)
							}
						})
					}
					uiSGrid(c, 9.75, 3, cells)
					sDesc(c, p, T("settings.ui.toolCardDefaultExpandDesc", ""), 0).Margin(6.5, 0, 0, 0)
				})
			})
		})

		// Trackpad Haptics, macOS only.
		if runtime.GOOS == "darwin" {
			// Card's gap-6 spaces the title, description and body
			// on top of their margins.
			a2Card("settings-ui-haptics", c.Key("haptics"), p, func() { // a2_anchor.go
				sH3(c, p, T("settings.ui.haptics", "Trackpad Haptics"), 3.25)
				sDesc(c, p, T("settings.ui.hapticsDesc", ""), 13)
				a.uiSHaptics(c, p)
			})
		}

		// Terminal Settings
		a2Card("settings-ui-terminal", c.Key("terminal"), p, func() { // a2_anchor.go
			sH3(c, p, T("settings.ui.terminalSettings", "Terminal Settings"), 13)
			sStack(c, 13, func() {
				ui.Column(c).Children(func() {
					sLabel(c, p, T("settings.ui.terminalFontFamily", "Font Family")).Margin(0, 0, 6.5, 0)
					fam := s.str("terminal.fontFamily")
					shown := fam
					if shown == "" {
						shown = T("settings.ui.selectFont", "Select a font...")
					}
					a.uiSFontCombo(c.Key("term-font"), p, st, &st.term, shown, fam, fam, false, func(v string) { s.set("terminal.fontFamily", v) })
					sDesc(c, p, T("settings.ui.terminalFontFamilyDesc", ""), 0).Margin(6.5, 0, 0, 0)
				})
				uiSNumberBlock(c, p, s, "terminal.fontSize", T("settings.ui.terminalFontSize", "Font Size"), 8, 24)
				uiSTermSwitch(c, p, s, "terminal.persistTerminals", T("settings.ui.persistTerminals", ""), T("settings.ui.persistTerminalsDesc", ""))
				uiSTermSwitch(c, p, s, "terminal.cursorBlink", T("settings.ui.terminalCursorBlink", ""), T("settings.ui.terminalCursorBlinkDesc", ""))
			})
		})
	})
	a.uiSLabelDialog(c, p, st)
	a.uiSDeleteDialog(c, p, st)
}

// uiSGrid is grid grid-cols-N gap-g: rows of n equal columns whose cells
// stretch to the row's tallest.
func uiSGrid(c *ui.Context, gap float32, n int, cells []func()) {
	ui.Column(c).Gap(gap).Children(func() {
		for r := 0; r < len(cells); r += n {
			ui.Row(c.Key(fmt.Sprint("row", r))).Gap(gap).AlignItems(ui.Stretch).Children(func() {
				for i := r; i < r+n; i++ {
					ui.Column(c.Key(fmt.Sprint("cell", i))).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
						if i < len(cells) {
							cells[i]()
						}
					})
				}
			})
		}
	})
}

// uiSTile is the option button the section's grids share: border
// rounded-lg text-center transition-all, border-gray-200
// hover:border-gray-300 (dark gray-700 / gray-600), and border-primary
// bg-primary/10 text-primary (dark bg-primary/20) when selected. It
// returns the button and the text color its label takes.
func uiSTile(c *ui.Context, p *theme.Palette, label string, selected bool, pad float32) (ui.Element, ui.Color) {
	b := ui.ButtonBase(c).Column().Justify(ui.Center).AlignItems(ui.Stretch).Padding(pad).Radius(swCardRadius).Label(label).Grow(1)
	border, hover := ui.Hex("#e5e7eb"), ui.Hex("#d1d5db")
	if p.Dark {
		border, hover = ui.Hex("#374151"), ui.Hex("#4b5563")
	}
	fg := p.Foreground
	switch {
	case selected:
		border, fg = p.Primary, p.Primary
		if p.Dark {
			b.Background(p.Primary.Alpha(0.2))
		} else {
			b.Background(p.Primary.Alpha(0.1))
		}
	case b.Hovered():
		border = hover
	}
	b.Border(1, border).Transition(colorFade(hoverDuration))
	return b, fadeColor(b, fgKey{}, fg, hoverDuration)
}

// uiSThemeTile is a theme option: p-3 gap-1, the 24px icon in a mb-1 div
// over its text-sm font-medium name.
func (a *App) uiSThemeTile(c *ui.Context, p *theme.Palette, value, label string, icon *ui.SVG, cur string) {
	b, fg := uiSTile(c.Key("theme-"+value), p, label, cur == value, 9.75)
	b.Gap(3.25).Children(func() {
		ui.Icon(c, icon).Size(24, 24).AlignSelf(ui.Center).Margin(0, 0, 3.25, 0).TextColor(fg)
		ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextAlign(ui.Center).TextColor(fg)
	})
	if b.Clicked() {
		a.themeSetting = value
		a.sw.set("general.theme", value)
		a.a2PutTheme(value) // a2_settings.go: setTheme saves at once
		if a.win != nil {
			a.win.Invalidate()
		}
	}
}

// uiSTileLH is a font-medium div's line box in a button: the 13px root at
// line-height 1.4.
const uiSTileLH = 18.2

// uiSTextTile is a p-3 option of a font-medium name over a text-xs muted
// mt-1 description (an empty one is left out).
func uiSTextTile(c *ui.Context, p *theme.Palette, label, desc string, selected bool) bool {
	b, fg := uiSTile(c, p, label, selected, 9.75)
	b.Children(func() {
		ui.Text(c, label).FontSize(13).FontWeight(500).LineHeight(czDenLH()).TextAlign(ui.Center).TextColor(fg)
		if desc != "" {
			ui.Text(c, desc).FontSize(textXs).LineHeight(lhXs).TextAlign(ui.Center).TextColor(p.MutedForeground).Margin(3.25, 0, 0, 0)
		}
	})
	return b.Clicked()
}

// uiSModeTile is a sidebar mode: p-4 gap-2, the 20px icon, the
// font-medium name and its text-xs muted description.
func uiSModeTile(c *ui.Context, p *theme.Palette, icon *ui.SVG, label, desc string, selected bool) bool {
	b, fg := uiSTile(c, p, label, selected, 13)
	b.Gap(6.5).Children(func() {
		ui.Icon(c, icon).Size(20, 20).AlignSelf(ui.Center).TextColor(fg)
		ui.Text(c, label).FontSize(13).FontWeight(500).LineHeight(czDenLH()).TextAlign(ui.Center).TextColor(fg)
		ui.Text(c, desc).FontSize(textXs).LineHeight(lhXs).TextAlign(ui.Center).TextColor(p.MutedForeground)
	})
	return b.Clicked()
}

// uiSNumberBlock is a size field: the label, a w-24 NumberField with a
// text-sm muted "px" gap-3 after it, and the "lo – hi px" range mt-2.
func uiSNumberBlock(c *ui.Context, p *theme.Palette, s *settingsWindow, path, label string, lo, hi float64) {
	ui.Column(c.Key("num-" + path)).Children(func() {
		sFieldLabel(c, p, label)
		ui.Row(c).Gap(9.75).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Width(78).Shrink(0).Children(func() {
				s.netSNumber(c, p, path, label, "", lo, hi, 1)
			})
			ui.Text(c, "px").FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
		})
		sDesc(c, p, fmt.Sprintf("%g – %g px", lo, hi), 0).Margin(6.5, 0, 0, 0)
	})
}

// uiSTermSwitch is a terminal toggle: a text-sm font-medium label (in a
// block, so the 18.2 line box of the root) over its text-xs muted
// description, and the Switch, justify-between.
func uiSTermSwitch(c *ui.Context, p *theme.Palette, s *settingsWindow, path, label, desc string) {
	ui.Row(c.Key(path)).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
		ui.Column(c).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(netSLabelLH / textSm).TextColor(p.Foreground)
			sDesc(c, p, desc, 0)
		})
		if sSwitch(c, p, label, s.on(path)) {
			s.set(path, !s.on(path))
		}
	})
}

// uiSHaptics is the haptics card's body: the enable switch and, while on,
// the ratchet style and strength grids (grid-cols-3 gap-2) and the hint.
func (a *App) uiSHaptics(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	T := i18n.T
	enabled := s.on("ui.haptics.enabled")
	style, strength := s.str("ui.haptics.style"), s.str("ui.haptics.strength")
	update := func(e bool, st, sg string) {
		s.set("ui.haptics", map[string]any{"enabled": e, "style": st, "strength": sg})
		a.c4HapticPreview(e, st, sg) // c4_haptics.go: feel the pick
	}
	sStack(c, 13, func() {
		ui.Row(c.Key("haptics-enabled")).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			label := T("settings.ui.hapticsEnabled", "Enable haptic feedback")
			ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
			if sSwitch(c, p, label, enabled) {
				update(!enabled, style, strength)
			}
		})
		if !enabled {
			return
		}
		ui.Column(c).Children(func() {
			sLabel(c, p, T("settings.ui.hapticsStyle", "Ratchet style")).Margin(0, 0, 6.5, 0)
			var cells []func()
			for _, v := range []string{"edc", "single", "double", "engage", "triple", "soft"} {
				cells = append(cells, func() {
					if uiSTextTile(c.Key("style-"+v), p, T("settings.ui.hapticStyle_"+v, v), T("settings.ui.hapticStyle_"+v+"_desc", ""), style == v) {
						update(enabled, v, strength)
					}
				})
			}
			uiSGrid(c, 6.5, 3, cells)
		})
		ui.Column(c).Children(func() {
			sLabel(c, p, T("settings.ui.hapticsStrength", "Strength")).Margin(0, 0, 6.5, 0)
			var cells []func()
			for _, v := range []string{"weak", "medium", "strong"} {
				cells = append(cells, func() {
					if uiSTextTile(c.Key("strength-"+v), p, T("settings.ui.hapticStrength_"+v, v), "", strength == v) {
						update(enabled, style, v)
					}
				})
			}
			uiSGrid(c, 6.5, 3, cells)
		})
		sDesc(c, p, T("settings.ui.hapticsPreviewHint", ""), 0)
	})
}
