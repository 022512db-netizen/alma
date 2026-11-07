package app

import "github.com/yetone/alma/desktop-native/internal/api"

// m2PaOrder is the order the runner sends an app's input values in: its
// placeholders' names.
func m2PaOrder(app api.QwPaApp) []string {
	out := make([]string, 0, len(app.Placeholders))
	for _, ph := range app.Placeholders {
		out = append(out, ph.Name)
	}
	return out
}

// m2PaOrderKeys puts the keys named in order first, in that order, and the
// rest after them as they were.
func m2PaOrderKeys(keys, order []string) []string {
	if len(order) == 0 {
		return keys
	}
	have := make(map[string]bool, len(keys))
	for _, k := range keys {
		have[k] = true
	}
	out := make([]string, 0, len(keys))
	seen := map[string]bool{}
	for _, k := range order {
		if have[k] && !seen[k] {
			out = append(out, k)
			seen[k] = true
		}
	}
	for _, k := range keys {
		if !seen[k] {
			out = append(out, k)
		}
	}
	return out
}
