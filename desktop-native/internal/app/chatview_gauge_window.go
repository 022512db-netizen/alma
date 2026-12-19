package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The context window, set from the gauge's card (Discord: xiaoyumuxi): the
// model's Context Window override (capabilityOverrides.contextWindow, as in
// Model Options), so it stays for every new chat on that model. On a Claude
// Code agent the server also hands it to Claude Code as its auto-compact
// window, so a CLI update that moves a model to 1M does not undo it.

// cvWinPresets are the windows offered; 0 is Auto (no override).
var cvWinPresets = []int{0, 200_000, 400_000, 1_000_000}

// cvWin is the card's view of the open model's override.
type cvWin struct {
	key      string // providerID:modelID it was read for
	loaded   bool   // a DB provider's model: the row shows
	override int
	busy     bool
	seq      int
}

// cvSplitModel is "provider:model" split at the first colon.
func cvSplitModel(key string) (pid, mid string, ok bool) {
	i := strings.IndexByte(key, ':')
	if i <= 0 || i == len(key)-1 {
		return "", "", false
	}
	return key[:i], key[i+1:], true
}

// cvModelOverride is a stored model's contextWindow override, 0 when none.
func cvModelOverride(m map[string]any) int {
	if o, ok := m["capabilityOverrides"].(map[string]any); ok {
		if n, ok := o["contextWindow"].(float64); ok && n > 0 {
			return int(n)
		}
	}
	return 0
}

// cvWithOverride is availableModels with mid's contextWindow override set
// to n (0 removes it); a model the list lacks gets a manual entry, as
// Model Options does.
func cvWithOverride(models []map[string]any, mid string, n int) []map[string]any {
	edit := func(m map[string]any) map[string]any {
		nm := map[string]any{}
		for k, v := range m {
			nm[k] = v
		}
		caps := map[string]any{}
		if o, ok := m["capabilityOverrides"].(map[string]any); ok {
			for k, v := range o {
				caps[k] = v
			}
		}
		if n > 0 {
			caps["contextWindow"] = float64(n)
		} else {
			delete(caps, "contextWindow")
		}
		if len(caps) > 0 {
			nm["capabilityOverrides"] = caps
		} else {
			nm["capabilityOverrides"] = nil
		}
		return nm
	}
	out := make([]map[string]any, 0, len(models)+1)
	found := false
	for _, m := range models {
		if provMID(m) == mid {
			m, found = edit(m), true
		}
		out = append(out, m)
	}
	if !found {
		out = append(out, edit(map[string]any{"id": mid, "name": mid, "isManual": true}))
	}
	return out
}

func cvFindProv(list []api.ProvConfig, id string) *api.ProvConfig {
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}

// cvWinLoad reads the open model's override once per model.
func (a *App) cvWinLoad(key string) {
	w := &a.cv.win
	if w.key == key || a.client == nil {
		return
	}
	*w = cvWin{key: key, seq: w.seq + 1}
	pid, mid, ok := cvSplitModel(key)
	if !ok {
		return
	}
	seq, cl := w.seq, a.client
	go func() {
		list, err := cl.ProvList(a.ctx)
		a.update(func() {
			if a.cv.win.seq != seq || err != nil {
				return
			}
			prov := cvFindProv(list, pid)
			if prov == nil || prov.PluginID != "" {
				return
			}
			a.cv.win.loaded = true
			for _, m := range prov.AvailableModels {
				if provMID(m) == mid {
					a.cv.win.override = cvModelOverride(m)
				}
			}
		})
	}()
}

// cvWinSave stores n as the open model's override and refetches the gauge.
func (a *App) cvWinSave(n int) {
	w := &a.cv.win
	pid, mid, ok := cvSplitModel(w.key)
	if !ok || w.busy || a.client == nil {
		return
	}
	prev := w.override
	w.busy, w.override = true, n
	w.seq++
	seq, key, cl, thread := w.seq, w.key, a.client, a.current
	go func() {
		err := func() error {
			list, err := cl.ProvList(a.ctx)
			if err != nil {
				return err
			}
			prov := cvFindProv(list, pid)
			if prov == nil {
				return errNoProvider
			}
			_, err = cl.ProvUpdateModels(a.ctx, pid, prov.Models, cvWithOverride(prov.AvailableModels, mid, n))
			return err
		}()
		a.update(func() {
			if a.cv.win.seq == seq {
				a.cv.win.busy = false
				if err != nil {
					a.cv.win.override = prev
					a.cv.gaugeErr, a.cv.gaugeNotice = i18n.T("settings.providersUi.saveOptionsFailed", "Failed to save model options"), false
				}
			}
			if err == nil {
				a.fetchContextUsage(thread, key)
				a.provModelsChanged()
			}
		})
	}()
}

type cvErr string

func (e cvErr) Error() string { return string(e) }

const errNoProvider = cvErr("provider not found")

// cvWinLabel is a preset's chip text.
func cvWinLabel(n int) string {
	switch {
	case n == 0:
		return i18n.T("chat.contextUsage.windowAuto", "Auto")
	case n >= 1_000_000 && n%1_000_000 == 0:
		return strings.TrimSuffix(fmtTokens(n), ".0M") + "M"
	case n%1000 == 0:
		return strings.TrimSuffix(fmtTokens(n), ".0K") + "K"
	}
	return fmtTokens(n)
}

// cvWinRow is the card's window row: a label, then Auto and the presets
// (plus the stored value when it is none of them) as chips.
func (a *App) cvWinRow(c *ui.Context, p *theme.Palette) {
	a.cvWinLoad(a.pickModel())
	w := &a.cv.win
	if !w.loaded {
		return
	}
	opts := cvWinPresets
	custom := w.override != 0
	for _, n := range cvWinPresets {
		if n == w.override {
			custom = false
		}
	}
	if custom {
		opts = append(append([]int{}, cvWinPresets...), w.override)
	}
	ui.Column(c).Gap(3.25).Children(func() {
		ui.Text(c, i18n.T("chat.contextUsage.window", "Context window")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
		ui.Row(c).Gap(3.25).Children(func() {
			for _, n := range opts {
				sel := n == w.override
				b := ui.ButtonBase(c.Key("cv-win-"+strconv.Itoa(n))).Height(20).Padding(0, 6.5, 0, 6.5).Radius(radiusMd).Justify(ui.Center).AlignItems(ui.Center).
					Label(cvWinLabel(n)).Disabled(w.busy)
				switch {
				case sel:
					b.Background(p.Muted)
				case b.Hovered() && !w.busy:
					b.Background(rowHover(p))
				}
				b.Transition(colorFade(hoverDuration))
				fg := p.MutedForeground
				if sel {
					fg = p.PopoverForeground
				}
				b.Children(func() {
					ui.Text(c, cvWinLabel(n)).FontSize(textXs).LineHeight(lhXs).FontWeight(500).FontFeatures("tnum").TextColor(fg)
				})
				if b.Clicked() && !sel {
					a.cvWinSave(n)
				}
			}
		})
	})
}
