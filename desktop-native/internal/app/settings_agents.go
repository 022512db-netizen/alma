package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// AgentsSettings.tsx: the crew overview and control ring, the roster,
// and the selected profile's editor with its routing preview. At the
// Settings window's width the xl/2xl two-column grids are stacked.

func init() {
	settingsPages["agents"] = (*App).settingsAgents
}

// agState is the Agents section's own state.
type agState struct {
	selected    string
	modelsAsked bool
	loading     bool
	models      []chModelOpt
	pick        chModelPick
	drafts      map[string]*agDraft
}

// agDraft keeps a text field's typed text while it has focus, since every
// commit is normalized (trimmed) as the TSX's controlled inputs are.
type agDraft struct {
	text    string
	focused bool
}

func (st *agState) draft(key, value string) *agDraft {
	if st.drafts == nil {
		st.drafts = map[string]*agDraft{}
	}
	d := st.drafts[key]
	if d == nil {
		d = &agDraft{}
		st.drafts[key] = d
	}
	if !d.focused {
		d.text = value
	}
	return d
}

const (
	agInherit       = "__agent_inherit_parent_model__"
	agEffortDefault = "__agent_provider_default_effort__"
)

var (
	agBlack10  = ui.RGBA(0, 0, 0, 0.1)
	agWhite55  = ui.RGBA(255, 255, 255, 0.55)
	agShadowSm = func(e ui.Element) ui.Element {
		return e.Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 1, 2, -1, ui.RGBA(0, 0, 0, 0.1))
	}
)

// agCommit is commitAgents: onUpdate with the normalized settings.
func (a *App) agCommit(next agSettings) {
	a.sw.set("agents", agToJSON(agNormalize(agToJSON(next))))
}

func (a *App) agUpdateProfile(o agSettings, id string, fn func(p *agProfile)) {
	next := o
	next.profiles = nil
	for _, p := range o.profiles {
		p = p.clone()
		if p.id == id {
			fn(&p)
		}
		next.profiles = append(next.profiles, p)
	}
	a.agCommit(next)
}

func (a *App) settingsAgents(c *ui.Context, p *theme.Palette) {
	st := pageState[agState](&a.sw, "agents")
	o := agNormalize(a.sw.get("agents"))
	var sel *agProfile
	for i := range o.profiles {
		if o.profiles[i].id == st.selected {
			sel = &o.profiles[i]
		}
	}
	if sel == nil && len(o.profiles) > 0 {
		sel = &o.profiles[0]
		st.selected = sel.id
	}
	ui.Column(c).Gap(19.5).Children(func() {
		a.agOverview(c.Key("overview"), p, o)
		a.agRoster(c.Key("roster"), p, st, o, sel)
		if sel != nil {
			a.agDetail(c.Key("detail"), p, st, o, *sel)
		}
	})
}

// agCard is Card className="overflow-hidden": bg-card, 1px border, 12px
// corners, shadow-sm.
func agCard(c *ui.Context, p *theme.Palette) ui.Element {
	bg := p.Card
	if !p.Dark {
		bg = ui.Hex("#f8fafc")
	}
	return agShadowSm(ui.Column(c).Radius(swCardRadius).Border(1, p.Border).Background(bg).Clip())
}

// agText is a single text run.
func agText(c *ui.Context, s string, size float32, weight int, lh float32, fg ui.Color) ui.Element {
	return ui.Text(c, s).FontSize(size).FontWeight(weight).LineHeight(lh / size).TextColor(fg)
}

// agPill is a rounded-full Badge: 1px border, px/py, its text tracked.
func agPill(c *ui.Context, s string, size float32, weight int, lh, track, px, py float32, fg, bg, border ui.Color) ui.Element {
	b := ui.Row(c).Padding(py, px).Radius(999).AlignItems(ui.Center).Shrink(0).Border(1, border)
	if bg != (ui.Color{}) {
		b.Background(bg)
	}
	return b.Children(func() {
		agText(c, s, size, weight, lh, fg).LetterSpacing(track).MaxLines(1)
	})
}

// agOutlineButton is Button variant="outline" size="sm" with a leading
// 13px icon (mr-1.5), rounded-xl.
func agOutlineButton(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, fg ui.Color) ui.Element {
	b := ui.ButtonBase(c).Height(26).Padding(0, 8.45).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).Label(label)
	polDenBtn(b, 26, false) // ui.density, size sm (cz)
	agOutlineLook(b, p)
	return b.Children(func() {
		ui.Icon(c, icon).Size(13, 13).Shrink(0).TextColor(fg).Margin(0, 9.75, 0, 0)
		agText(c, label, textSm, 500, 16.25, fg).MaxLines(1)
	})
}

func agOutlineLook(b ui.Element, p *theme.Palette) {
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
}

// agSwitchRow is a label.flex.justify-between around a title, its text-xs
// hint and a Switch; the whole row toggles it. It reports a toggle.
func agSwitchRow(c *ui.Context, p *theme.Palette, title, desc string, on, disabled bool, look func(ui.Element)) bool {
	row := ui.ButtonBase(c).Padding(9.75, 13).Gap(13).AlignItems(ui.Center).Justify(ui.SpaceBetween).Label(title)
	look(row)
	clicked := row.Clicked()
	row.Children(func() {
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			agText(c, title, textSm, 500, 16.25, p.Foreground)
			agText(c, desc, textXs, 400, 13, p.MutedForeground)
		})
		box := ui.Box(c).Shrink(0)
		if disabled {
			box.Opacity(0.5)
		}
		box.Children(func() {
			if sSwitch(c, p, title, on) {
				clicked = true
			}
		})
	})
	return clicked && !disabled
}

func (a *App) agOverview(c *ui.Context, p *theme.Palette, o agSettings) {
	T := i18n.T
	enabled, links, custom := 0, 0, 0
	for _, pr := range o.profiles {
		if pr.enabled {
			enabled++
		}
		if !pr.builtIn {
			custom++
		}
		links += len(pr.delegatesTo)
	}
	fg := p.Foreground
	agCard(c, p).Padding(35.75, 29.25).Gap(19.5).Children(func() {
		ui.Column(c).Gap(16.25).Children(func() {
			// The kicker pill.
			ui.Row(c).AlignSelf(ui.Start).Padding(3.25, 9.75).Gap(6.5).Radius(999).AlignItems(ui.Center).
				Border(1, dnAgDark(p, agBlack10, dnAgW(0.1))).Background(dnAgDark(p, agWhite55, dnAgW(0.05))).Children(func() {
				ui.Icon(c, siAgSparkles).Size(11.375, 11.375).TextColor(dnAgDark(p, fg.Alpha(0.7), dnAgW(0.75)))
				agText(c, strings.ToUpper(T("settings.agents.kicker", "Agent Crew")), textXs, 500, 13, dnAgDark(p, fg.Alpha(0.7), dnAgW(0.75))).LetterSpacing(0.18 * textXs)
			})
			ui.Column(c).Gap(9.75).Children(func() {
				ui.Row(c).Gap(9.75).AlignItems(ui.Center).Wrap().Children(func() {
					agText(c, T("settings.agents.title", "Agents"), 24.375, 600, 29.25, fg).LetterSpacing(-0.025 * 24.375)
					agPill(c, strings.ToUpper(T("settings.agents.tagline", "Delegate with intent")), 11, 600, dnLH(11), 2.2, 9.75, 3.25,
						ui.Hex("#ffffff"), dnAgDark(p, ui.RGBA(0, 0, 0, 0.85), dnAgW(0.12)), ui.Transparent)
				})
				agText(c, T("settings.agents.description", "Define a specialist roster for Alma. These managed agents sit above raw subagent types, so a subagent can hand work to Designer, Product Manager, Developer, Researcher, or Operator with a clearer brief and execution lane."),
					textSm, 400, 19.5, dnAgDark(p, fg.Alpha(0.75), dnAgW(0.7))).MaxWidth(546)
			})
			ui.Row(c).Gap(9.75).AlignItems(ui.Stretch).Children(func() {
				stat := func(label string, n int, hint string) {
					ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(13).Radius(swCardRadius).Border(1, dnAgDark(p, agBlack10, dnAgW(0.1))).Background(dnAgDark(p, agWhite55, dnAgW(0.05))).Children(func() {
						agText(c, strings.ToUpper(label), 11, 400, dnLH(11), dnAgDark(p, fg.Alpha(0.55), dnAgW(0.5))).LetterSpacing(2.2)
						agText(c, strconv.Itoa(n), 24.375, 600, 29.25, fg).Margin(6.5, 0, 0, 0)
						agText(c, hint, textXs, 400, 13, dnAgDark(p, fg.Alpha(0.6), dnAgW(0.55))).Margin(3.25, 0, 0, 0)
					})
				}
				stat(T("settings.agents.stats.active", "Active specialists"), enabled, T("settings.agents.stats.activeHint", "Profiles available for routing right now."))
				stat(T("settings.agents.stats.links", "Delegation links"), links, T("settings.agents.stats.linksHint", "Explicit handoff paths between specialists."))
				stat(T("settings.agents.stats.custom", "Custom profiles"), custom, T("settings.agents.stats.customHint", "Additional roles beyond the built-in crew."))
			})
		})
		a.agControlRing(c, p, o)
	})
}

func (a *App) agControlRing(c *ui.Context, p *theme.Palette, o agSettings) {
	T := i18n.T
	fg := p.Foreground
	rowLook := func(e ui.Element) {
		e.Radius(swCardRadius).Border(1, dnAgDark(p, agBlack10, dnAgW(0.1))).Background(dnAgDark(p, p.Background.Alpha(0.7), dnAgW(0.05)))
	}
	agShadowSm(ui.Column(c).Radius(28).Border(1, dnAgDark(p, agBlack10, dnAgW(0.1))).Background(dnAgDark(p, ui.RGBA(255, 255, 255, 0.65), ui.RGBA(0, 0, 0, 0.2))).BackdropBlur(8).Padding(16.25)).Children(func() {
		ui.Row(c).Gap(13).AlignItems(ui.Start).Justify(ui.SpaceBetween).Children(func() {
			ui.Column(c).Shrink(1).MinWidth(0).Children(func() {
				agText(c, T("settings.agents.controlRing", "Control ring"), textSm, 500, 16.25, fg)
				agText(c, T("settings.agents.controlRingDesc", "Turn orchestration on for the whole app, then decide whether spawned subagents may delegate to peers automatically."),
					textXs, 400, 16.25, p.MutedForeground).Margin(3.25, 0, 0, 0)
			})
			ui.Icon(c, siChBot).Size(16.25, 16.25).Shrink(0).TextColor(p.MutedForeground)
		})
		ui.Column(c).Margin(16.25, 0, 0, 0).Children(func() {
			if agSwitchRow(c.Key("enabled"), p, T("settings.agents.enabled", "Enable managed agents"),
				T("settings.agents.enabledDesc", "Expose the managed crew to Alma and Task routing."), o.enabled, false, rowLook) {
				o.enabled = !o.enabled
				a.agCommit(o)
			}
			if agSwitchRow(c.Key("delegation").Key(""), p, T("settings.agents.allowDelegation", "Allow subagent-to-agent delegation"),
				T("settings.agents.allowDelegationDesc", "Inject the roster into subagent prompts so they can hand work to other specialists."),
				o.allowDelegation, !o.enabled, func(e ui.Element) { rowLook(e); e.Margin(13, 0, 0, 0) }) {
				o.allowDelegation = !o.allowDelegation
				a.agCommit(o)
			}
			fastRow := ui.Row(c).Margin(9.75, 0, 0, 0).Padding(9.75, 13).Gap(13).AlignItems(ui.Center).Justify(ui.SpaceBetween)
			rowLook(fastRow)
			fastRow.Children(func() {
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					agText(c, T("settings.agents.subagentFast", "Fast for subagents"), textSm, 500, 16.25, fg)
					agText(c, T("settings.agents.subagentFastDesc", "On models with a Fast tier. Fast uses plan limits faster."), textXs, 400, 13, p.MutedForeground)
				})
				ui.Column(c).Width(150).Shrink(0).Children(func() {
					if v, ok := a.sw.sSelect(c, p, "ag-subagent-fast", o.fastMode, []selOpt{
						{"inherit", T("settings.agents.subagentFastInherit", "Follow chat")},
						{"off", T("settings.agents.subagentFastOff", "Off")},
						{"on", T("settings.agents.subagentFastOn", "On")},
					}); ok {
						o.fastMode = v
						a.agCommit(o)
					}
				})
			})
			ui.Column(c).Margin(13, 0, 0, 0).Padding(9.75, 13).Radius(swCardRadius).Border(1, dnAgDark(p, ui.RGBA(0, 0, 0, 0.15), dnAgW(0.15))).BorderStyle(ui.BorderDashed).Children(func() {
				agText(c, T("settings.agents.flowHint", "Runtime flow: parent assistant picks an agent profile -> Alma maps it to an execution mode -> the specialist prompt is injected -> that specialist may delegate further using agent_id."),
					textXs, 400, 16.25, dnAgDark(p, fg.Alpha(0.7), dnAgW(0.65)))
			})
			cta := T("settings.agents.providersCta", "Tune providers for stronger specialists")
			b := ui.ButtonBase(c.Key("providers-cta")).Margin(13, 0, 0, 0).Height(swControlH).Padding(0, 11.7).Radius(swCardRadius).
				Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(6.5).Label(cta)
			agOutlineLook(b, p)
			b.Children(func() {
				agText(c, cta, textSm, 500, 16.25, fg).MaxLines(1)
				ui.Icon(c, siAgArrowRight).Size(13, 13).Shrink(0).TextColor(fg)
			})
			if b.Clicked() {
				a.sw.tab = "providers"
			}
		})
	})
}

func (a *App) agRoster(c *ui.Context, p *theme.Palette, st *agState, o agSettings, sel *agProfile) {
	T := i18n.T
	custom := 0
	for _, pr := range o.profiles {
		if !pr.builtIn {
			custom++
		}
	}
	agCard(c, p).Padding(16.25, 16.25).Children(func() {
		// CardHeader className="border-b".
		ui.Row(c).Padding(0, 13, 24.1, 13).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(9.75).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
			ui.Column(c).Shrink(1).MinWidth(0).Children(func() {
				agText(c, T("settings.agents.rosterTitle", "Crew roster"), 13, 600, 13, p.Foreground)
				agText(c, T("settings.agents.rosterDesc", "Choose a profile to inspect or edit its brief."), textSm, 400, 16.25, p.MutedForeground)
			})
			agPill(c, strconv.Itoa(len(o.profiles)), textXs, 600, 13, 0, 8.125, 1.625, p.SecondaryFg, p.Secondary, ui.Transparent)
		})
		ui.Column(c).Padding(13).Gap(9.75).Children(func() {
			ui.Row(c).Gap(6.5).Children(func() {
				add := agOutlineButton(c.Key("add"), p, siChPlus, T("settings.agents.addCustom", "Custom"), p.Foreground).Grow(1).Basis(0)
				restore := agOutlineButton(c.Key("restore"), p, siAgRotateCcw, T("settings.agents.restoreBuiltIns", "Restore"), p.Foreground).Grow(1).Basis(0)
				if add.Clicked() {
					cand := agNewCustom("custom-agent-" + strconv.Itoa(custom+1))
					next := o
					next.profiles = nil
					for _, pr := range o.profiles {
						next.profiles = append(next.profiles, pr.clone())
					}
					next.profiles = append(next.profiles, cand)
					st.selected = cand.id
					a.agCommit(agNormalize(agToJSON(next)))
				}
				if restore.Clicked() {
					next := o
					next.profiles = nil
					for _, d := range agDefaults {
						next.profiles = append(next.profiles, d.clone())
					}
					for _, pr := range o.profiles {
						if !pr.builtIn {
							next.profiles = append(next.profiles, pr.clone())
						}
					}
					a.agCommit(next)
				}
			})
			ui.Column(c).Gap(6.5).Children(func() {
				for _, pr := range o.profiles {
					pr := pr
					a.agRosterItem(c.Key(pr.id), p, pr, sel != nil && sel.id == pr.id, func() { st.selected = pr.id })
				}
			})
		})
	})
}

func (a *App) agRosterItem(c *ui.Context, p *theme.Palette, pr agProfile, selected bool, pick func()) {
	T := i18n.T
	it := ui.ButtonBase(c).Padding(9.75, 13).Radius(swCardRadius).Label(pr.name)
	border, bg := p.Border, p.Background
	switch {
	case selected:
		border, bg = p.Foreground.Alpha(0.2), p.Muted.Alpha(0.7)
		it.Shadow(0, 18, 40, -32, ui.RGBA(15, 23, 42, 0.75))
	case it.Hovered():
		border, bg = p.Foreground.Alpha(0.15), p.Muted.Alpha(0.4)
	}
	it.Border(1, border).Background(bg).Transition(colorFade(hoverDuration))
	it.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(9.75).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(9.75, 9.75).Radius(4.875).Shrink(0).Background(ui.Hex(pr.color))
				ui.Row(c).Grow(1).MinWidth(0).Gap(6.5).Wrap().AlignItems(ui.Center).Children(func() {
					agText(c, pr.name, textSm, 500, 16.25, p.Foreground)
					agPill(c, strings.ToUpper(agCategory(pr.category).label), 10, 600, dnLH(10), 1.6, 8.125, 1.625, p.Foreground, ui.Color{}, p.Border)
					if !pr.enabled {
						agPill(c, strings.ToUpper(T("settings.agents.disabledPill", "Paused")), 10, 600, dnLH(10), 1.6, 8.125, 1.625, p.SecondaryFg, p.Secondary, ui.Transparent)
					}
				})
			})
			agText(c, pr.summary, textXs, 400, 16.25, p.MutedForeground).MaxLines(2).Ellipsis("…").Margin(3.25, 0, 0, 19.5).TextAlign(ui.Start)
			ui.Row(c).Margin(6.5, 0, 0, 19.5).Gap(6.5).Wrap().AlignItems(ui.Center).Children(func() {
				kind := T("settings.agents.custom", "Custom")
				if pr.builtIn {
					kind = T("settings.agents.builtIn", "Built-in")
				}
				agText(c, agMode(pr.mode).label, 11, 400, dnLH(11), p.MutedForeground)
				agText(c, "/", 11, 400, dnLH(11), p.MutedForeground.Alpha(0.5))
				agText(c, kind, 11, 400, dnLH(11), p.MutedForeground)
			})
		})
	})
	if it.Clicked() {
		pick()
	}
}

func agLabel(c *ui.Context, p *theme.Palette, s string) ui.Element {
	return agText(c, s, textSm, 500, 16.25, p.Foreground).Margin(0, 0, 9.75, 0)
}

func agHint(c *ui.Context, p *theme.Palette, s string) ui.Element {
	return agText(c, s, textXs, 400, 16.25, p.MutedForeground).Margin(6.5, 0, 0, 0)
}

// agTextArea is Textarea: field-sizing-content over min-h, px-3 py-2,
// border-input, shadow-xs, the focus ring.
func agTextArea(c *ui.Context, p *theme.Palette, value *string, minH float32) ui.Element {
	if !x2TaInner { // x2_textarea.go: the resizer
		return x2TaGrip(c, p, minH, func() ui.Element { return agTextArea(c, p, value, minH) })
	}
	ta := ui.TextAreaBase(c, value).Lines(1, 1000).MinHeight(minH).Padding(6.5, 9.75).Radius(swCardRadius).Border(1, p.Input).
		FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).PlaceholderColor(p.MutedForeground)
	if p.Dark {
		ta.Background(p.Input.Alpha(0.3))
	} else {
		ta.Background(ui.Transparent)
	}
	g2FocusRing(ta, p, ta.Focused())
	return ta
}

func (a *App) agDetail(c *ui.Context, p *theme.Palette, st *agState, o agSettings, sel agProfile) {
	T := i18n.T
	fg := p.Foreground
	mode := agMode(sel.mode)
	update := func(fn func(pr *agProfile)) { a.agUpdateProfile(o, sel.id, fn) }
	agCard(c, p).Padding(16.25, 29.25).Children(func() {
		// The header: avatar, name and badges, summary; Reset or Delete.
		ui.Row(c).Padding(16.25, 19.5).Gap(13).Wrap().AlignItems(ui.Start).Justify(ui.SpaceBetween).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
			ui.Row(c).Gap(13).AlignItems(ui.Start).Shrink(1).MinWidth(0).Children(func() {
				ui.Box(c).Size(45.5, 45.5).Radius(swCardRadius).Shrink(0).Justify(ui.Center).AlignItems(ui.Center).
					Background(ui.Hex(sel.color)).Shadow(0, 20, 45, -30, ui.RGBA(15, 23, 42, 0.8)).Children(func() {
					ui.Icon(c, siChBot).Size(19.5, 19.5).TextColor(ui.Hex("#ffffff"))
				})
				ui.Column(c).Gap(6.5).Shrink(1).MinWidth(0).Children(func() {
					ui.Row(c).Gap(6.5).Wrap().AlignItems(ui.Center).Children(func() {
						agText(c, sel.name, 19.5, 600, 26, fg).LetterSpacing(-0.025 * 19.5)
						agPill(c, strings.ToUpper(sel.id), 10, 600, dnLH(10), 1.8, 8.125, 1.625, fg, ui.Color{}, p.Border)
						agPill(c, mode.label, textXs, 600, 13, 0, 8.125, 1.625, p.Background, fg, ui.Transparent)
					})
					agText(c, sel.summary, textSm, 400, 19.5, p.MutedForeground).MaxWidth(624)
				})
			})
			if sel.builtIn {
				if agOutlineButton(c.Key("reset"), p, siAgRotateCcw, T("settings.agents.resetBuiltIn", "Reset built-in"), fg).Clicked() {
					if d, ok := agDefault(sel.id); ok {
						update(func(pr *agProfile) { *pr = d.clone() })
					}
				}
			} else if agOutlineButton(c.Key("delete"), p, siChTrash2, T("settings.agents.deleteAgent", "Delete agent"), p.Destructive).Clicked() {
				next := o
				next.profiles = nil
				for _, pr := range o.profiles {
					if pr.id != sel.id {
						next.profiles = append(next.profiles, pr.clone())
					}
				}
				n := agNormalize(agToJSON(next))
				st.selected = ""
				if len(n.profiles) > 0 {
					st.selected = n.profiles[0].id
				}
				a.agCommit(n)
			}
		})
		ui.Column(c).Padding(19.5).Gap(19.5).Children(func() {
			a.agEditor(c, p, st, o, sel, update)
			a.agSide(c, p, o, sel)
		})
	})
}

func (a *App) agEditor(c *ui.Context, p *theme.Palette, st *agState, o agSettings, sel agProfile, update func(func(*agProfile))) {
	T := i18n.T
	text := func(key, field, value string, build func(d *agDraft) ui.Element, set func(pr *agProfile, v string)) {
		d := st.draft(sel.id+":"+field, value)
		e := build(d)
		if e.Changed() {
			v := d.text
			update(func(pr *agProfile) { set(pr, v) })
		}
		d.focused = e.Focused()
	}
	half := func(fn func()) { ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(fn) }
	ui.Column(c).Gap(19.5).Children(func() {
		ui.Row(c).Gap(19.5).AlignItems(ui.Start).Children(func() {
			half(func() {
				agLabel(c, p, T("settings.agents.name", "Name"))
				text("name", "name", sel.name, func(d *agDraft) ui.Element { return g2Input(c.Key("name"), p, &d.text, "", 0) },
					func(pr *agProfile, v string) { pr.name = v })
			})
			half(func() {
				agLabel(c, p, T("settings.agents.executionMode", "Execution mode"))
				var opts []selOpt
				for _, m := range agModes {
					opts = append(opts, selOpt{m.id, m.label})
				}
				if v, ok := a.sw.sSelect(c, p, "ag-mode", sel.mode, opts); ok {
					update(func(pr *agProfile) { pr.mode = v })
				}
				agHint(c, p, agMode(sel.mode).desc)
			})
		})
		ui.Row(c).Gap(19.5).AlignItems(ui.Start).Children(func() {
			half(func() {
				agLabel(c, p, T("settings.agents.status", "Availability"))
				look := func(e ui.Element) {
					e.Radius(swCardRadius).Border(1, p.Border).Background(p.Muted.Alpha(0.25)).Gap(0)
				}
				if agSwitchRow(c.Key("available"), p, T("settings.agents.availableForRouting", "Available for routing"),
					T("settings.agents.availableForRoutingDesc", "Disabled agents stay in the roster but cannot be delegated to."), sel.enabled, false, look) {
					update(func(pr *agProfile) { pr.enabled = !pr.enabled })
				}
			})
			half(func() {
				agLabel(c, p, T("settings.agents.preferredModel", "Preferred model"))
				a.agModelSelector(c, p, st, sel, update)
				if sel.model != "" {
					agHint(c, p, T("settings.agents.preferredModelEffortDesc", "Reasoning models also take a thinking level here; leave it on the provider default to keep the current behavior."))
				} else {
					agHint(c, p, T("settings.agents.preferredModelDesc", "Leave empty to inherit the parent conversation model."))
				}
				agLabel(c, p, T("settings.agents.profileFast", "Fast")).Margin(19.5, 0, 9.75, 0)
				fast := sel.fast
				if fast == "" {
					fast = "inherit"
				}
				if v, ok := a.sw.sSelect(c, p, "ag-profile-fast", fast, []selOpt{
					{"inherit", T("settings.agents.profileFastInherit", "Use subagent default")},
					{"off", T("settings.agents.subagentFastOff", "Off")},
					{"on", T("settings.agents.subagentFastOn", "On")},
				}); ok {
					update(func(pr *agProfile) {
						pr.fast = ""
						if v == "on" || v == "off" {
							pr.fast = v
						}
					})
				}
				agHint(c, p, T("settings.agents.profileFastDesc", "On models with a Fast tier. The default follows “Fast for subagents” in the overview."))
			})
		})
		ui.Column(c).Children(func() {
			agLabel(c, p, T("settings.agents.summary", "Mission summary"))
			text("summary", "summary", sel.summary, func(d *agDraft) ui.Element { return agTextArea(c.Key("summary"), p, &d.text, 78) },
				func(pr *agProfile, v string) { pr.summary = v })
			agHint(c, p, T("settings.agents.summaryDesc", "One sharp sentence describing what this agent owns."))
		})
		ui.Column(c).Children(func() {
			agLabel(c, p, T("settings.agents.focusAreas", "Focus areas"))
			text("focus", "focus", strings.Join(sel.focus, "\n"), func(d *agDraft) ui.Element { return agTextArea(c.Key("focus"), p, &d.text, 104) },
				func(pr *agProfile, v string) { pr.focus = agParseLines(v) })
			agHint(c, p, T("settings.agents.focusAreasDesc", "One line per specialty so Alma can route work more confidently."))
		})
		ui.Column(c).Children(func() {
			agLabel(c, p, T("settings.agents.delegatesTo", "Can delegate to"))
			ui.Row(c).Wrap().Gap(6.5).Children(func() {
				for _, pr := range o.profiles {
					if pr.id == sel.id {
						continue
					}
					id := pr.id
					on := agIn(sel.delegatesTo, id)
					chip := ui.ButtonBase(c.Key("chip-"+id)).Padding(6.5, 9.75).Radius(999).Label(pr.name)
					border, bg, cfg := p.Border, p.Background, p.Foreground
					if on {
						border, bg, cfg = p.Foreground, p.Foreground, p.Background
					} else if chip.Hovered() {
						border = p.Foreground.Alpha(0.3)
					}
					chip.Border(1, border).Background(bg).Transition(colorFade(hoverDuration))
					chip.Children(func() { agText(c, pr.name, textXs, 400, 13, cfg).MaxLines(1) })
					if chip.Clicked() {
						update(func(pr *agProfile) {
							if agIn(pr.delegatesTo, id) {
								var keep []string
								for _, t := range pr.delegatesTo {
									if t != id {
										keep = append(keep, t)
									}
								}
								pr.delegatesTo = keep
							} else {
								pr.delegatesTo = append(pr.delegatesTo, id)
							}
						})
					}
				}
			})
			agHint(c, p, T("settings.agents.delegatesToDesc", "These links become explicit handoff suggestions in the specialist prompt."))
		})
		ui.Column(c).Children(func() {
			agLabel(c, p, T("settings.agents.prompt", "Specialist prompt"))
			text("prompt", "prompt", sel.prompt, func(d *agDraft) ui.Element { return agTextArea(c.Key("prompt"), p, &d.text, 130) },
				func(pr *agProfile, v string) { pr.prompt = v })
			agHint(c, p, T("settings.agents.promptDesc", "This brief is injected when the profile is invoked through Task agent_id routing."))
		})
	})
}

// agSide is the routing preview, the delegation graph and role fit.
func (a *App) agSide(c *ui.Context, p *theme.Palette, o agSettings, sel agProfile) {
	T := i18n.T
	fg := p.Foreground
	box := func(fn func()) {
		ui.Column(c).Radius(19.5).Border(1, p.Border).Background(p.Muted.Alpha(0.25)).Padding(16.25).Children(fn)
	}
	name := func(id string) string {
		if t := o.byID(id); t != nil {
			return t.name
		}
		return id
	}
	ui.Column(c).Gap(13).Children(func() {
		box(func() {
			ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, siChCircleCheck).Size(13, 13).TextColor(p.MutedForeground)
				agText(c, T("settings.agents.previewTitle", "Routing preview"), textSm, 500, 16.25, fg)
			})
			agText(c, T("settings.agents.previewDesc", "This is the summary other agents will see when deciding whether to hand work to this specialist."),
				textSm, 400, 19.5, p.MutedForeground).Margin(6.5, 0, 0, 0)
			agShadowSm(ui.Column(c).Margin(16.25, 0, 0, 0).Radius(swCardRadius).Border(1, p.Border).Background(p.Background).Padding(13)).Children(func() {
				ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(8.125, 8.125).Radius(4.0625).Background(ui.Hex(sel.color))
					agText(c, sel.name, textSm, 500, 16.25, fg)
				})
				agText(c, sel.summary, textSm, 400, 19.5, fg.Alpha(0.85)).Margin(9.75, 0, 0, 0)
				ui.Row(c).Margin(13, 0, 0, 0).Gap(6.5).Wrap().Children(func() {
					for _, f := range sel.focus {
						agPill(c.Key(f), f, textXs, 600, 13, 0, 8.125, 1.625, p.SecondaryFg, p.Secondary, ui.Transparent)
					}
				})
			})
		})
		box(func() {
			agText(c, T("settings.agents.delegationGraph", "Delegation graph"), textSm, 500, 16.25, fg)
			ui.Column(c).Margin(9.75, 0, 0, 0).Gap(6.5).Children(func() {
				if len(sel.delegatesTo) == 0 {
					ui.Column(c).Radius(swCardRadius).Border(1, p.Border).BorderStyle(ui.BorderDashed).Background(p.Background).Padding(13, 9.75).Children(func() {
						agText(c, T("settings.agents.noDelegates", "This specialist currently has no explicit handoff targets."), textSm, 400, 16.25, p.MutedForeground)
					})
					return
				}
				for _, id := range sel.delegatesTo {
					ui.Row(c.Key(id)).Radius(swCardRadius).Border(1, p.Border).Background(p.Background).Padding(6.5, 9.75).Gap(9.75).AlignItems(ui.Center).Children(func() {
						agText(c, sel.name, textSm, 400, 16.25, fg).Grow(1).Basis(0).MinWidth(0).MaxLines(1).Ellipsis("…")
						ui.Icon(c, siAgArrowRight).Size(13, 13).Shrink(0).TextColor(p.MutedForeground)
						agText(c, name(id), textSm, 400, 16.25, fg).Grow(1).Basis(0).MinWidth(0).MaxLines(1).Ellipsis("…").TextAlign(ui.End)
					})
				}
			})
		})
		box(func() {
			summary := T("settings.agents.noDelegates", "This specialist currently has no explicit handoff targets.")
			if len(sel.delegatesTo) > 0 {
				var names []string
				for _, id := range sel.delegatesTo {
					names = append(names, name(id))
				}
				summary = strings.Join(names, ", ")
			}
			agText(c, T("settings.agents.roleFit", "Role fit"), textSm, 500, 16.25, fg)
			agText(c, summary, textSm, 400, 19.5, p.MutedForeground).Margin(6.5, 0, 0, 0)
			ui.Column(c).Margin(13, 0, 0, 0).Gap(6.5).Children(func() {
				agText(c, agCategory(sel.category).desc, textXs, 400, 13, p.MutedForeground)
				agText(c, agMode(sel.mode).desc, textXs, 400, 13, p.MutedForeground)
			})
		})
	})
}

// ---- AgentModelSelector ----

var agEffortLabels = map[string]string{
	"off": "Off", "low": "Low", "medium": "Medium", "high": "High", "xhigh": "Extra High", "max": "Max", "ultra": "Ultra",
}

func (a *App) agLoadModels(st *agState) {
	if st.modelsAsked || a.client == nil {
		return
	}
	st.modelsAsked, st.loading = true, true
	a.chFetchModels(func(opts []chModelOpt) { st.models, st.loading = opts, false })
}

// agModelSelector is AgentModelSelector: the composer's model combobox
// dressed as a field (with an "Inherit" option grouped under Defaults),
// then a reasoning-effort select for a pinned model that can think.
func (a *App) agModelSelector(c *ui.Context, p *theme.Palette, st *agState, sel agProfile, update func(func(*agProfile))) {
	T := i18n.T
	a.agLoadModels(st)
	inherit := T("settings.agents.preferredModelPlaceholder", "Inherit parent conversation model")
	opts := []chModelOpt{{value: agInherit, label: inherit, providerName: T("settings.agents.modelDefaultsGroup", "Defaults")}}
	opts = append(opts, st.models...)
	value := sel.model
	var picked *chModelOpt
	for i := range opts {
		if value != "" && opts[i].value == value {
			picked = &opts[i]
		}
	}
	if value != "" && picked == nil {
		id := value
		if i := strings.Index(value, ":"); i >= 0 {
			id = value[i+1:]
		}
		opts = append(opts, chModelOpt{value: value, label: id, modelID: id, providerName: T("settings.agents.unavailableModelGroup", "Unavailable")})
		picked = &opts[len(opts)-1]
	}
	if st.loading && len(opts) == 1 {
		b := ui.ButtonBase(c.Key("model-loading")).Height(swControlH).Padding(0, 11.7).Gap(6.5).Radius(swCardRadius).AlignItems(ui.Center).
			Label(T("common.loading", "Loading...")).Disabled(true)
		agOutlineLook(b, p)
		b.Children(func() {
			g2Spinner(c, b, 13, p.Foreground)
			agText(c, T("common.loading", "Loading..."), textSm, 400, 16.25, p.MutedForeground)
		})
		return
	}
	effective := value
	if effective == "" {
		effective = agInherit
	}
	display := inherit
	if picked != nil {
		display = picked.label
	}
	showEffort := picked != nil && picked.reasoning
	ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
		trig := ui.ButtonBase(c.Key("model-trigger")).Grow(1).MinWidth(0).Height(swControlH).Padding(0, 9.75).Gap(4.875).Radius(swCardRadius).
			Border(1, p.Input).AlignItems(ui.Center).Label(display).Disabled(st.loading)
		if p.Dark {
			bg := p.Input.Alpha(0.3)
			if trig.Hovered() {
				bg = p.Input.Alpha(0.5)
			}
			trig.Background(bg)
		}
		tfg := p.Foreground.Alpha(0.8)
		if trig.Hovered() {
			tfg = p.Foreground
		}
		tfg = fadeColor(trig, fgKey{}, tfg, hoverDuration)
		trig.Children(func() {
			agText(c, display, textXs, 500, 13, tfg).MaxLines(1).Ellipsis("…").Grow(1).MinWidth(0).TextAlign(ui.Start)
			ui.Icon(c, siChevronDown).Size(13, 13).Shrink(0).TextColor(tfg).Opacity(0.4)
		})
		pk := &st.pick
		if trig.Clicked() {
			pk.open = !pk.open
			if pk.open {
				pk.search, pk.hi, pk.focused = "", 0, false
			}
		}
		a.chModelPopover(c, p, pk, trig, opts, effective, T("settings.agents.searchModels", "Search models..."), T("settings.agents.noModels", "No models found"),
			func(v string) {
				if v == agInherit {
					v = ""
				}
				update(func(pr *agProfile) {
					if v != pr.model {
						pr.effort = ""
					}
					pr.model = v
				})
			})
		if !showEffort {
			return
		}
		levels := []string{}
		set := map[string]bool{}
		for _, l := range picked.levels {
			set[l] = true
		}
		for _, e := range agEfforts[1:] {
			if set[e] {
				levels = append(levels, e)
			}
		}
		if len(levels) == 0 {
			levels = []string{"low", "medium", "high", "xhigh"}
		}
		list := append([]string{"off"}, levels...)
		if sel.effort != "" && !agIn(list, sel.effort) {
			list = append(list, sel.effort)
		}
		eopts := []selOpt{{agEffortDefault, T("settings.agents.reasoningEffortDefault", "Provider default")}}
		for _, e := range list {
			eopts = append(eopts, selOpt{e, agEffortLabels[e]})
		}
		cur := sel.effort
		if cur == "" {
			cur = agEffortDefault
		}
		ui.Column(c).Width(150).Shrink(0).Children(func() {
			if v, ok := a.sw.sSelect(c, p, "ag-effort", cur, eopts); ok {
				if v == agEffortDefault {
					v = ""
				}
				update(func(pr *agProfile) { pr.effort = v })
			}
		})
	})
}
