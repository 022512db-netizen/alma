package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// n1TeamModelState is the Team page's AgentModelSelector state.
type n1TeamModelState struct {
	asked   bool
	loading bool
	models  []chModelOpt
	pick    chModelPick
}

// n1TeamMaxW is max-w-md (28rem).
const n1TeamMaxW = 28 * 13

// n1TeamDefaultModel is 0af7f614's DefaultModelSection: chat.defaultModel,
// the model a team-channel @alma answer and a background resume use when
// the thread has none. Automatic clears it ("").
func (a *App) n1TeamDefaultModel(c *ui.Context, p *theme.Palette, last bool) {
	T := i18n.T
	st := &a.n1.team
	if !st.asked && a.client != nil {
		st.asked, st.loading = true, true
		a.chFetchModels(func(opts []chModelOpt) { st.models, st.loading = opts, false })
	}
	body := func() {
		ui.Column(c).MaxWidth(n1TeamMaxW).Children(func() { a.n1TeamModelCombo(c, p, st) })
		ui.Text(c, T("team.settings.defaultModelHint", "")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).
			TextAlign(ui.Start).Margin(sgFieldY, 0, 0, 0)
	}
	teamSection(c.Key("n1-s-defmodel"), p, last, T("team.settings.defaultModel", "Default model"), "", nil, body)
}

// n1TeamModelCombo is AgentModelSelector without the effort select (the
// Team page passes no reasoningEffort): the "Automatic" placeholder under
// Defaults, the ready providers' models, and an Unavailable entry for a
// stored model that is gone.
func (a *App) n1TeamModelCombo(c *ui.Context, p *theme.Palette, st *n1TeamModelState) {
	T := i18n.T
	auto := T("team.settings.defaultModelAutomatic", "Automatic")
	opts := []chModelOpt{{value: agInherit, label: auto, providerName: T("settings.agents.modelDefaultsGroup", "Defaults")}}
	opts = append(opts, st.models...)
	value := strings.TrimSpace(a.sw.str("chat.defaultModel"))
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
		b := ui.ButtonBase(c.Key("n1-tm-loading")).Height(swControlH).Padding(0, sgInputPadX).Gap(sgIconX).Radius(swCardRadius).AlignItems(ui.Center).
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
	display := auto
	if picked != nil {
		display = picked.label
	}
	trig := ui.ButtonBase(c.Key("n1-tm-trigger")).Height(swControlH).Padding(0, sgInputPadX).Gap(sgIconX).Radius(swCardRadius).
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
	a.modelTip(c, p, trig, "team", picked, pk.open) // model_tip.go
	a.chModelPopover(c, p, pk, trig, opts, effective, T("settings.agents.searchModels", "Search models..."), T("settings.agents.noModels", "No models found"),
		func(v string) {
			if v == agInherit {
				v = ""
			}
			a.sw.set("chat.defaultModel", v)
		})
}
