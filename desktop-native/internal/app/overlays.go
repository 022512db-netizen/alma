package app

import (
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ---- navigation (the title bar's back / forward, Cmd+[ / Cmd+]) ----

// navigate enters id ("" = new chat), recording where we came from.
func (a *App) navigate(id string) {
	if a.rc.parent != nil && herdr.IsAgentsPath(id) { // herdr is this computer's side (rc_host.go)
		a.rc.parent.navigate(id)
		return
	}
	if id == a.cvRoute() {
		return
	}
	a.pushNav(id)
	a.cvEnter(id)
}

// pushNav records the current route before leaving it for id.
func (a *App) pushNav(id string) {
	if id == a.cvRoute() {
		return
	}
	a.navBack = append(a.navBack, a.cvRoute())
	if len(a.navBack) > 100 {
		a.navBack = a.navBack[len(a.navBack)-100:]
	}
	a.navFwd = a.navFwd[:0]
}

// routeAlive reports whether a history entry can still be entered.
func (a *App) routeAlive(id string) bool {
	return id == "" || strings.HasPrefix(id, "/") || a.threadByID(id) != nil
}

func (a *App) canGoBack() bool {
	for _, id := range a.navBack {
		if a.routeAlive(id) {
			return true
		}
	}
	return false
}

func (a *App) canGoForward() bool {
	for _, id := range a.navFwd {
		if a.routeAlive(id) {
			return true
		}
	}
	return false
}

func (a *App) goBack() {
	for len(a.navBack) > 0 {
		id := a.navBack[len(a.navBack)-1]
		a.navBack = a.navBack[:len(a.navBack)-1]
		if a.routeAlive(id) && id != a.cvRoute() {
			a.navFwd = append(a.navFwd, a.cvRoute())
			a.cvEnter(id)
			return
		}
	}
}

func (a *App) goForward() {
	for len(a.navFwd) > 0 {
		id := a.navFwd[len(a.navFwd)-1]
		a.navFwd = a.navFwd[:len(a.navFwd)-1]
		if a.routeAlive(id) && id != a.cvRoute() {
			a.navBack = append(a.navBack, a.cvRoute())
			a.cvEnter(id)
			return
		}
	}
}

// ---- shared menu pieces ----

// menuPanel styles a popover panel the way Alma's DropdownMenuContent
// looks: bg-popover, 1px border, rounded-md, p-1, shadow-md.
func menuPanel(panel ui.Element, p *theme.Palette, w float32) ui.Element {
	// Magpie's .pop.row-menu: 11 round, 4 in, a 1px --line edge over
	// --pop-bg's frosted white, and --shadow under it.
	return w3Menu(panel.Width(w).Padding(4).Gap(1).Radius(mgPopRadius).Background(p.Popover.Alpha(popAlpha(p))).BackdropBlur(24).Border(1, p.Border).
		FloatShadow(0, 16, 44, 0, popShade(p)).FloatShadow(0, 2, 8, 0, popShadeNear(p))) // w3_retro.go
}

// menuItem is Magpie's .pop li: 30 high, 7 round, 8 in, a 16 icon 9 from
// 12.5px text, --sel under the pointer.
func menuItem(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, fg ui.Color) ui.Element {
	b := ui.ButtonBase(c).Height(mgRowH).Radius(mgRowRadius).PaddingStart(8).PaddingEnd(8).Gap(9).AlignItems(ui.Center).Label(label)
	if b.Hovered() {
		b.Background(menuHover(p))
		fg = w3MenuHover(b, fg) // w3_retro.go
	}
	return b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(15, 15).TextColor(fg)
		}
		ui.Text(c, label).Grow(1).TextAlign(ui.Start).FontSize(mgTextMenu).LineHeight(1.4).TextColor(fg).MaxLines(1).Ellipsis("…")
	})
}

// menuSeparator is -mx-1 my-1 h-px. Its 3.25 top margin collapses with
// the preceding item's mb-0.5 (1.625), so only the difference is added.
func menuSeparator(c *ui.Context, p *theme.Palette) {
	ui.Box(c).Height(1).Margin(3, -4, 3, -4).Background(lineSoft(p)) // --line-2
}

// ---- sidebar row context menu ----

type threadMenuState struct {
	threadID string
	x, y     float32
}

func (a *App) threadMenu(c *ui.Context, p *theme.Palette) {
	if a.sbThreadMenu(c, p) {
		return
	}
	open := a.menu != nil
	if open {
		a.menuShown = *a.menu
	}
	if !a.menuPres.shown(open) {
		return
	}
	m := &a.menuShown
	t := a.threadByID(m.threadID)
	if t == nil {
		a.menu, a.menuPres = nil, presence{}
		return
	}
	// 5 items at 26 + 4 × mb-0.5, a separator with collapsed my-1,
	// p-1 and the 1px border.
	const w, h = 156, 5*26 + 4*1.625 + 3.25 + 1 + 3.25 + 2*3.25 + 2
	// Radix positions at the integer pointer position, sideOffset 2 in x,
	// flipped to its left near the right edge (mr_ctxmenu.go).
	x, y, dx := mrCtxPosC(c, m.x, m.y, w, h)
	ui.Overlay(c, func() {
		panel := menuPanel(ui.Column(c.Key("thread-menu")), p, w).Absolute().Left(x).Top(y)
		// ContextMenu content is side=right of the pointer: it slides in
		// from the left. context-menu.tsx sets no origin class, so it scales
		// about its centre.
		a.menuPres.radix(panel, open, dx, 0, .5, .5)
		panel.Children(func() {
			close := func() { a.menu = nil }
			if menuItem(c, p, luPencil, "Rename", p.Foreground).Margin(0, 0, 1.625, 0).Clicked() && open {
				title := t.Title
				if title == "" {
					title = api.NewThreadTitle
				}
				a.renaming, a.renameText = t.ID, title
				close()
			}
			if menuItem(c, p, luCopy, "Copy thread ID", p.Foreground).Margin(0, 0, 1.625, 0).Clicked() && open {
				c.WriteClipboard(t.ID)
				close()
			}
			favLabel := "Add to Favorites"
			if t.IsFavorited {
				favLabel = "Remove from Favorites"
			}
			if menuItem(c, p, luStar, favLabel, p.Foreground).Margin(0, 0, 1.625, 0).Clicked() && open {
				a.setFavorite(t.ID, !t.IsFavorited)
				close()
			}
			menuSeparator(c, p)
			if menuItem(c, p, luSquareCheckBig, "Select Mode", p.Foreground).Margin(0, 0, 1.625, 0).Clicked() && open {
				a.selectMode = true
				a.selected = map[string]bool{t.ID: true}
				close()
			}
			if menuItem(c, p, luTrash2, "Delete", p.Destructive).Clicked() && open {
				a.deleteThread(t.ID)
				close()
			}
		})
		if open && (panel.PressedOutside() || panel.OverlayShortcut(0, ui.KeyEscape)) {
			a.menu = nil
		}
	})
}

// sidebarModeSwitch is SidebarModeSwitcher: a caption over a segmented
// Simple / Project / GTD control.
func (a *App) sidebarModeSwitch(c *ui.Context, p *theme.Palette) {
	ui.Column(c).Padding(1.6, 3.25, 3.25, 3.25).Children(func() {
		ui.Text(c, "SIDEBAR").FontSize(10).FontWeight(500).LetterSpacing(0.8).
			TextColor(p.MutedForeground.Alpha(0.7)).Padding(0, 3.25, 3.25, 3.25)
		ui.Row(c).Gap(1.6).Padding(1.6).Radius(radiusMd).Background(p.Muted.Alpha(0.6)).Children(func() {
			for _, m := range []struct {
				value, label string
				icon         *ui.SVG
			}{{"simple", "Simple", luList}, {"project", "Project", luFolderKanban}, {"gtd", "GTD", luLayoutGrid}} {
				on := a.sidebarMode == m.value || a.sidebarMode == "" && m.value == "simple"
				b := ui.ButtonBase(c).Grow(1).Height(22).Radius(radiusSm).Gap(4).Justify(ui.Center).AlignItems(ui.Center).Label(m.label)
				fg := p.MutedForeground
				switch {
				case on:
					b.Background(p.Background).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
					fg = p.Foreground
				case b.Hovered():
					fg = p.Foreground
				}
				b.Children(func() {
					ui.Icon(c, m.icon).Size(12, 12).TextColor(fg)
					ui.Text(c, m.label).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(fg).MaxLines(1)
				})
				if b.Clicked() && !on {
					a.setSidebarMode(m.value)
				}
			}
		})
	})
}

// ---- model selector ----

func (a *App) modelMenu(c *ui.Context, p *theme.Palette, anchor ui.Element, cur string) {
	open := a.modelMenuOpen
	shown := a.modelPres.shown(open)
	if !shown {
		return
	}
	ui.PopoverBase(c, anchor, &shown, func(panel ui.Element) {
		panel.Margin(4.3, 0, 0, 0)
		menuPanel(panel, p, 260).Padding(0).Clip()
		// align=start; PopoverBase flips it above the anchor where there is
		// no room below, Radix's data-side=top: it then slides in from the
		// bottom, scaled about its bottom-left corner.
		_, wh := c.Size()
		ab := anchor.Bounds()
		if h := panel.Bounds().H; h > 0 {
			a.modelMenuH = h
		}
		h := a.modelMenuH
		if h == 0 {
			h = 32.5 + 320
		}
		if ab.Y+ab.H+4.3+h > wh {
			a.modelPres.radix(panel, open, 0, slide, 0, 1)
		} else {
			a.modelPres.radix(panel, open, 0, -slide, 0, 0)
		}
		panel.Children(func() {
			ui.Row(c).Height(32.5).Padding(0, 9.75).Gap(6.5).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
				ui.Icon(c, luSearch).Size(13, 13).TextColor(p.MutedForeground)
				ui.TextInputBase(c, &a.modelFilter).PlainSelection().TextColor(p.Foreground).AutoFocus().Placeholder("Search models...").Grow(1).
					Padding(0).Background(ui.Transparent).BorderWidth(0).FontSize(textSm).LineHeight(lhSm)
			})
			q := strings.ToLower(strings.TrimSpace(a.modelFilter))
			groups := map[string][]api.Model{}
			var order []string
			for _, m := range a.models {
				if q != "" && !strings.Contains(strings.ToLower(m.DisplayName()+" "+m.ID+" "+m.ProviderName), q) {
					continue
				}
				g := m.ProviderName
				if g == "" {
					g = m.ProviderID
				}
				if _, ok := groups[g]; !ok {
					order = append(order, g)
				}
				groups[g] = append(groups[g], m)
			}
			sort.Strings(order)
			ui.Scroll(c).MaxHeight(320).Padding(4.3).Children(func() {
				if len(order) == 0 {
					ui.Text(c, "No models found").FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground).Padding(13, 6.5)
					return
				}
				for _, g := range order {
					ui.Text(c, g).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.MutedForeground).Padding(4.3, 6.5)
					for _, m := range groups[g] {
						key := m.Key()
						b := ui.ButtonBase(c).Height(26).Radius(radiusSm).Padding(0, 6.5).Gap(6.5).AlignItems(ui.Center).Label(m.DisplayName())
						if b.Hovered() {
							b.Background(p.Muted)
						}
						b.Children(func() {
							ui.Text(c, m.DisplayName()).Grow(1).TextAlign(ui.Start).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(1).Ellipsis("…")
							if key == cur {
								ui.Icon(c, luCheck).Size(13, 13).TextColor(p.Foreground)
							}
						})
						if b.Clicked() && open {
							a.setThreadModel(a.current, key)
							a.modelMenuOpen = false
						}
					}
				}
			})
		})
	})
	if open && !shown {
		a.modelMenuOpen = false
	}
}

// ---- right tool rail ----

// toolRail is the floating right-edge rail of thread tools.
func (a *App) toolRail(c *ui.Context, p *theme.Palette) {
	a.artRail(c, p)
}

// ---- toasts ----

// toastCards shows the ToolModelReminder card (home, tool model unset,
// not dismissed) and the transient toast.
func (a *App) toastCards(c *ui.Context, p *theme.Palette) {
	if !a.toolModelDismissLoaded {
		// A dismissal holds across launches: the card is a hint, not a
		// chore to clear every morning.
		a.toolModelDismissLoaded = true
		var d bool
		if artPrefGet(ux9ReminderKey, &d) && d {
			a.toolModelDismissed = true
		}
	}
	// On the home screen only, once a model is connected: there its top
	// right is empty, where in a thread it would cover the newest message.
	if a.cvRoute() == "" && !a.cv.provNone && a.toolModelKnown && a.toolModel == "" && !a.toolModelDismissed && a.backendErr == "" {
		a.toolModelReminder(c, p)
	} else {
		a.reminderIn = false
	}
	a.toaster(c, p)
	a.qhHint(c, p) // ux14_quithold.go
}

func (a *App) toolModelReminder(c *ui.Context, p *theme.Palette) {
	card := ui.Row(c.Key("tool-model-reminder"))
	// Fades in from just above, ease-out: it sits top-right under the
	// header, where it never covers the composer's send button.
	if !a.reminderIn {
		a.reminderIn = true
		card.Jump(presenceKey{}, 0)
	}
	if v := card.AnimateWith(presenceKey{}, 1, 250*time.Millisecond, ui.CubicBezier(.23, 1, .32, 1)); v < 1 {
		card.Opacity(v).Translate(0, -slide*(1-v))
	}
	card.Absolute().Right(13).Top(ux9ReminderTop).Width(312).Padding(13).Gap(9.75).AlignItems(ui.Start).
		Radius(radiusXl).Background(p.Card.Alpha(0.95)).Border(1, p.Primary.Alpha(0.2)). // border-primary/20, no shadow
		BackdropBlur(12).
		Children(func() {
			ui.Box(c).Size(26, 26).Radius(13).Shrink(0).Background(p.Primary.Alpha(0.1)).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, luCircleAlert).Size(13, 13).TextColor(p.Primary)
			})
			ui.Column(c).Grow(1).Shrink(1).Children(func() {
				ui.Text(c, i18n.T("settings.toolModel.notConfigured", "Tool model not configured")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
				ui.Text(c, i18n.T("settings.toolModel.notConfiguredDesc", "Configure a tool model for better thread titles and memory management.")).
					FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Margin(3.25, 0, 0, 0)
				// variant outline: in dark its dark:bg-input/30 dark:border-input
				// (and foreground text) win over the className's primary tints.
				fg, edge, hover := p.Primary, p.Primary.Alpha(0.3), p.Primary.Alpha(0.1)
				b := ui.ButtonBase(c).Height(26).Padding(0, 9.75).Radius(radiusXl).
					AlignItems(ui.Center).Margin(9.75, 0, 0, 0).Label(i18n.T("settings.toolModel.configure", "Configure")).AlignSelf(ui.Start).
					Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
				if p.Dark {
					fg, edge, hover = p.Foreground, p.Input, p.Input.Alpha(0.5)
					b.Background(p.Input.Alpha(0.3))
				}
				b.Border(1, edge)
				polDenBtn(b, 26, false) // ui.density, size sm (cz)
				if b.Hovered() {
					b.Background(hover)
				}
				b.Children(func() {
					ui.Text(c, i18n.T("settings.toolModel.configure", "Configure")).FontSize(textSm).LineHeight(lhSm).FontWeight(500).TextColor(fg)
				})
				if b.Clicked() {
					a.showSettings("general", "settings-general-tool-model")
				}
			})
			if (ghostIcon{w: 19.5, h: 26, radius: radiusXl, icon: 13, fg: p.MutedForeground}).build(c, p, luX, "Dismiss").Clicked() {
				a.toolModelDismissed = true
				artPrefSet(ux9ReminderKey, true)
			}
		})
}

var _ = time.Second
