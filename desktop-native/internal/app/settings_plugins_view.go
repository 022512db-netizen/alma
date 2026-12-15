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
	plEmerald400 = ui.Hex("#8dbba3")
	plEmerald500 = ui.RGB(0, 188, 125)
	plEmerald600 = ui.RGB(0, 153, 102)
	plAmber400   = ui.Hex("#d3bb93")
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
		sgSpinner(c, p, 26)
		return
	}
	_, wh := c.Size()
	cats := plCategories(st)

	// The page fills the window (its list scrolls in place), its pieces
	// sgCardGap apart on the page column. The custom Dialog's
	// backdrop-blur-[3px] is g4Modal's shade (whole window); the
	// AlertDialog has no blur.
	sgStack(c, func() {
		// Tabs + actions; the actions wrap under the tabs in a narrow window.
		sgToolbar(c, func() {
			sgTabs(c, p).Shrink(0).Children(func() {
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
			ui.Row(c).Wrap().Gap(sgInlineX).AlignItems(ui.Center).Justify(ui.End).Grow(1).Shrink(1).MinWidth(0).Children(func() {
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
				if g4Btn(c.Key("pl-create-ai"), p, g4B{v: g4Outline, sm: true, icon: siSKSparkles, iconSize: 14, gap: 8.125,
					label: T("settings.plugins.createWithAI", "Create with AI")}).Clicked() {
					a.plCreateWithAI()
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
		}).Justify(ui.SpaceBetween).Shrink(0)

		// Category chips
		if len(cats) > 1 {
			sgToolbar(c, func() {
				for _, cat := range cats {
					if plChip(c.Key("pl-cat-"+cat), p, plCategoryLabel(cat), st.category == cat) {
						st.category = cat
					}
				}
			}).Wrap().Gap(sgChipGap).Shrink(0)
		}

		if st.category == "provider" {
			a.plProviderHint(c, p)
		}

		if st.tab == "installed" {
			a.plInstalledTab(c, p, st)
		} else {
			a.plMarketTab(c, p, st)
		}
	}).Height(wh - 145)

	a.plDialogs(c, p, st)
}

// plTrigger is TabsTrigger: h-[calc(100%-1px)] px-2 py-1 text-sm
// font-medium, the active one on bg-background with shadow-sm.
func plTrigger(c *ui.Context, p *theme.Palette, icon *ui.SVG, label, count string, active bool) bool {
	b := ui.ButtonBase(c).Padding(sgTabPadY, sgTabPadX).Radius(sgTabRadius).Gap(sgChipIconX).AlignItems(ui.Center).Label(label)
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
			g4Badge(c, p, g4BadgeSecondary, count, nil).Margin(0, 0, 0, sgChipIconX)
		}
	})
	return b.Clicked()
}

// plChip is a category filter pill.
func plChip(c *ui.Context, p *theme.Palette, label string, active bool) bool {
	b := ui.ButtonBase(c).Padding(sgCodePadY, sgTabPadX).Radius(999).Border(sgRule, p.Border).AlignItems(ui.Center).Label(label)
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
	// A notice on the page column: a block as wide as the cards.
	sgBlock(c, func() {
		a.plProviderNote(c, p, tmpl, link)
	}).Shrink(0)
}

// plProviderNote is the hint's box.
func (a *App) plProviderNote(c *ui.Context, p *theme.Palette, tmpl, link string) {
	sgNote(c, p.Primary.Alpha(0.3), p.Primary.Alpha(0.1)).Radius(sgRadius).Children(func() {
		ui.Icon(c, siPLInfo).Size(13, 13).TextColor(p.Primary).Margin(sgNoteIconY, 0, 0, 0).Shrink(0)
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
		sgEmpty(c, func() {
			sgEmptyIcon(c, p, siPLPuzzle, 48)
			g4Text(c, T("settings.plugins.noPluginsHint", "No plugins installed yet"), 13, dnLH(13), 0, p.MutedForeground).Margin(0, 0, sgEmptyTextY, 0)
			g4Xs(c, T("settings.plugins.browseMarketplace", "Browse the marketplace to find plugins"), p.MutedForeground).Margin(0, 0, sgEmptyIconY, 0)
			ui.Row(c).Wrap().Gap(sgInlineX).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				if g4Btn(c.Key("pl-empty-create-ai"), p, g4B{v: g4Primary, icon: siSKSparkles, iconSize: 14, px: 8.45, gap: 9.75,
					label: T("settings.plugins.createWithAI", "Create with AI")}).Clicked() {
					a.plCreateWithAI()
				}
				if g4Btn(c.Key("pl-browse"), p, g4B{v: g4Outline, icon: siPLStore, iconSize: 14, px: 8.45, gap: 9.75,
					label: T("settings.plugins.browseMarketplaceBtn", "Browse Marketplace")}).Clicked() {
					st.tab = "marketplace"
				}
			})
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
		sgEmpty(c, func() {
			sgEmptyIcon(c, p, siPLPuzzle, 48)
			g4Text(c, T("settings.plugins.noPluginsInCategory", "No plugins in this category"), 13, dnLH(13), 0, p.MutedForeground)
		})
		return
	}
	sgFillList(c, "pl-list", func() {
		sgStack(c, func() {
			for _, g := range groups {
				list := byGroup[g.src]
				if len(list) == 0 {
					continue
				}
				sgListGroup(c.Key("pl-grp-"+g.src), func() {
					ui.Icon(c, g.icon).Size(14, 14).TextColor(p.MutedForeground)
					g4Text(c, T(g.key, g.fb), textSm, 16.25, 500, p.MutedForeground)
					g4Badge(c, p, g4BadgeSecondary, strconv.Itoa(len(list)), nil)
				}, func() {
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
	b := ui.Row(c).Padding(sgChipPadY, sgChipPadX).Radius(999).AlignItems(ui.Center).Gap(sgChipIconX).Shrink(0).Border(1, border).Background(bg)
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
	sgCardHead(c, func() {
		ui.Row(c).Gap(sgBadgeX).AlignItems(ui.Center).MinWidth(0).Children(func() {
			g4Text(c, name, textSm, 16.25, 600, p.Foreground).MaxLines(1).Ellipsis("…").Shrink(1).MinWidth(0)
			badges()
		})
		byRow()
	}, right)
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
			ui.Row(c).Gap(sgBadgeX).AlignItems(ui.Center).Children(func() {
				g4Xs(c, "by "+pl.Author.Name, p.MutedForeground)
				if totalPerms > 0 {
					g4Xs(c, "•", p.MutedForeground)
					ui.Row(c).Gap(sgChipIconX).AlignItems(ui.Center).Children(func() {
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
		ui.Column(c).Gap(sgFieldY).Children(func() {
			if hasErr && pl.Error != "" {
				ui.Box(c).Padding(sgNotePad).Radius(sgNoteRadius).Background(p.Destructive.Alpha(0.1)).
					Border(sgRule, p.Destructive.Alpha(0.2)).Children(func() {
					ui.RichText(c, ui.Span{Text: "Error: ", Size: textXs, Weight: 500, Color: p.Destructive},
						ui.Span{Text: pl.Error, Size: textXs, Color: p.Destructive}).FontSize(textXs).LineHeight(13 / textXs).TextColor(p.Destructive)
				})
			}
			ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(sgInlineX).Children(func() {
				ui.Row(c).Gap(sgChipGap).AlignItems(ui.Center).Shrink(0).Children(func() {
					b := ui.ButtonBase(c.Key("pl-view")).Height(sgTinyBtn).Padding(0, sgTinyPad).Radius(sgCodeRadius).AlignItems(ui.Center).
						Label(T("settings.plugins.viewDetails", "View Details")).Shrink(0)
					if b.Hovered() || open {
						b.Background(rowHover(p))
					}
					b.Transition(colorFade(hoverDuration))
					rot := float32(0)
					if open {
						rot = 180
					}
					rot = fadeValue(b, plChevKey{}, rot, hoverDuration)
					b.Children(func() {
						ui.Icon(c, siPLChevronDown).Size(13, 13).TextColor(p.MutedForeground).Rotate(rot).Margin(0, sgTinyPad, 0, 0)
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
				ui.Row(c).Gap(sgChipGap).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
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
						d := ui.ButtonBase(c.Key("pl-trash")).Size(sgIconBtn, sgIconBtn).Radius(sgCodeRadius).Center().Label(T("common.uninstall", "Uninstall")).Shrink(0)
						fg := p.MutedForeground
						if d.Hovered() {
							fg = g4Red500
							d.Background(rowHover(p))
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
	})
	if hasErr {
		card.BorderColor(p.Destructive.Alpha(0.5))
	}
}

// plDetails is the CollapsibleContent: permissions and the mono facts.
func (a *App) plDetails(c *ui.Context, p *theme.Palette, st *plState, pl api.PLPlugin) {
	T := g4T
	ui.Column(c).Gap(sgNestPad).Children(func() {
		if len(pl.Manifest.Permissions) > 0 {
			ui.Column(c).Gap(sgChipGap).Children(func() {
				ui.Row(c).Gap(sgChipIconX).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, siPLShield).Size(12, 12).TextColor(p.Foreground)
					g4Text(c, T("settings.plugins.permissions", "Permissions"), textXs, 13, 500, p.Foreground)
				})
				g4Xs(c, T("settings.plugins.permissionsHint", "Click to grant or revoke permissions"), p.MutedForeground)
				ui.Row(c).Wrap().Gap(sgChipGap).Children(func() {
					for _, perm := range pl.Manifest.Permissions {
						isGranted := false
						for _, r := range pl.Permissions {
							if r.Permission == perm && r.Status == "granted" {
								isGranted = true
							}
						}
						busy := st.permBusy[pl.ID+":"+perm]
						b := ui.ButtonBase(c.Key("pl-perm-"+perm)).Padding(sgChipPadY, sgChipPadX).Radius(999).AlignItems(ui.Center).Gap(sgChipIconX).
							Label(perm).Border(sgRule, p.Border)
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
		ui.Column(c).Padding(sgNestPad).Radius(sgNestRadius).Background(p.Muted.Alpha(0.5)).Children(func() {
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
					g4Text(c, "Homepage:", textXs, 13, 0, p.MutedForeground).Font(theme.FontMono).Margin(0, sgIconX, 0, 0)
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
		sgBlock(c, func() {
			plInstErrNote(c, p, st)
		}).Shrink(0)
	}
	sgBlock(c, func() {
		g4Input(c.Key("pl-search"), p, &st.search, T("settings.plugins.searchPlugins", "Search plugins...")).
			Padding(sgInputPadY, sgInputPadX, sgInputPadY, sgInputIconPad)
		ui.Icon(c, siPLSearch).Size(16, 16).TextColor(p.MutedForeground).Absolute().Left(sgInputPadX).Top((swControlH - 16) / 2)
	}).Shrink(0)
	a.plMarketList(c, p, st)
}

// plInstErrNote is the failed-install notice over the marketplace.
func plInstErrNote(c *ui.Context, p *theme.Palette, st *plState) {
	sgNote(c, p.Destructive.Alpha(0.2), p.Destructive.Alpha(0.1)).Children(func() {
		ui.Icon(c, siPLTriangleAlert).Size(16, 16).TextColor(p.Destructive).Margin(sgNoteIconY, 0, 0, 0).Shrink(0)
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

// plMarketList is the marketplace's list under its search field.
func (a *App) plMarketList(c *ui.Context, p *theme.Palette, st *plState) {
	T := g4T
	switch {
	case st.mkLoading && len(st.market) == 0:
		sgSpinner(c, p, 26)
		return
	case st.mkErr != "": // an SWR error replaces the list
		sgEmpty(c, func() {
			sgEmptyIcon(c, p, siPLTriangleAlert, 48)
			g4Text(c, T("settings.plugins.marketplaceError", "Failed to load marketplace"), 13, dnLH(13), 0, p.MutedForeground).Margin(0, 0, sgEmptyTextY, 0)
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
		sgEmpty(c, func() {
			sgEmptyIcon(c, p, siPLPackage, 48)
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
	sgFillList(c, "pl-mlist", func() {
		ui.Column(c).Gap(sgListGap).Children(func() {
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
			ui.Row(c).Gap(sgBadgeX).AlignItems(ui.Center).Children(func() {
				g4Xs(c, "by "+m.Author.Name, p.MutedForeground)
				if len(m.Tags) > 0 {
					g4Xs(c, "•", p.MutedForeground)
					ui.Row(c).Wrap().Gap(sgChipGap).AlignItems(ui.Center).Children(func() {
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
		ui.Row(c).Gap(sgInlineX).AlignItems(ui.Center).Children(func() {
			if plGhostXs(c.Key("pl-src"), p, siPLExternalLink, "View Source", ui.Color{}, false, false).Clicked() {
				openExternal(m.Repository + "/tree/main/" + m.Path)
			}
			if m.Homepage != "" {
				if plGhostXs(c.Key("pl-hp"), p, siPLGlobe, "Homepage", ui.Color{}, false, false).Clicked() {
					openExternal(m.Homepage)
				}
			}
		})
	})
}
