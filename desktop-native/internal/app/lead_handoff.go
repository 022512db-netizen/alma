package app

// Hand off… (docs/lead.md, Clients 4): a real modal — Agent (the installed
// ones), Computer (this one and the paired ones, when there are any),
// Folder (prefilled, for coding agents, under Advanced) and a note. Hand
// off starts the target and opens it.

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

type leadHandoff struct {
	open bool
	pres presence
	from string

	targets  *api.LeadTargets
	loading  bool
	err      string
	agent    string
	computer string // "" = this computer
	cwd      string
	note     string
	advanced bool
	busy     bool
}

// leadHandoffAgents are the agents offered: the installed ones.
func leadHandoffAgents(t *api.LeadTargets) []api.LeadTargetAgent {
	if t == nil {
		return nil
	}
	var out []api.LeadTargetAgent
	for _, ag := range t.Agents {
		if ag.Installed {
			out = append(out, ag)
		}
	}
	return out
}

// leadHandoffComputers are the paired computers (this one is the "" choice
// the dialog always has).
func leadHandoffComputers(t *api.LeadTargets) []api.LeadTargetComputer {
	if t == nil {
		return nil
	}
	var out []api.LeadTargetComputer
	for _, pc := range t.Computers {
		if pc.ID == "" || pc.ID == herdr.LocalHostID {
			continue
		}
		out = append(out, pc)
	}
	return out
}

// leadHandoffDefault is the agent chosen first: the targets' default when
// installed, else the first installed one.
func leadHandoffDefault(t *api.LeadTargets) string {
	ags := leadHandoffAgents(t)
	for _, ag := range ags {
		if ag.ID == t.DefaultAgent {
			return ag.ID
		}
	}
	if len(ags) > 0 {
		return ags[0].ID
	}
	return ""
}

// leadHandoffTo is the body's "to" from the dialog's choices: the computer
// and the folder only for a coding agent.
func leadHandoffTo(agent, computer, cwd string) api.LeadTo {
	to := api.LeadTo{Agent: agent}
	if leadCoding(agent) { // an Alma chat runs on this computer (Discord: jym)
		to.Computer = computer
		to.Cwd = strings.TrimSpace(cwd)
	}
	return to
}

// leadHandoffOpen opens the dialog for ref.
func (a *App) leadHandoffOpen(ref string) {
	c := a.client
	if c == nil || ref == "" {
		return
	}
	h := &a.leadHub().handoff
	*h = leadHandoff{open: true, pres: h.pres, from: ref, loading: true}
	go func() {
		t, err := c.LeadTargets(a.ctx, ref)
		a.update(func() {
			if h.from != ref {
				return
			}
			h.loading = false
			if err != nil {
				h.err = leadErrText(err)
				return
			}
			h.targets = t
			h.agent = leadHandoffDefault(t)
			if t.Cwd != nil {
				h.cwd = *t.Cwd
			}
		})
	}()
}

func (a *App) leadHandoffSubmit() {
	h := &a.leadHub().handoff
	c := a.client
	if c == nil || h.busy || h.agent == "" {
		return
	}
	h.busy, h.err = true, ""
	from, to, note := h.from, leadHandoffTo(h.agent, h.computer, h.cwd), strings.TrimSpace(h.note)
	go func() {
		res, err := c.LeadHandoff(a.ctx, from, to, note)
		a.update(func() {
			h.busy = false
			if err != nil {
				h.err = leadErrText(err)
				// Most often the folder is not on that computer: show it, to change.
				if to.Computer != "" && leadCoding(to.Agent) {
					h.advanced = true
				}
				return
			}
			h.open = false
			a.leadRefresh(from)
			a.leadRefreshAll()
			a.leadOpen(res.Target.Open)
		})
	}()
}

// leadHandoffDialog draws the dialog (view.go, over everything).
func (a *App) leadHandoffDialog(c *ui.Context, p *theme.Palette) {
	h := &a.leadHub().handoff
	g3Dialog(c, p, "lead-handoff", &h.pres, h.open, func() { h.open = false }, func() {
		g3DialogHeader(c, p, i18n.T("lead.handoff.title", "Hand off"))
		ui.Column(c.Key("form")).Padding(0, sgStep16, 0, sgStep16).Gap(13).Children(func() {
			switch {
			case h.loading:
				ui.Row(c.Key("load")).Height(58).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c).FontSize(textSm).TextColor(p.MutedForeground)
				})
				return
			case h.targets == nil:
				ui.Text(c.Key("err"), h.err).FontSize(textSm).LineHeight(lhSm).TextColor(p.Destructive).TextAlign(ui.Start)
				return
			}
			t := h.targets
			ags := leadHandoffAgents(t)
			leadField(c.Key("agent"), p, i18n.T("lead.handoff.agent", "Agent"), func() {
				if len(ags) == 0 {
					ui.Text(c, i18n.T("lead.handoff.noAgents", "No agents installed")).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
					return
				}
				ui.Row(c.Key("chips")).Wrap().Gap(6.5).Children(func() {
					for _, ag := range ags {
						label := ag.Label
						if label == "" {
							label = leadAgentLabel(ag.ID)
						}
						if leadChip(c.Key("a-"+ag.ID), p, label, h.agent == ag.ID, func() { leadAgentMark(c, p, ag.ID, 14) }).Clicked() {
							h.agent = ag.ID
						}
					}
				})
			})
			// Another computer runs coding agents; an Alma chat runs here.
			if pcs := leadHandoffComputers(t); len(pcs) > 0 && leadCoding(h.agent) {
				leadField(c.Key("computer"), p, i18n.T("lead.handoff.computer", "Computer"), func() {
					ui.Row(c.Key("chips")).Wrap().Gap(6.5).Children(func() {
						if leadChip(c.Key("pc-here"), p, i18n.T("lead.handoff.thisComputer", "This computer"), h.computer == "", nil).Clicked() {
							h.computer = ""
						}
						for _, pc := range pcs {
							if leadChip(c.Key("pc-"+pc.ID), p, pc.Label, h.computer == pc.ID, nil).Clicked() {
								h.computer = pc.ID
							}
						}
					})
				})
			}
			leadField(c.Key("note"), p, i18n.T("lead.handoff.note", "Note"), func() {
				g3Textarea(c, p, &h.note, i18n.T("lead.handoff.notePlaceholder", "Anything the next agent should know"), 6).FillWidth()
			})
			if leadCoding(h.agent) {
				b := ui.ButtonBase(c.Key("adv")).AlignSelf(ui.Start).Justify(ui.Start).AlignItems(ui.Center).Gap(4.875).Height(22).Label(i18n.T("lead.handoff.advanced", "Advanced"))
				fg := p.MutedForeground
				if b.Hovered() {
					fg = p.Foreground
				}
				b.Children(func() {
					ic := ui.Icon(c.Key("chev"), leadIcChevronR).Size(12, 12).TextColor(fg).Shrink(0)
					ic.Rotate(ic.AnimateWith(leadChevKey{}, 90*boolf(h.advanced), 180*time.Millisecond, ui.CubicBezier(.77, 0, .175, 1)))
					ui.Text(c, i18n.T("lead.handoff.advanced", "Advanced")).FontSize(textSm).LineHeight(lhSm).TextColor(fg)
				})
				if b.Clicked() {
					h.advanced = !h.advanced
				}
				hdcReveal(c, "adv-body", h.advanced, func() {
					leadField(c.Key("folder"), p, i18n.T("lead.handoff.folder", "Folder"), func() {
						g3Input(c, p, &h.cwd, "~/src/project").FillWidth().Font(theme.FontMono)
					})
				})
			}
			if h.err != "" {
				ui.Text(c.Key("err"), h.err).FontSize(textSm).LineHeight(lhSm).TextColor(p.Destructive).TextAlign(ui.Start)
			}
		})
		g3DialogFooter(c, func() {
			if g3Button(c, p, false, i18n.T("common.cancel", "Cancel"), false).Clicked() {
				h.open = false
			}
			ok := h.targets != nil && h.agent != "" && !h.busy
			if mgBtn(c, p, btnOpt{V: btnPrimary, Label: i18n.T("lead.handoff.submit", "Hand off"), Spin: h.busy, Disabled: !ok}).Clicked() && ok {
				a.leadHandoffSubmit()
			}
		})
	})
}

// leadField is a labelled field: the label over the control.
func leadField(c *ui.Context, p *theme.Palette, label string, fn func()) {
	ui.Column(c).FillWidth().Gap(6.5).Children(func() {
		ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).TextAlign(ui.Start)
		fn()
	})
}

// leadChip is one choice of a few: a hairline pill, the chosen one filled
// in the muted tone with its words in the foreground.
func leadChip(c *ui.Context, p *theme.Palette, label string, on bool, lead func()) ui.Element {
	b := ui.ButtonBase(c).Height(28).Padding(0, 10.5).Radius(8).AlignItems(ui.Center).Gap(6.5).Label(label).Shrink(0)
	border, fg, bg := p.Border, p.MutedForeground, ui.Transparent
	switch {
	case on:
		border, fg, bg = p.Foreground.Alpha(.55), p.Foreground, p.Muted.Alpha(.7)
	case b.Hovered():
		fg, bg = p.Foreground, p.Muted.Alpha(.4)
	}
	b.Border(1, border).Background(bg).Transition(colorFade(hoverDuration))
	if b.Pressed() {
		b.Scale(.97, .97)
	}
	b.Children(func() {
		if lead != nil {
			lead()
		}
		ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(fg).SingleLine()
	})
	return b
}
