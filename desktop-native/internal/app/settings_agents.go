package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The Agents section: the crew's switches, the roster, and the selected
// profile's editor.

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
	steps       g3NumDraft // Advanced → Steps per sub-agent run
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
	sgStack(c, func() {
		a.agOverview(c.Key("overview"), p, o)
		a.agRoster(c.Key("roster"), p, st, o, sel)
		if sel != nil {
			a.agDetail(c.Key("detail"), p, st, o, *sel)
		}
		sAdvanced(c, p, "agents", agAdvancedAnchors, func() { a.agAdvanced(c, p, st, o) })
	})
}

// agAdvancedAnchors are the rows inside Agents' Advanced fold.
var agAdvancedAnchors = map[string]bool{"settings-agents-subagents": true, "settings-agents-max-steps": true}

// agAdvanced is the rarely changed: sub-agents for every chat, which the
// server enforces by leaving the Task tool out.
func (a *App) agAdvanced(c *ui.Context, p *theme.Palette, st *agState, o agSettings) {
	T := i18n.T
	title := T("settings.agents.subagents", "Sub-agents")
	a2Mark(c, p, "settings-agents-subagents", sRowOf(c.Key("subagents"), p, sRowSpec{
		title: title,
		desc:  T("settings.agents.subagentsDesc", "Chats can hand work to sub-agents with the Task tool. Off, every chat does the work itself."),
		control: func() {
			if sSwitch(c, p, title, o.subagents) {
				o.subagents = !o.subagents
				a.agCommit(o)
			}
		}}))
	// The step budget of one sub-agent run; over its last fifth the agent is
	// told how many are left, and the last step writes its report
	// (alma-releases#71, Discord: Sloan).
	a2Mark(c, p, "settings-agents-max-steps", sRowOf(c.Key("max-steps"), p, sRowSpec{
		title: T("settings.agents.maxSteps", "Steps per sub-agent run"),
		desc:  T("settings.agents.maxStepsDesc", "Near the limit a sub-agent wraps up and reports. 10–500."),
		control: func() {
			if v, ok := g3NumberInputStyled(c, p, &st.steps, float64(o.maxSteps), agStepsMin, agStepsMax, true, false, func(e ui.Element) { e.Width(78).Shrink(0).TextAlign(ui.End) }); ok {
				o.maxSteps = int(v)
				a.agCommit(o)
			}
		}}))
}

// agText is a single text run.
func agText(c *ui.Context, s string, size float32, weight int, lh float32, fg ui.Color) ui.Element {
	return ui.Text(c, s).FontSize(size).FontWeight(weight).LineHeight(lh / size).TextColor(fg)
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
			b.Background(hoverFill(p))
		}
	}
	b.Transition(colorFade(hoverDuration))
}

// agOverview is the switches that govern the whole crew.
func (a *App) agOverview(c *ui.Context, p *theme.Palette, o agSettings) {
	T := i18n.T
	sgRowsCard(c, p, func() {
		sH3(c, p, T("settings.agents.title", "Agents"), 0)
		sDesc(c, p, T("settings.agents.controlRingDesc", "Turn orchestration on for the whole app, then decide whether spawned subagents may delegate to peers automatically."), 0)
	}, func() {
		agRow(c.Key("enabled"), p, T("settings.agents.enabled", "Enable managed agents"),
			T("settings.agents.enabledDesc", "Expose the managed crew to Alma and Task routing."), func() {
				if sSwitch(c, p, T("settings.agents.enabled", "Enable managed agents"), o.enabled) {
					o.enabled = !o.enabled
					a.agCommit(o)
				}
			})
		agRow(c.Key("delegation"), p, T("settings.agents.allowDelegation", "Allow subagent-to-agent delegation"),
			T("settings.agents.allowDelegationDesc", "Inject the roster into subagent prompts so they can hand work to other specialists."), func() {
				box := ui.Box(c)
				if !o.enabled {
					box.Opacity(0.5)
				}
				box.Children(func() {
					if sSwitch(c, p, T("settings.agents.allowDelegation", "Allow subagent-to-agent delegation"), o.allowDelegation) && o.enabled {
						o.allowDelegation = !o.allowDelegation
						a.agCommit(o)
					}
				})
			})
		agRow(c.Key("fast"), p, T("settings.agents.subagentFast", "Fast for subagents"),
			T("settings.agents.subagentFastDesc", "On models with a Fast tier. Fast uses plan limits faster."), func() {
				if v, ok := a.sw.rowSelect(c, p, "ag-subagent-fast", o.fastMode, []selOpt{
					{"inherit", T("settings.agents.subagentFastInherit", "Follow chat")},
					{"off", T("settings.agents.subagentFastOff", "Off")},
					{"on", T("settings.agents.subagentFastOn", "On")},
				}); ok {
					o.fastMode = v
					a.agCommit(o)
				}
			})
	})
}

// agRow is a setting's title and hint, its control at the end: a row of
// the card sgRowsCard draws, under a hairline unless it is the first.
func agRow(c *ui.Context, p *theme.Palette, title, desc string, control func()) {
	sRowOf(c, p, sRowSpec{title: title, desc: desc, control: control})
}

func (a *App) agRoster(c *ui.Context, p *theme.Palette, st *agState, o agSettings, sel *agProfile) {
	T := i18n.T
	custom := 0
	for _, pr := range o.profiles {
		if !pr.builtIn {
			custom++
		}
	}
	sCard(c, p, func() {
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(sgInlineX).Children(func() {
			ui.Row(c).Gap(sgBadgeX).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
				sH3(c, p, T("settings.agents.rosterTitle", "Crew roster"), 0)
				ui.Text(c, strconv.Itoa(len(o.profiles))).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
			})
			ui.Row(c).Gap(sgInlineX).Shrink(0).Children(func() {
				if sIconButton(c.Key("restore"), p, siAgRotateCcw, T("settings.agents.restoreBuiltIns", "Restore"), 26, 26).Clicked() {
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
				if sIconButton(c.Key("add"), p, siChPlus, T("settings.agents.addCustom", "Custom"), 26, 26).Clicked() {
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
			})
		})
		ui.Column(c).Gap(sgTextY).Margin(-sgIconX, -sgListItemPad, -sgIconX, -sgListItemPad).Children(func() {
			for _, pr := range o.profiles {
				pr := pr
				a.agRosterItem(c.Key(pr.id), p, pr, sel != nil && sel.id == pr.id, func() { st.selected = pr.id })
			}
		})
	})
}

// agRosterItem is one profile of the roster: its color, name and what it
// owns; the selected one is filled.
func (a *App) agRosterItem(c *ui.Context, p *theme.Palette, pr agProfile, selected bool, pick func()) {
	T := i18n.T
	pr = agShown(pr)
	it := ui.ButtonBase(c).Padding(sgIconX, sgListItemPad).Gap(sgListItemPad).Radius(radiusMd).AlignItems(ui.Center).Label(pr.name)
	switch {
	case selected:
		it.Background(p.Muted)
	case it.Hovered():
		it.Background(rowHover(p))
	}
	it.Transition(colorFade(hoverDuration))
	it.Children(func() {
		ui.Box(c).Size(sgDot, sgDot).Radius(sgDot / 2).Shrink(0).Background(ui.Hex(pr.color))
		ui.Text(c, pr.name).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(1).Shrink(0)
		ui.Text(c, pr.summary).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).
			Grow(1).Shrink(1).MinWidth(0).MaxLines(1).Ellipsis("…").TextAlign(ui.Start)
		if !pr.enabled {
			ui.Text(c, T("settings.agents.disabledPill", "Paused")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Shrink(0)
		}
	})
	if it.Clicked() {
		pick()
	}
}

func agLabel(c *ui.Context, p *theme.Palette, s string) ui.Element {
	return agText(c, s, textSm, 500, 16.25, p.Foreground).Margin(0, 0, sgFieldY, 0)
}

func agHint(c *ui.Context, p *theme.Palette, s string) ui.Element {
	return agText(c, s, textXs, 400, 16.25, p.MutedForeground).Margin(sgHintY, 0, 0, 0)
}

// agTextArea is Textarea: field-sizing-content over min-h, px-3 py-2,
// border-input, shadow-xs, the focus ring.
func agTextArea(c *ui.Context, p *theme.Palette, value *string, minH float32) ui.Element {
	if !x2TaInner { // x2_textarea.go: the resizer
		return x2TaGrip(c, p, minH, func() ui.Element { return agTextArea(c, p, value, minH) })
	}
	ta := ui.TextAreaBase(c, value).Lines(1, 1000).MinHeight(minH).Padding(sgIconX, sgInputPadX).Radius(radiusMd).Border(sgRule, p.Input).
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
	update := func(fn func(pr *agProfile)) { a.agUpdateProfile(o, sel.id, fn) }
	sCard(c, p, func() {
		// The header: color, name and mode; Reset or Delete.
		ui.Row(c).Gap(sgInlineX).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Row(c).Gap(sgInlineX).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
				ui.Box(c).Size(26, 26).Radius(radiusMd).Shrink(0).Justify(ui.Center).AlignItems(ui.Center).
					Background(ui.Hex(sel.color)).Children(func() {
					ui.Icon(c, siChBot).Size(14.625, 14.625).TextColor(ui.Hex("#ffffff"))
				})
				sH3(c, p, agShown(sel).name, 0).MaxLines(1).Shrink(1)
				ui.Text(c, agMode(sel.mode).label).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground).MaxLines(1).Shrink(0)
			})
			if sel.builtIn {
				if sButton(c.Key("reset"), p, btnOutlineSm, T("settings.agents.resetBuiltIn", "Reset built-in"), false).Shrink(0).Clicked() {
					if d, ok := agDefault(sel.id); ok {
						update(func(pr *agProfile) { *pr = d.clone() })
					}
				}
			} else if sButton(c.Key("delete"), p, btnOutlineSm, T("settings.agents.deleteAgent", "Delete agent"), false).Shrink(0).Clicked() {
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
		a.agEditor(c, p, st, o, sel, update)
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
	shown := agShown(sel)
	ui.Column(c).Gap(sgFieldsY).Children(func() {
		ui.Row(c).Gap(sgRowGapX).AlignItems(ui.Start).Children(func() {
			half(func() {
				agLabel(c, p, T("settings.agents.name", "Name"))
				text("name", "name", shown.name, func(d *agDraft) ui.Element { return g2Input(c.Key("name"), p, &d.text, "", 0) },
					func(pr *agProfile, v string) { pr.name = v })
			})
			half(func() {
				agLabel(c, p, T("settings.agents.executionMode", "Execution mode"))
				var opts []selOpt
				for _, m := range agModes {
					opts = append(opts, selOpt{m.id, agModeShown(m.id, m.agMeta).label})
				}
				if v, ok := a.sw.sSelect(c, p, "ag-mode", sel.mode, opts); ok {
					update(func(pr *agProfile) { pr.mode = v })
				}
				agHint(c, p, agMode(sel.mode).desc)
			})
		})
		ui.Row(c).Gap(sgRowGapX).AlignItems(ui.Start).Children(func() {
			half(func() {
				agLabel(c, p, T("settings.agents.status", "Availability"))
				ui.Row(c).Height(swControlH).Gap(sgInlineX).AlignItems(ui.Center).Children(func() {
					if sSwitch(c, p, T("settings.agents.availableForRouting", "Available for routing"), sel.enabled) {
						update(func(pr *agProfile) { pr.enabled = !pr.enabled })
					}
					sLabel(c, p, T("settings.agents.availableForRouting", "Available for routing"))
				})
				agHint(c, p, T("settings.agents.availableForRoutingDesc", "Disabled agents stay in the roster but cannot be delegated to."))
			})
			half(func() {
				agLabel(c, p, T("settings.agents.preferredModel", "Preferred model"))
				a.agModelSelector(c, p, st, sel, update)
				if sel.model != "" {
					agHint(c, p, T("settings.agents.preferredModelEffortDesc", "Reasoning models also take a thinking level here; leave it on the provider default to keep the current behavior."))
				} else {
					agHint(c, p, T("settings.agents.preferredModelDesc", "Leave empty to inherit the parent conversation model."))
				}
				agLabel(c, p, T("settings.agents.profileFast", "Fast")).Margin(sgFieldsY, 0, sgFieldY, 0)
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
			text("summary", "summary", shown.summary, func(d *agDraft) ui.Element { return agTextArea(c.Key("summary"), p, &d.text, 78) },
				func(pr *agProfile, v string) { pr.summary = v })
			agHint(c, p, T("settings.agents.summaryDesc", "One sharp sentence describing what this agent owns."))
		})
		ui.Column(c).Children(func() {
			agLabel(c, p, T("settings.agents.focusAreas", "Focus areas"))
			text("focus", "focus", strings.Join(shown.focus, "\n"), func(d *agDraft) ui.Element { return agTextArea(c.Key("focus"), p, &d.text, 104) },
				func(pr *agProfile, v string) { pr.focus = agParseLines(v) })
			agHint(c, p, T("settings.agents.focusAreasDesc", "One line per specialty so Alma can route work more confidently."))
		})
		ui.Column(c).Children(func() {
			agLabel(c, p, T("settings.agents.delegatesTo", "Can delegate to"))
			ui.Row(c).Wrap().Gap(sgInlineX).Children(func() {
				for _, pr := range o.profiles {
					if pr.id == sel.id {
						continue
					}
					id, name := pr.id, agShown(pr).name
					on := agIn(sel.delegatesTo, id)
					chip := ui.ButtonBase(c.Key("chip-"+id)).Padding(sgIconX, sgListItemPad).Radius(sgPill).Label(name)
					border, bg, cfg := p.Border, p.Background, p.Foreground
					if on {
						border, bg, cfg = p.Foreground, p.Foreground, p.Background
					} else if chip.Hovered() {
						border = p.Foreground.Alpha(0.3)
					}
					chip.Border(sgRule, border).Background(bg).Transition(colorFade(hoverDuration))
					chip.Children(func() { agText(c, name, textXs, 400, 13, cfg).MaxLines(1) })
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

// ---- AgentModelSelector ----

var agEffortLabels = map[string]string{
	"off": "Off", "low": "Low", "medium": "Medium", "high": "High", "xhigh": "Extra High", "max": "Max", "ultra": "Ultra", "persistent": "Persistent",
}

func (a *App) agLoadModels(st *agState) {
	if st.modelsAsked || a.client == nil {
		return
	}
	st.modelsAsked, st.loading = true, true
	a.chFetchAgentModels(func(opts []chModelOpt) { st.models, st.loading = opts, false })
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
		b := ui.ButtonBase(c.Key("model-loading")).Height(swControlH).Padding(0, sgInputPadX).Gap(sgIconX).Radius(swCardRadius).AlignItems(ui.Center).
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
	ui.Row(c).Gap(sgInlineX).AlignItems(ui.Center).Children(func() {
		trig := ui.ButtonBase(c.Key("model-trigger")).Grow(1).MinWidth(0).Height(swControlH).Padding(0, sgInputPadX).Gap(sgIconX).Radius(swCardRadius).
			Border(sgRule, p.Input).AlignItems(ui.Center).Label(display).Disabled(st.loading)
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
		a.modelTip(c, p, trig, "agent", picked, pk.open) // model_tip.go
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
