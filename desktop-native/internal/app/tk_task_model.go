package app

import "strings"

// tkTaskModelLabel is the Task card's "model · effort" after the run time:
// the model a subagent actually got, which may not be the one its caller
// named (Discord: xiaoyumuxi). The name is the model list's, else the id
// without its provider; no effort means the provider's default.
func (a *App) tkTaskModelLabel(model, effort string) string {
	model = strings.TrimSpace(model)
	if model == "" {
		return ""
	}
	name := model
	if m := a.cmpModel(model); m != nil {
		name = cmpModelLabel(m)
	} else if _, id, ok := strings.Cut(model, ":"); ok && id != "" {
		name = id
	}
	if e := strings.TrimSpace(effort); e != "" {
		name += " · " + e
	}
	return name
}
