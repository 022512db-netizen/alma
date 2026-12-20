package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ImageGenSettings.tsx: one Card with the image model Select (Auto plus
// the models GET /api/image/models finds) and its status lines.

func init() { settingsPages["imageGen"] = (*App).settingsImageGen }

type igState struct {
	asked   bool
	loading bool
	data    *api.ImageModels
	err     error
	provs   []api.ProvConfig
	adding  bool
	addErr  string
}

const igAuto = "__auto__"

// igLoad is the useSWR(['image-models']) fetch, once per window.
func (a *App) igLoad(st *igState) {
	if st.asked || a.client == nil {
		return
	}
	st.asked, st.loading = true, true
	client := a.client
	go func() {
		d, err := client.ImageGenModels(a.ctx)
		provs, _ := client.ProvList(a.ctx)
		a.update(func() { st.loading, st.data, st.err, st.provs = false, d, err, provs })
	}()
}

// igAddOptions are the enabled chat models that could draw but are not in
// the image list yet: a model added by hand to a provider is a chat model
// until it is marked as one that outputs images (Discord: fan). Google's
// image list is the API's own, ACP agents and plugins bring their own.
func igAddOptions(provs []api.ProvConfig, have []api.ImageModel) []selOpt {
	in := map[string]bool{}
	for _, m := range have {
		in[m.Value] = true
	}
	var out []selOpt
	for _, p := range provs {
		if !p.Enabled || p.ID == "" || p.Type == "google" || p.Type == "acp" || p.PluginID != "" {
			continue
		}
		name := p.Name
		if name == "" {
			name = p.Type
		}
		for _, id := range p.Models {
			v := p.ID + ":" + id
			if id == "" || in[v] {
				continue
			}
			in[v] = true
			out = append(out, selOpt{v, id + " · " + name})
		}
	}
	return out
}

// igMarkImage is the provider's model list with mid marked as outputting
// images (the Image output switch in its model options), as a manual entry
// when the stored list lacks it so a refetch keeps it.
func igMarkImage(avail []map[string]any, mid string) []map[string]any {
	out := make([]map[string]any, 0, len(avail)+1)
	found := false
	for _, m := range avail {
		if provMID(m) == mid {
			nm := provCopyMap(m)
			over, _ := nm["capabilityOverrides"].(map[string]any)
			over = provCopyMap(over)
			over["imageOutput"] = true
			nm["capabilityOverrides"] = over
			m, found = nm, true
		}
		out = append(out, m)
	}
	if !found {
		out = append(out, map[string]any{"id": mid, "name": mid, "isManual": true, "capabilityOverrides": map[string]any{"imageOutput": true}})
	}
	return out
}

// igAdd marks v ("providerId:modelId") as an image model and picks it.
func (a *App) igAdd(st *igState, v string) {
	pid, mid, ok := strings.Cut(v, ":")
	if !ok || a.client == nil {
		return
	}
	var prov *api.ProvConfig
	for i := range st.provs {
		if st.provs[i].ID == pid {
			prov = &st.provs[i]
		}
	}
	if prov == nil {
		return
	}
	updated := igMarkImage(prov.AvailableModels, mid)
	models := prov.Models
	client := a.client
	st.adding, st.addErr = true, ""
	go func() {
		_, err := client.ProvUpdateModels(a.ctx, pid, models, updated)
		a.update(func() {
			st.adding = false
			if err != nil {
				st.addErr = i18n.T("settings.imageGen.addModelFailed", "Could not add the model.")
				return
			}
			a.sw.set("imageGen.model", v)
			st.asked = false
			a.igLoad(st)
			a.provModelsChanged()
		})
	}()
}

func (a *App) settingsImageGen(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := pageState[igState](s, "imageGen")
	a.igLoad(st)
	T := i18n.T
	current := s.str("imageGen.model")
	var models []api.ImageModel
	best := ""
	if st.data != nil {
		models = st.data.Models
		if st.data.Best != nil {
			best = *st.data.Best
		}
	}
	noModels := !st.loading && st.err == nil && len(models) == 0
	sgStack(c, func() {
		sCard(c.Key("image-gen"), p, func() {
			sH3(c, p, T("settings.imageGen.title", "Image Generation"), 0)
			sStack(c, sgStackY, func() {
				ui.Column(c).Children(func() {
					sFieldLabel(c, p, T("settings.imageGen.model", "Model"))
					auto := T("settings.imageGen.auto", "Auto")
					if best != "" {
						auto += " · " + best
					}
					opts := []selOpt{{igAuto, auto}}
					known := false
					for _, m := range models {
						opts = append(opts, selOpt{m.Value, m.Label})
						known = known || m.Value == current
					}
					val := current
					if val == "" {
						val = igAuto
					}
					if v, ok := s.sSelect(c, p, "image-gen-model", val, opts); ok {
						if v == igAuto {
							v = ""
						}
						s.set("imageGen.model", v)
					}
					line := func(fn func()) {
						ui.Row(c).Margin(sgHintY, 0, 0, 0).Gap(sgIconX).AlignItems(ui.Center).Children(fn)
					}
					if add := igAddOptions(st.provs, models); !st.loading && st.err == nil && len(add) > 0 {
						ui.Row(c).Margin(sgHintY, 0, 0, 0).Children(func() {
							opts := append([]selOpt{{"", T("settings.imageGen.addModel", "Add a model…")}}, add...)
							if v, ok := s.sSelect(c, p, "image-gen-add", "", opts); ok && v != "" && !st.adding {
								a.igAdd(st, v)
							}
						})
					}
					if st.addErr != "" {
						sDesc(c, p, st.addErr, 0).TextColor(p.Destructive).Margin(sgHintY, 0, 0, 0)
					}
					if st.loading {
						line(func() {
							spin := ui.Icon(c, siLoaderCircle).Size(9.75, 9.75).TextColor(p.MutedForeground)
							spin.Rotate(spinDeg(spin, "spin", time.Second))
							sDesc(c, p, T("settings.imageGen.loading", "Loading models..."), 0)
						})
					}
					if noModels {
						sDesc(c, p, T("settings.imageGen.noProvider", ""), 0).TextColor(p.Destructive).Margin(sgHintY, 0, 0, 0)
					}
					if st.err != nil {
						sDesc(c, p, T("settings.imageGen.loadError", ""), 0).TextColor(p.Destructive).Margin(sgHintY, 0, 0, 0)
					}
					if current != "" && len(models) > 0 && !known {
						sDesc(c, p, T("settings.imageGen.unavailable", "")+" "+current, 0).TextColor(ui.Hex("#c8a986")).Margin(sgHintY, 0, 0, 0)
					}
					sDesc(c, p, T("settings.imageGen.description", ""), 0).Margin(sgHintY, 0, 0, 0)
				})
			})
		})
	})
}
