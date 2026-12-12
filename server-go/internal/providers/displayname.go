package providers

import "strings"

// modelDisplayName is electron/model-display-name.ts modelDisplayName: the
// name GET /api/models gives a stored model. Magpie writes each model's
// name as its label, "<name> · <source>"; a routing group with no name of
// its own came out as " · routing group", so three groups were three
// identical rows (X: @Orz_C). A blank name, or only the " · <source>"
// half, gets the id in its place: the group's own id ("fast" of
// group/fast) before "· routing group", the whole id otherwise.
func modelDisplayName(name any, id string) string {
	s, _ := name.(string)
	n := strings.TrimSpace(s)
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
