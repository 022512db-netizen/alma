package app

import (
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
		a.update(func() { st.loading, st.data, st.err = false, d, err })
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
	ui.Column(c).Gap(19.5).Children(func() {
		sCard(c.Key("image-gen"), p, func() {
			sH3(c, p, T("settings.imageGen.title", "Image Generation"), 13)
			sStack(c, 13, func() {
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
						ui.Row(c).Margin(6.5, 0, 0, 0).Gap(4.875).AlignItems(ui.Center).Children(fn)
					}
					if st.loading {
						line(func() {
							spin := ui.Icon(c, siLoaderCircle).Size(9.75, 9.75).TextColor(p.MutedForeground)
							spin.Rotate(spin.Loop("spin", time.Second, ui.Linear) * 360)
							sDesc(c, p, T("settings.imageGen.loading", "Loading models..."), 0)
						})
					}
					if noModels {
						sDesc(c, p, T("settings.imageGen.noProvider", ""), 0).TextColor(p.Destructive).Margin(6.5, 0, 0, 0)
					}
					if st.err != nil {
						sDesc(c, p, T("settings.imageGen.loadError", ""), 0).TextColor(p.Destructive).Margin(6.5, 0, 0, 0)
					}
					if current != "" && len(models) > 0 && !known {
						sDesc(c, p, T("settings.imageGen.unavailable", "")+" "+current, 0).TextColor(ui.Hex("#f59e0b")).Margin(6.5, 0, 0, 0)
					}
					sDesc(c, p, T("settings.imageGen.description", ""), 0).Margin(6.5, 0, 0, 0)
				})
			})
		})
	})
}
