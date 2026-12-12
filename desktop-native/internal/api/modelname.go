package api

import "strings"

// ModelDisplayName is the name a picker shows for a model of GET
// /api/models: name as the server lists it, or the model id in place of a
// blank one or of a name that is only the " · <source>" half. A Magpie
// routing group with no name of its own reached Alma as " · routing
// group", three groups as three identical rows (X: @Orz_C). A group shows
// its own id ("fast" of group/fast) before "· routing group". Mirrors
// electron/model-display-name.ts, which the server applies too; this
// covers a server from before it.
func ModelDisplayName(name, id string) string {
	n := strings.TrimSpace(name)
	if n == "" {
		return id
	}
	rest, ok := strings.CutPrefix(n, "·")
	if !ok {
		return n
	}
	source := strings.TrimSpace(rest)
	if source == "" {
		return id
	}
	base := id
	if slash := strings.LastIndex(id, "/"); strings.EqualFold(source, "routing group") && slash >= 0 && slash < len(id)-1 {
		base = id[slash+1:]
	}
	return base + " · " + source
}
