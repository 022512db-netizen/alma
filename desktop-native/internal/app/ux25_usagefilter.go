package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Usage narrowed to one provider or one model, as T3Code's usage filter:
// a menu beside the period, its entries the providers and models the
// period's unfiltered stats have seen. Every card then counts only them
// (the server's providerId / modelId query).

// usSKey is the stats cache's key: the period, and the filter if any.
func usSKey(period, filter string) string {
	if filter == "" {
		return period
	}
	return period + "|" + filter
}

// usSParseFilter is the filter's provider and model ids.
func usSParseFilter(f string) (provider, model string) {
	switch {
	case strings.HasPrefix(f, "p:"):
		return f[2:], ""
	case strings.HasPrefix(f, "m:"):
		provider, model, _ = strings.Cut(f[2:], "\x00")
		return provider, model
	}
	return "", ""
}

// usSRemember adds the models an unfiltered answer counted to the menu's.
func usSRemember(st *usSState, rows []api.UsageByModel) {
	for _, r := range rows {
		seen := false
		for _, k := range st.known {
			if k.ProviderID == r.ProviderID && k.ModelID == r.ModelID {
				seen = true
				break
			}
		}
		if !seen {
			st.known = append(st.known, r)
		}
	}
}

// usSFilterOpts is the menu: All, then each provider followed by its
// models.
func usSFilterOpts(st *usSState) []selOpt {
	opts := []selOpt{{"", i18n.T("settings.usage.allModels", "All models")}}
	var provs []string
	names := map[string]string{}
	for _, k := range st.known {
		if _, ok := names[k.ProviderID]; !ok {
			provs = append(provs, k.ProviderID)
			names[k.ProviderID] = k.ProviderName
		}
	}
	for _, pid := range provs {
		name := names[pid]
		if name == "" {
			name = pid
		}
		if len(provs) > 1 {
			opts = append(opts, selOpt{"p:" + pid, name})
		}
		for _, k := range st.known {
			if k.ProviderID == pid {
				label := k.ModelID
				if len(provs) > 1 {
					label = name + " / " + k.ModelID
				}
				opts = append(opts, selOpt{"m:" + pid + "\x00" + k.ModelID, label})
			}
		}
	}
	return opts
}

// ux25UsageFilter draws the menu once there is more than one thing to
// pick between; a pick fetches the period's stats for it.
func (a *App) ux25UsageFilter(c *ui.Context, p *theme.Palette, st *usSState) {
	if len(st.known) < 2 && st.filter == "" {
		return
	}
	ui.Box(c.Key("usage-filter")).Width(200).Children(func() {
		if v, ok := a.sw.sSelect(c, p, "usage-filter", st.filter, usSFilterOpts(st)); ok && v != st.filter {
			st.filter = v
			a.usSFetchStats(st, st.period, false)
		}
	})
}
