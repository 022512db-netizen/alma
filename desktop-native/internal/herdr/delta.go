package herdr

// Topology deltas on /ws/herdr?delta=1 (electron/herdr/snapshotDelta.ts):
// after one whole snapshot, the server sends only the list entries and
// top-level fields that changed, numbered by seq. A delta that doesn't fit
// what is held here makes the store redial for a whole snapshot.

// deltaLists are the lists sent entry by entry, and the field naming each entry.
var deltaLists = map[string]string{
	"workspaces": "workspace_id",
	"tabs":       "tab_id",
	"panes":      "pane_id",
	"layouts":    "tab_id",
	"agents":     "pane_id",
}

// listIDs is the ids of a list in order; false when an entry has none or one repeats.
func listIDs(list []any, key string) ([]string, bool) {
	ids := make([]string, 0, len(list))
	seen := make(map[string]bool, len(list))
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, false
		}
		id, ok := m[key].(string)
		if !ok || seen[id] {
			return nil, false
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids, true
}

func stringList(v any) ([]string, bool) {
	list, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, x := range list {
		s, ok := x.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// applySnapshotDelta is prev with the delta message d applied, as a new map
// (prev is left as it was); false when it doesn't fit.
func applySnapshotDelta(prev, d map[string]any) (map[string]any, bool) {
	next := make(map[string]any, len(prev))
	for k, v := range prev {
		next[k] = v
	}
	if unset, ok := d["unset"]; ok {
		keys, ok := stringList(unset)
		if !ok {
			return nil, false
		}
		for _, k := range keys {
			delete(next, k)
		}
	}
	if set, ok := d["set"]; ok {
		m, ok := set.(map[string]any)
		if !ok {
			return nil, false
		}
		for k, v := range m {
			next[k] = v
		}
	}
	lists, _ := d["lists"].(map[string]any)
	for key, raw := range lists {
		ld, ok := raw.(map[string]any)
		idKey := deltaLists[key]
		before, isList := prev[key].([]any)
		if !ok || idKey == "" || !isList {
			return nil, false
		}
		ids, ok := listIDs(before, idKey)
		if !ok {
			return nil, false
		}
		byID := make(map[string]any, len(before))
		for i, item := range before {
			byID[ids[i]] = item
		}
		if r, ok := ld["remove"]; ok {
			gone, ok := stringList(r)
			if !ok {
				return nil, false
			}
			for _, id := range gone {
				delete(byID, id)
			}
		}
		if u, ok := ld["upsert"]; ok {
			items, ok := u.([]any)
			if !ok {
				return nil, false
			}
			for _, item := range items {
				m, _ := item.(map[string]any)
				id, ok := m[idKey].(string)
				if !ok {
					return nil, false
				}
				byID[id] = item
			}
		}
		var order []string
		if o, ok := ld["order"]; ok {
			if order, ok = stringList(o); !ok {
				return nil, false
			}
		} else {
			for _, id := range ids {
				if _, ok := byID[id]; ok {
					order = append(order, id)
				}
			}
		}
		// Every entry placed exactly once: a new one needs an order naming it.
		if len(order) != len(byID) {
			return nil, false
		}
		list := make([]any, 0, len(order))
		placed := make(map[string]bool, len(order))
		for _, id := range order {
			item, ok := byID[id]
			if !ok || placed[id] {
				return nil, false
			}
			placed[id] = true
			list = append(list, item)
		}
		next[key] = list
	}
	return next, true
}
