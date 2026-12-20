package herdr

// Topology deltas on /ws/herdr?delta=1 (snapshotDelta.ts): a client that
// asks for deltas gets the whole snapshot first, then only the list entries
// and top-level fields that changed, numbered by seq. Anything that breaks
// the chain (a skipped frame, herdr going offline, a reconnect) is followed
// by a whole snapshot again. The native app applies them in
// desktop-native/internal/herdr/delta.go.

import (
	"bytes"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// deltaListKey is DELTA_LISTS: the lists sent entry by entry, and the field
// naming each entry.
func deltaListKey(list string) string {
	switch list {
	case "workspaces":
		return "workspace_id"
	case "tabs":
		return "tab_id"
	case "panes":
		return "pane_id"
	case "layouts":
		return "tab_id"
	case "agents":
		return "pane_id"
	}
	return ""
}

// deltaIDs is idsOf: the ids of a list in order; false when an entry has
// no id or one repeats.
func deltaIDs(list []any, key string) ([]string, bool) {
	ids := make([]string, 0, len(list))
	seen := make(map[string]bool, len(list))
	for _, item := range list {
		o, ok := item.(*jsonx.Object)
		if !ok {
			return nil, false
		}
		id, ok := o.Val(key).(string)
		if !ok || seen[id] {
			return nil, false
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids, true
}

func sameIDs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// DiffSnapshot is diffSnapshot: what turns prev into next, as the message
// fields set, unset and lists; nil when nothing changed.
func DiffSnapshot(prev, next *jsonx.Object) *jsonx.Object {
	if pe, ne := snapEncOf(prev), snapEncOf(next); pe != nil && ne != nil {
		return diffEncoded(pe, ne)
	}
	return diffMarshalled(prev, next)
}

// diffMarshalled is DiffSnapshot for snapshots with no kept encoding.
func diffMarshalled(prev, next *jsonx.Object) *jsonx.Object {
	set := jsonx.NewObject()
	unset := []any{}
	lists := jsonx.NewObject()
	for _, k := range prev.Keys() {
		if !next.Has(k) {
			unset = append(unset, k)
		}
	}
	for _, k := range next.Keys() {
		value := next.Val(k)
		before, had := prev.Get(k)
		if idKey := deltaListKey(k); idKey != "" {
			nl, okN := value.([]any)
			pl, okP := before.([]any)
			if okN && okP {
				nextIDs, okN := deltaIDs(nl, idKey)
				prevIDs, okP := deltaIDs(pl, idKey)
				if okN && okP {
					old := make(map[string]string, len(pl))
					for i, item := range pl {
						old[prevIDs[i]] = jsonx.MarshalString(item)
					}
					upsert := []any{}
					for i, item := range nl {
						if was, ok := old[nextIDs[i]]; !ok || was != jsonx.MarshalString(item) {
							upsert = append(upsert, item)
						}
					}
					keep := make(map[string]bool, len(nextIDs))
					for _, id := range nextIDs {
						keep[id] = true
					}
					remove := []any{}
					for _, id := range prevIDs {
						if !keep[id] {
							remove = append(remove, id)
						}
					}
					d := jsonx.NewObject()
					if len(upsert) > 0 {
						d.Set("upsert", upsert)
					}
					if len(remove) > 0 {
						d.Set("remove", remove)
					}
					if !sameIDs(prevIDs, nextIDs) {
						order := make([]any, len(nextIDs))
						for i, id := range nextIDs {
							order[i] = id
						}
						d.Set("order", order)
					}
					if d.Len() > 0 {
						lists.Set(k, d)
					}
					continue
				}
			}
		}
		if !had || jsonx.MarshalString(value) != jsonx.MarshalString(before) {
			set.Set(k, value)
		}
	}
	delta := jsonx.NewObject()
	if set.Len() > 0 {
		delta.Set("set", set)
	}
	if len(unset) > 0 {
		delta.Set("unset", unset)
	}
	if lists.Len() > 0 {
		delta.Set("lists", lists)
	}
	if delta.Len() == 0 {
		return nil
	}
	return delta
}

// diffEncoded is DiffSnapshot for two snapshots whose JSON is kept: the
// same answer, comparing the bytes already written instead of marshalling
// both again.
func diffEncoded(pe, ne *snapEnc) *jsonx.Object {
	if bytes.Equal(pe.b, ne.b) {
		return nil
	}
	prev, next := pe.snap, ne.snap
	set := jsonx.NewObject()
	unset := []any{}
	lists := jsonx.NewObject()
	for _, k := range prev.Keys() {
		if !next.Has(k) {
			unset = append(unset, k)
		}
	}
	for _, k := range next.Keys() {
		value := next.Val(k)
		if nl, pl := ne.lists[k], pe.lists[k]; nl != nil && pl != nil {
			items := value.([]any)
			upsert := []any{}
			same := sameIDs(pl.ids, nl.ids)
			if same {
				for i := range nl.items {
					if !bytes.Equal(pe.at(pl.items[i]), ne.at(nl.items[i])) {
						upsert = append(upsert, items[i])
					}
				}
			} else {
				old := make(map[string]span, len(pl.ids))
				for i, id := range pl.ids {
					old[id] = pl.items[i]
				}
				for i, id := range nl.ids {
					if was, ok := old[id]; !ok || !bytes.Equal(pe.at(was), ne.at(nl.items[i])) {
						upsert = append(upsert, items[i])
					}
				}
			}
			d := jsonx.NewObject()
			if len(upsert) > 0 {
				d.Set("upsert", upsert)
			}
			if !same {
				keep := make(map[string]bool, len(nl.ids))
				for _, id := range nl.ids {
					keep[id] = true
				}
				remove := []any{}
				for _, id := range pl.ids {
					if !keep[id] {
						remove = append(remove, id)
					}
				}
				if len(remove) > 0 {
					d.Set("remove", remove)
				}
				order := make([]any, len(nl.ids))
				for i, id := range nl.ids {
					order[i] = id
				}
				d.Set("order", order)
			}
			if d.Len() > 0 {
				lists.Set(k, d)
			}
			continue
		}
		was, had := pe.vals[k]
		if !had || !bytes.Equal(pe.at(was), ne.at(ne.vals[k])) {
			set.Set(k, value)
		}
	}
	delta := jsonx.NewObject()
	if set.Len() > 0 {
		delta.Set("set", set)
	}
	if len(unset) > 0 {
		delta.Set("unset", unset)
	}
	if lists.Len() > 0 {
		delta.Set("lists", lists)
	}
	if delta.Len() == 0 {
		return nil
	}
	return delta
}

// ApplySnapshotDelta is applySnapshotDelta: prev with delta (its set,
// unset and lists) applied, as a new object; nil when it doesn't fit (the
// caller asks for a whole snapshot).
func ApplySnapshotDelta(prev, delta *jsonx.Object) *jsonx.Object {
	next := prev.Clone()
	for _, k := range asAnyList(delta.Val("unset")) {
		next.Delete(jsonx.ToString(k))
	}
	if set := objOf(delta.Val("set")); set != nil {
		for _, k := range set.Keys() {
			next.Set(k, set.Val(k))
		}
	}
	lists := objOf(delta.Val("lists"))
	if lists == nil {
		return next
	}
	for _, k := range lists.Keys() {
		d := lists.Val(k)
		idKey := deltaListKey(k)
		before, ok := prev.Val(k).([]any)
		if idKey == "" || !ok {
			return nil
		}
		ids, ok := deltaIDs(before, idKey)
		if !ok {
			return nil
		}
		byID := make(map[string]any, len(before))
		for i, item := range before {
			byID[ids[i]] = item
		}
		for _, id := range asAnyList(ccGet(d, "remove")) {
			if s, ok := id.(string); ok {
				delete(byID, s)
			}
		}
		for _, item := range asAnyList(ccGet(d, "upsert")) {
			id, ok := ccGet(item, idKey).(string)
			if !ok {
				return nil
			}
			byID[id] = item
		}
		var order []any
		if o := ccGet(d, "order"); o != nil {
			order = asAnyList(o)
		} else {
			for _, id := range ids {
				if _, ok := byID[id]; ok {
					order = append(order, id)
				}
			}
		}
		// Every entry placed exactly once: a new one needs an order naming it.
		if len(order) != len(byID) {
			return nil
		}
		list := make([]any, 0, len(order))
		placed := make(map[string]bool, len(order))
		for _, v := range order {
			id, ok := v.(string)
			if !ok || placed[id] {
				return nil
			}
			item, ok := byID[id]
			if !ok {
				return nil
			}
			placed[id] = true
			list = append(list, item)
		}
		next.Set(k, list)
	}
	return next
}

// SnapshotSender is snapshotSender, the server's side for one socket:
// send sends a message, or returns false when it skipped it (the socket
// is backed up). Snapshots after the first go out as deltas against the
// last one sent; a skipped one, or herdr going offline, makes the next one
// whole again. Not safe for concurrent use: one socket's messages in turn.
func SnapshotSender(send func(msg *jsonx.Object) bool) func(msg *jsonx.Object) {
	var sent *jsonx.Object
	seq := 0
	return func(msg *jsonx.Object) {
		typ := msg.Val("type")
		if typ == "herdr" {
			sent = nil
		}
		next, isObj := msg.Val("snapshot").(*jsonx.Object)
		if typ != "snapshot" || !isObj {
			send(msg)
			return
		}
		var delta *jsonx.Object
		if sent != nil {
			if delta = DiffSnapshot(sent, next); delta == nil {
				return
			}
		}
		seq++
		var out *jsonx.Object
		if delta != nil {
			out = obj("type", "snapshot_delta", "seq", float64(seq))
			for _, k := range delta.Keys() {
				out.Set(k, delta.Val(k))
			}
		} else {
			out = obj("type", "snapshot", "snapshot", next, "seq", float64(seq))
		}
		if send(out) {
			sent = next
		} else {
			sent = nil
		}
	}
}
