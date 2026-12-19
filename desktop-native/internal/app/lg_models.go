package app

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Each unit picks its own model from its agent's list and its own thinking
// effort, as a board card does (Discord: jym): the list and the efforts are
// GET /api/herdr/models on this computer.

// lgAlmaEfforts are the efforts an Alma unit's chat takes (alma lead spawn --effort).
var lgAlmaEfforts = []string{"off", "low", "medium", "high", "xhigh", "max"}

// lgLaunch is what agent starts on here, asked once per agent; ok is false
// until it comes (and stays false when it can't be had).
func (a *App) lgLaunch(x *lgxState, agent string) (herdr.AgentLaunch, bool) {
	if l, ok := x.launches[agent]; ok {
		return l, true
	}
	if x.launchAsked[agent] || a.client == nil {
		return herdr.AgentLaunch{}, false
	}
	if x.launchAsked == nil {
		x.launchAsked = map[string]bool{}
	}
	x.launchAsked[agent] = true
	cl := a.client
	go func() {
		raw, err := cl.HerdrAgentModels(a.ctx, agent)
		if err != nil {
			return
		}
		l := herdr.ParseAgentLaunch(raw)
		a.update(func() {
			if x.launches == nil {
				x.launches = map[string]herdr.AgentLaunch{}
			}
			x.launches[agent] = l
		})
	}()
	return herdr.AgentLaunch{}, false
}

// lgModelPicker is a CLI agent's model as a searchable list that also takes
// a name as typed; false while the agent has no list, for a text field instead.
func (a *App) lgModelPicker(c *ui.Context, p *theme.Palette, x *lgxState, key, agent, value string, choose func(string)) bool {
	l, ok := a.lgLaunch(x, agent)
	if !ok || len(l.Models) == 0 {
		return false
	}
	if x.modelPick == nil {
		x.modelPick = map[string]*chModelPick{}
	}
	pk := x.modelPick[key]
	if pk == nil {
		pk = &chModelPick{}
		x.modelPick[key] = pk
	}
	a.agentModelSelect(c, p, key, pk, agent, value, bdModelOpts(l.Models), choose)
	return true
}

// lgEfforts are the efforts agent takes on model, "" (its default) first,
// plus value when it is none of them; nil when there is nothing to pick.
func (a *App) lgEfforts(x *lgxState, agent, model, value string) []string {
	var levels []string
	if agent == "alma" {
		levels = lgAlmaEfforts
	} else if l, ok := a.lgLaunch(x, agent); ok {
		levels = l.EffortsFor(model)
	}
	if len(levels) == 0 && value == "" {
		return nil
	}
	opts := append([]string{""}, levels...)
	if value != "" && !slices.Contains(opts, value) {
		opts = append(opts, value)
	}
	return opts
}

// lgEffortOK is whether effort still fits agent on model; unknown counts as fitting.
func (a *App) lgEffortOK(x *lgxState, agent, model, effort string) bool {
	if effort == "" {
		return true
	}
	if agent == "alma" {
		return slices.Contains(lgAlmaEfforts, effort)
	}
	l, ok := x.launches[agent]
	return !ok || slices.Contains(l.EffortsFor(model), effort)
}

// lgEffortRow is the effort chips for a unit, nothing when its agent has none.
func (a *App) lgEffortRow(c *ui.Context, p *theme.Palette, x *lgxState, agent, model, value string, choose func(string)) bool {
	opts := a.lgEfforts(x, agent, model, value)
	if opts == nil {
		return false
	}
	effortChips(c, p, opts, value, choose)
	return true
}
