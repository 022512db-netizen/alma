package app

import (
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Tailwind v4's emerald.
var (
	plEmerald400 = ui.Hex("#00d492")
	plEmerald500 = ui.RGB(0, 188, 125)
	plEmerald600 = ui.RGB(0, 153, 102)
	plAmber400   = ui.Hex("#ffb900")
)

type plChevKey struct{}

func (a *App) settingsPlugins(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := pageState[plState](s, "plugins")
	T := g4T
	if !st.asked && a.client != nil {
		st.asked = true
		a.plLoad(st)
	}
	if !st.mkAsked {
		a.plLoadMarket(st)
	}
	if st.tab == "" {
		st.tab = "installed"
	}
	if pc := a.a2St().pendingPluginCategory; pc != "" {
		st.category = pc // the one-shot intent from the Providers page
		a.a2St().pendingPluginCategory = ""
	}
	if st.category == "" {
		st.category = "all"
	}
	if !st.loaded {
		ui.Row(c).Justify(ui.Center).AlignItems(ui.Center).Padding(39, 0).Children(func() {
			ic := ui.Icon(c, siLoaderCircle).Size(26, 26).TextColor(p.MutedForeground)
			g4Spin(ic, ic)
		})
		return
	}
	_, wh := c.Size()
	cats := plCategories(st)

	root := ui.Column(c).Height(wh - 145)
	// The custom Dialog's backdrop-blur-[3px] is g4Modal's shade (whole
	// window); the AlertDialog has no blur.
	root.Children(func() {
		// Tabs + actions
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(0, 13, 0, 0).Shrink(0).Children(func() {
			ui.Row(c).Padding(3.25).Radius(7.375).Background(p.Muted).AlignItems(ui.Center).Children(func() {
				n := ""
				if len(st.plugins) > 0 {
					n = strconv.Itoa(len(st.plugins))
				}
				if plTrigger(c.Key("pl-tab-installed"), p, siPLPackage, T("settings.plugins.installed", "Installed"), n, st.tab == "installed") {
					st.tab = "installed"
				}
				if plTrigger(c.Key("pl-tab-market"), p, siPLStore, T("settings.plugins.marketplace", "Marketplace"), "", st.tab == "marketplace") {
					st.tab = "marketplace"
				}
			})
			ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
				if len(st.updates) > 0 {
					busy := len(st.updating) > 0
					ic := siPLCircleArrowUp
					if busy {
						ic = siLoaderCircle
					}
					if g4Btn(c.Key("pl-upall"), p, g4B{v: g4Outline, sm: true, icon: ic, iconSize: 14, gap: 8.125, spin: busy,
						label: T("settings.plugins.updateAll", "Update All") + " (" + strconv.Itoa(len(st.updates)) + ")", disabled: busy}).Clicked() {
						a.plUpdateAll(st)
					}
				}
				if g4Btn(c.Key("pl-install"), p, g4B{v: g4Primary, sm: true, icon: siPLPlus, iconSize: 14, gap: 8.125,
					label: T("settings.plugins.install", "Install")}).Clicked() {
					a.plOpenInstall(st)
				}
				if g4Btn(c.Key("pl-refresh"), p, g4B{v: g4Outline, sm: true, icon: siPLRefreshCw, iconSize: 14, gap: 8.125, spin: st.refreshing,
					label: T("settings.plugins.refresh", "Refresh"), disabled: st.refreshing}).Clicked() {
					a.plRefresh(st)
				}
				if g4Btn(c.Key("pl-folder"), p, g4B{v: g4Outline, sm: true, icon: siSKFolderOpen, iconSize: 14, gap: 8.125,
					label: T("settings.plugins.openFolder", "Open Folder"), disabled: st.path == ""}).Clicked() {
					openExternal("file://" + st.path)
				}
			})
		})

		// Category chips
		if len(cats) > 1 {
			ui.Row(c).Wrap().Gap(4.875).AlignItems(ui.Center).Margin(9.75, 0, 0, 0).Shrink(0).Children(func() {
				for _, cat := range cats {
					if plChip(c.Key("pl-cat-"+cat), p, plCategoryLabel(cat), st.category == cat) {
						st.category = cat
					}
				}
			})
		}

		if st.category == "provider" {
			a.plProviderHint(c, p)
		}

		ui.Column(c).Grow(1).MinHeight(0).Margin(13, 0, 0, 0).Children(func() {
			if st.tab == "installed" {
				a.plInstalledTab(c, p, st)
			} else {
				a.plMarketTab(c, p, st)
			}
		})
	})

	a.plDialogs(c, p, st)
}

// plTrigger is TabsTrigger: h-[calc(100%-1px)] px-2 py-1 text-sm
// font-medium, the active one on bg-background with shadow-sm.
func plTrigger(c *ui.Context, p *theme.Palette, icon *ui.SVG, label, count string, active bool) bool {
	b := ui.ButtonBase(c).Padding(4.875, 9.75).Radius(4.125).Gap(3.25).AlignItems(ui.Center).Label(label)
	fg := p.MutedForeground
	if active {
		fg = p.Foreground
		if p.Dark {
			b.Background(p.Background) // dn: tabs.tsx is bg-background in dark too
		} else {
			b.Background(p.Background)
		}
		b.Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 1, 2, -1, ui.RGBA(0, 0, 0, 0.1))
	} else if b.Hovered() {
		fg = p.Foreground
	}
	b.Transition(colorFade(hoverDuration))
	fg = fadeColor(b, g4BtnFgKey{}, fg, hoverDuration)
	b.Children(func() {
		ui.Icon(c, icon).Size(14, 14).TextColor(fg)
		g4Text(c, label, textSm, 16.25, 500, fg).MaxLines(1)
		if count != "" {
			g4Badge(c, p, g4BadgeSecondary, count, nil).Margin(0, 0, 0, 3.25)
		}
	})
	return b.Clicked()
}

// plChip is a category filter pill.
func plChip(c *ui.Context, p *theme.Palette, label string, active bool) bool {
	b := ui.ButtonBase(c).Padding(3.25, 9.75).Radius(999).Border(1, p.Border).AlignItems(ui.Center).Label(label)
	fg := p.MutedForeground
	switch {
	case active:
		b.BorderColor(p.Primary).Background(p.Primary.Alpha(0.1))
		fg = p.Primary
	case b.Hovered():
		b.Background(p.Muted)
		fg = p.Foreground
	}
	b.Transition(colorFade(hoverDuration))
	fg = fadeColor(b, g4BtnFgKey{}, fg, hoverDuration)
	b.Children(func() { g4Text(c, label, textXs, 13, 500, fg).MaxLines(1) })
	return b.Clicked()
}

// plProviderHint is the Provider-category setup hint with its link to
// the Providers page.
func (a *App) plProviderHint(c *ui.Context, p *theme.Palette) {
	T := g4T
	tmpl := T("settings.plugins.providerSetupHint", "After installing a Provider plugin, head to the {link} to finish setting it up.")
	link := T("settings.plugins.providersPageLink", "Providers page")
	ui.Row(c).Margin(9.75, 0, 0, 0).Padding(9.75).Radius(swCardRadius).Border(1, p.Primary.Alpha(0.3)).
		Background(p.Primary.Alpha(0.1)).Gap(6.5).AlignItems(ui.Start).Shrink(0).Children(func() {
		ui.Icon(c, siPLInfo).Size(13, 13).TextColor(p.Primary).Margin(1.625, 0, 0, 0).Shrink(0)
		idx := strings.Index(tmpl, "{link}")
		if idx < 0 {
			g4Sm(c, tmpl, p.Foreground)
			return
		}
		ui.RichText(c).FontSize(textSm).LineHeight(16.25 / textSm).TextColor(p.Foreground).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, tmpl[:idx])
			t := ui.Text(c.Key("pl-prov-link"), link).FontWeight(500).TextColor(p.Primary)
			if t.Hovered() {
				t.Underline()
			}
			if t.Clicked() {
				a.a2GoTab("providers")
			}
			ui.Text(c, tmpl[idx+len("{link}"):])
		})
	})
}

func (a *App) plInstalledTab(c *ui.Context, p *theme.Palette, st *plState) {
	T := g4T
	if len(st.plugins) == 0 {
		ui.Column(c).AlignItems(ui.Center).Padding(39, 0).Children(func() {
			ui.Icon(c, siPLPuzzle).Size(48, 48).TextColor(p.MutedForeground).Opacity(0.5).Margin(0, 0, 13, 0)
			g4Text(c, T("settings.plugins.noPluginsHint", "No plugins installed yet"), 13, dnLH(13), 0, p.MutedForeground).Margin(0, 0, 6.5, 0)
			g4Xs(c, T("settings.plugins.browseMarketplace", "Browse the marketplace to find plugins"), p.MutedForeground).Margin(0, 0, 13, 0)
			if g4Btn(c.Key("pl-browse"), p, g4B{v: g4Outline, icon: siPLStore, iconSize: 14, px: 8.45, gap: 9.75,
				label: T("settings.plugins.browseMarketplaceBtn", "Browse Marketplace")}).Clicked() {
				st.tab = "marketplace"
			}
		})
		return
	}
	type grp struct {
		src, key, fb string
		icon         *ui.SVG
	}
	groups := []grp{
		{"global", "settings.plugins.globalPlugins", "Global Plugins", siPLGlobe},
		{"local", "settings.plugins.localPlugins", "Local Plugins", siPLFolder},
		{"npm", "settings.plugins.npmPlugins", "NPM Plugins", siPLPackage},
		{"marketplace", "settings.plugins.marketplacePlugins", "Marketplace Plugins", siPLStore},
	}
	byGroup := map[string][]api.PLPlugin{}
	total := 0
	for _, pl := range st.plugins {
		if plMatchInstalled(st.category, pl) {
			byGroup[pl.Source] = append(byGroup[pl.Source], pl)
			total++
		}
	}
	if total == 0 {
		ui.Column(c).AlignItems(ui.Center).Padding(39, 0).Children(func() {
			ui.Icon(c, siPLPuzzle).Size(48, 48).TextColor(p.MutedForeground).Opacity(0.5).Margin(0, 0, 13, 0)
			g4Text(c, T("settings.plugins.noPluginsInCategory", "No plugins in this category"), 13, dnLH(13), 0, p.MutedForeground)
		})
		return
	}
	ui.Scroll(c.Key("pl-list")).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Gap(19.5).Padding(0, 13, 0, 0).Children(func() {
			for _, g := range groups {
				list := byGroup[g.src]
				if len(list) == 0 {
					continue
				}
				ui.Column(c.Key("pl-grp-" + g.src)).Gap(6.5).Children(func() {
					ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, g.icon).Size(14, 14).TextColor(p.MutedForeground)
						g4Text(c, T(g.key, g.fb), textSm, 16.25, 500, p.MutedForeground)
						g4Badge(c, p, g4BadgeSecondary, strconv.Itoa(len(list)), nil)
					})
					for _, pl := range list {
						a.plCard(c.Key(pl.ID), p, st, pl)
					}
				})
			}
		})
	})
}

var plSourceIcons = map[string]*ui.SVG{
	"global": siPLGlobe, "local": siPLFolder, "npm": siPLPackage, "marketplace": siPLStore,
}

// plBadgeTint is a Badge variant=outline recoloured: text, border and
// background tints.
func plBadgeTint(c *ui.Context, fg, border, bg ui.Color, s string, icon *ui.SVG) ui.Element {
	b := ui.Row(c).Padding(1.625, 8.125).Radius(999).AlignItems(ui.Center).Gap(3.25).Shrink(0).Border(1, border).Background(bg)
	return b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(8.125, 8.125).TextColor(fg)
		}
		g4Text(c, s, textXs, 13, 600, fg).MaxLines(1)
	})
}

func plEmerald(p *theme.Palette) ui.Color {
	if p.Dark {
		return plEmerald400
	}
	return plEmerald600
}

// plCardHead is the CardHeader both cards share: the title row of
// badges, the line-clamp-2 description and the "by" row on the left,
// right on the right.
func plCardHead(c *ui.Context, p *theme.Palette, name string, badges, byRow, right func()) {
	ui.Row(c).AlignItems(ui.Start).Justify(ui.SpaceBetween).Padding(0, 13).Margin(0, 0, 4.875, 0).Children(func() {
		ui.Column(c).Gap(3.25).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(6.5).AlignItems(ui.Center).MinWidth(0).Children(func() {
				g4Text(c, name, textSm, 16.25, 600, p.Foreground).MaxLines(1).Ellipsis("…").Shrink(1).MinWidth(0)
				badges()
			})
			byRow()
		})
		ui.Row(c).Gap(6.5).AlignItems(ui.Center).Margin(0, 0, 0, 6.5).Shrink(0).Children(right)
	})
}

// plGhostXs is the h-6 px-2 text-xs muted ghost button of the card rows.
func plGhostXs(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, fg ui.Color, spin, disabled bool) ui.Element {
	if fg == (ui.Color{}) {
		fg = p.MutedForeground
	}
	return g4Btn(c, p, g4B{v: g4Ghost, sm: true, icon: icon, gap: 8.125, fs: textXs, fg: fg, label: label, spin: spin, disabled: disabled})
}

// plCard is renderPluginCard.
func (a *App) plCard(c *ui.Context, p *theme.Palette, st *plState, pl api.PLPlugin) {
	T := g4T
	open := st.expanded == pl.ID
	hasErr := pl.Status == "error"
	granted := 0
	for _, r := range pl.Permissions {
		if r.Status == "granted" {
			granted++
		}
	}
	totalPerms := len(pl.Manifest.Permissions)
	up := plUpdateFor(st, pl.ID)
	types := []string(pl.Type)
	card := sCard(c, p, func() {
		plCardHead(c, p, pl.Name, func() {
			g4Badge(c, p, g4BadgeOutline, "v"+pl.Version, nil)
			if up != nil {
				g4Badge(c, p, g4BadgeDefault, "v"+up.LatestVersion, siPLCircleArrowUp)
			}
			for _, t := range types {
				g4Badge(c, p, g4BadgeSecondary, t, nil)
			}
			if hasErr {
				g4Badge(c, p, g4BadgeDestructive, "Error", siPLTriangleAlert)
			}
		}, func() {
			g4Xs(c, pl.Description, p.MutedForeground).MaxLines(2).Ellipsis("…")
			ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
				g4Xs(c, "by "+pl.Author.Name, p.MutedForeground)
				if totalPerms > 0 {
					g4Xs(c, "•", p.MutedForeground)
					ui.Row(c).Gap(3.25).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, siPLShield).Size(10, 10).TextColor(p.MutedForeground)
						g4Xs(c, strconv.Itoa(granted)+"/"+strconv.Itoa(totalPerms)+" permissions", p.MutedForeground)
					})
				}
			})
		}, func() {
			if st.toggling[pl.ID] {
				ic := ui.Icon(c, siLoaderCircle).Size(16, 16).TextColor(p.MutedForeground)
				g4Spin(ic, ic)
				return
			}
			if sSwitch(c.Key("pl-sw"), p, pl.Name, pl.Enabled) {
				a.plToggle(st, pl.ID, !pl.Enabled)
			}
		})
		ui.Column(c).Padding(0, 13).Children(func() {
			if hasErr && pl.Error != "" {
				ui.Box(c).Margin(0, 0, 6.5, 0).Padding(6.5).Radius(3.25).Background(p.Destructive.Alpha(0.1)).
					Border(1, p.Destructive.Alpha(0.2)).Children(func() {
					ui.RichText(c, ui.Span{Text: "Error: ", Size: textXs, Weight: 500, Color: p.Destructive},
						ui.Span{Text: pl.Error, Size: textXs, Color: p.Destructive}).FontSize(textXs).LineHeight(13 / textXs).TextColor(p.Destructive)
				})
			}
			ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Row(c).Gap(3.25).AlignItems(ui.Center).Shrink(0).Children(func() {
					b := ui.ButtonBase(c.Key("pl-view")).Height(19.5).Padding(0, 8.125).Radius(swCardRadius).AlignItems(ui.Center).
						Label(T("settings.plugins.viewDetails", "View Details")).Shrink(0)
					if b.Hovered() || open {
						b.Background(p.Muted.Alpha(0.5))
					}
					b.Transition(colorFade(hoverDuration))
					rot := float32(0)
					if open {
						rot = 180
					}
					rot = fadeValue(b, plChevKey{}, rot, hoverDuration)
					b.Children(func() {
						ui.Icon(c, siPLChevronDown).Size(13, 13).TextColor(p.MutedForeground).Rotate(rot).Margin(0, 8.125, 0, 0)
						g4Text(c, T("settings.plugins.viewDetails", "View Details"), textXs, 13, 500, p.MutedForeground)
					})
					if b.Clicked() {
						if open {
							st.expanded = ""
						} else {
							st.expanded = pl.ID
						}
					}
					if pl.Manifest.Contributes != nil && pl.Manifest.Contributes.Configuration != nil {
						if plGhostXs(c.Key("pl-cfg"), p, siPLSettings2, T("settings.plugins.configuration", "Configuration"), ui.Color{}, false, false).Clicked() {
							a.plOpenConfig(st, pl)
						}
					}
				})
				ui.Row(c).Gap(3.25).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
					if ic := plSourceIcons[pl.Source]; ic != nil {
						ui.Icon(c, ic).Size(12, 12).TextColor(p.MutedForeground).Shrink(0)
					}
					g4PathChip(c, p, pl.SourcePath, 240)
					if up != nil {
						busy := st.updating[pl.ID]
						ic := siPLCircleArrowUp
						if busy {
							ic = siLoaderCircle
						}
						if plGhostXs(c.Key("pl-up"), p, ic, T("settings.plugins.update", "Update"), p.Primary, busy, busy).Clicked() {
							a.plUpdate(st, pl.ID, nil)
						}
					}
					if pl.Source == "global" || pl.Source == "marketplace" {
						d := ui.ButtonBase(c.Key("pl-trash")).Size(22.75, 22.75).Radius(swCardRadius).Center().Label(T("common.uninstall", "Uninstall")).Shrink(0)
						fg := p.MutedForeground
						if d.Hovered() {
							fg = g4Red500
							d.Background(p.Muted.Alpha(0.5))
						}
						d.Transition(colorFade(hoverDuration))
						d.Children(func() { ui.Icon(c, siPLTrash2).Size(13, 13).TextColor(fadeColor(d, g4BtnFgKey{}, fg, hoverDuration)) })
						if d.Clicked() {
							st.delP = pl
							st.del.open = true
						}
					}
				})
			})
			if open {
				a.plDetails(c, p, st, pl)
			}
		})
	}).Gap(6.5)
	if hasErr {
		card.BorderColor(p.Destructive.Alpha(0.5))
	}
}

// plDetails is the CollapsibleContent: permissions and the mono facts.
func (a *App) plDetails(c *ui.Context, p *theme.Palette, st *plState, pl api.PLPlugin) {
	T := g4T
	ui.Column(c).Margin(6.5, 0, 0, 0).Padding(0, 0, 0, 9.75).Gap(9.75).Children(func() {
		if len(pl.Manifest.Permissions) > 0 {
			ui.Column(c).Gap(3.25).Children(func() {
				ui.Row(c).Gap(3.25).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, siPLShield).Size(12, 12).TextColor(p.Foreground)
					g4Text(c, T("settings.plugins.permissions", "Permissions"), textXs, 13, 500, p.Foreground)
				})
				g4Xs(c, T("settings.plugins.permissionsHint", "Click to grant or revoke permissions"), p.MutedForeground)
				ui.Row(c).Wrap().Gap(3.25).Children(func() {
					for _, perm := range pl.Manifest.Permissions {
						isGranted := false
						for _, r := range pl.Permissions {
							if r.Permission == perm && r.Status == "granted" {
								isGranted = true
							}
						}
						busy := st.permBusy[pl.ID+":"+perm]
						b := ui.ButtonBase(c.Key("pl-perm-"+perm)).Padding(1.625, 8.125).Radius(999).AlignItems(ui.Center).Gap(3.25).
							Label(perm).Border(1, p.Border)
						fg := p.Foreground
						if isGranted {
							fg = plEmerald(p)
							bg := plEmerald500.Alpha(0.1)
							if b.Hovered() {
								bg = plEmerald500.Alpha(0.2)
							}
							b.Background(bg).BorderColor(plEmerald500.Alpha(0.5))
						} else {
							b.BorderStyle(ui.BorderDashed)
							if b.Hovered() {
								b.Background(p.Muted)
							}
						}
						if busy {
							b.Opacity(0.5)
						}
						b.Transition(colorFade(hoverDuration))
						b.Children(func() {
							switch {
							case busy:
								ic := ui.Icon(c, siLoaderCircle).Size(8.125, 8.125).TextColor(fg)
								g4Spin(b, ic)
							case isGranted:
								ui.Icon(c, siPLCheck).Size(10, 10).TextColor(fg)
							}
							g4Text(c, perm, textXs, 13, 600, fg).MaxLines(1)
						})
						if b.Clicked() && !busy {
							a.plTogglePerm(st, pl.ID, perm, isGranted)
						}
					}
				})
			})
		}
		ui.Column(c).Padding(6.5).Radius(3.25).Background(p.Muted.Alpha(0.5)).Children(func() {
			line := func(k, v string) {
				ui.RichText(c, ui.Span{Text: k, Font: theme.FontMono, Size: textXs, Color: p.MutedForeground},
					ui.Span{Text: " " + v, Font: theme.FontMono, Size: textXs, Color: p.Foreground}).
					Font(theme.FontMono).FontSize(textXs).LineHeight(13 / textXs).TextColor(p.Foreground)
			}
			line("ID:", pl.ID)
			line("Main:", pl.Manifest.Main)
			line("Engine:", "alma "+pl.Manifest.Engines.Alma)
			if hp := pl.Manifest.Homepage; hp != "" {
				ui.Row(c).Height(13).AlignItems(ui.Center).Children(func() {
					g4Text(c, "Homepage:", textXs, 13, 0, p.MutedForeground).Font(theme.FontMono).Margin(0, 5.85, 0, 0)
					b := ui.ButtonBase(c.Key("pl-home")).Label(hp).Height(13).Shrink(1).MinWidth(0)
					b.Children(func() {
						t := g4Text(c, hp, textXs, 13, 0, p.Primary).Font(theme.FontMono).MaxLines(1).Ellipsis("…")
						if b.Hovered() {
							t.Underline()
						}
					})
					if b.Clicked() {
						openExternal(hp)
					}
				})
			}
		})
	})
}

func (a *App) plMarketTab(c *ui.Context, p *theme.Palette, st *plState) {
	T := g4T
	if st.mkInstErr != "" {
		ui.Row(c).Margin(0, 0, 13, 0).Padding(9.75).Radius(6.125).Background(p.Destructive.Alpha(0.1)).
			Border(1, p.Destructive.Alpha(0.2)).Gap(6.5).AlignItems(ui.Start).Shrink(0).Children(func() {
			ui.Icon(c, siPLTriangleAlert).Size(16, 16).TextColor(p.Destructive).Margin(1.625, 0, 0, 0).Shrink(0)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Start).Children(func() {
				g4Sm(c, st.mkInstErr, p.Destructive)
				b := ui.ButtonBase(c.Key("pl-dismiss")).Label("Dismiss")
				b.Children(func() {
					t := g4Text(c, "Dismiss", textSm, 16.25, 500, p.Destructive)
					if b.Hovered() {
						t.Underline()
					}
				})
				if b.Clicked() {
					st.mkInstErr = ""
				}
			})
		})
	}
	ui.Box(c).Margin(0, 0, 13, 0).Shrink(0).Children(func() {
		g4Input(c.Key("pl-search"), p, &st.search, T("settings.plugins.searchPlugins", "Search plugins...")).Padding(3.25, 9.75, 3.25, 29.25)
		ui.Icon(c, siPLSearch).Size(16, 16).TextColor(p.MutedForeground).Absolute().Left(9.75).Top((swControlH - 16) / 2)
	})
	switch {
	case st.mkLoading && len(st.market) == 0:
		ui.Row(c).Justify(ui.Center).AlignItems(ui.Center).Padding(39, 0).Children(func() {
			ic := ui.Icon(c, siLoaderCircle).Size(26, 26).TextColor(p.MutedForeground)
			g4Spin(ic, ic)
		})
		return
	case st.mkErr != "": // an SWR error replaces the list
		ui.Column(c).AlignItems(ui.Center).Padding(39, 0).Children(func() {
			ui.Icon(c, siPLTriangleAlert).Size(48, 48).TextColor(p.MutedForeground).Opacity(0.5).Margin(0, 0, 13, 0)
			g4Text(c, T("settings.plugins.marketplaceError", "Failed to load marketplace"), 13, dnLH(13), 0, p.MutedForeground).Margin(0, 0, 6.5, 0)
			if g4Btn(c.Key("pl-retry"), p, g4B{v: g4Outline, icon: siPLRefreshCw, iconSize: 14, px: 8.45, gap: 9.75,
				label: T("settings.plugins.retry", "Retry")}).Clicked() {
				a.plLoadMarket(st)
			}
		})
		return
	}
	var list []api.PLMarket
	for _, m := range st.market {
		if plMatchMarket(st.category, st.search, m) {
			list = append(list, m)
		}
	}
	if len(list) == 0 {
		ui.Column(c).AlignItems(ui.Center).Padding(39, 0).Children(func() {
			ui.Icon(c, siPLPackage).Size(48, 48).TextColor(p.MutedForeground).Opacity(0.5).Margin(0, 0, 13, 0)
			g4Text(c, T("settings.plugins.noPluginsFound", "No plugins found"), 13, dnLH(13), 0, p.MutedForeground)
		})
		return
	}
	rank := func(m api.PLMarket) int {
		r := 0
		if plInstalled(st, m.ID) {
			r += 2
		}
		if m.Featured {
			r++
		}
		return r
	}
	sort.SliceStable(list, func(i, j int) bool {
		ii, ij := plInstalled(st, list[i].ID), plInstalled(st, list[j].ID)
		if ii != ij {
			return ii
		}
		return rank(list[i]) > rank(list[j])
	})
	ui.Scroll(c.Key("pl-mlist")).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Gap(9.75).Padding(0, 13, 0, 0).Children(func() {
			for _, m := range list {
				a.plMarketCard(c.Key("m-"+m.ID), p, st, m)
			}
		})
	})
}

// plMarketCard is renderMarketplacePluginCard.
func (a *App) plMarketCard(c *ui.Context, p *theme.Palette, st *plState, m api.PLMarket) {
	installed := plInstalled(st, m.ID)
	busy := st.installing[m.ID]
	sCard(c, p, func() {
		plCardHead(c, p, m.Name, func() {
			g4Badge(c, p, g4BadgeOutline, "v"+m.Version, nil)
			for _, t := range m.Type {
				g4Badge(c, p, g4BadgeSecondary, t, nil)
			}
			if m.Featured {
				fg := g4Amber600
				if p.Dark {
					fg = plAmber400
				}
				plBadgeTint(c, fg, g4Amber500.Alpha(0.5), g4Amber500.Alpha(0.1), "Featured", siPLStarFill)
			}
		}, func() {
			g4Xs(c, m.Description, p.MutedForeground).MaxLines(2).Ellipsis("…")
			ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
				g4Xs(c, "by "+m.Author.Name, p.MutedForeground)
				if len(m.Tags) > 0 {
					g4Xs(c, "•", p.MutedForeground)
					ui.Row(c).Wrap().Gap(3.25).AlignItems(ui.Center).Children(func() {
						for i, t := range m.Tags {
							if i == 3 {
								break
							}
							g4Xs(c, "#"+t, p.MutedForeground)
						}
					})
				}
			})
		}, func() {
			if installed {
				plBadgeTint(c, plEmerald(p), plEmerald500.Alpha(0.5), plEmerald500.Alpha(0.1), "Installed", siPLCheck)
				return
			}
			ic := siPLDownload
			if busy {
				ic = siLoaderCircle
			}
			if g4Btn(c.Key("pl-minst"), p, g4B{v: g4Primary, sm: true, icon: ic, iconSize: 14, gap: 8.125, spin: busy,
				label: "Install", disabled: busy}).Clicked() {
				a.plInstallMarket(st, m)
			}
		})
		ui.Row(c).Gap(6.5).AlignItems(ui.Center).Padding(6.5, 13, 0, 13).Children(func() {
			if plGhostXs(c.Key("pl-src"), p, siPLExternalLink, "View Source", ui.Color{}, false, false).Clicked() {
				openExternal(m.Repository + "/tree/main/" + m.Path)
			}
			if m.Homepage != "" {
				if plGhostXs(c.Key("pl-hp"), p, siPLGlobe, "Homepage", ui.Color{}, false, false).Clicked() {
					openExternal(m.Homepage)
				}
			}
		})
	}).Gap(6.5)
}
