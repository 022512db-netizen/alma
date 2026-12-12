package threadshttp

import (
	"database/sql"
	"errors"
	"log"
	"os"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G458: a settled thread whose activePath holds two members of one slot,
// or entries whose message row is gone (beside rows that exist), is read
// in Go. Node's getThreadWithMessages makes two repairs in its read's
// transaction, after the settled audit (which cannot extend such a path):
//
//  1. the slot dedupe: the last member of each slot stays, {...metadata,
//     activePath} written (updateThread's guard refuses the entries with
//     no row there and then);
//  2. the dangling-entry drop: {...currentMeta, activePath: the entries
//     with a row, _activePathRebuilt: false}, so the next read runs the
//     one-time tree migration.
//
// The read answers the healed path. A thread with an orphan row (the
// re-parent between the two) stays Node's. Kill switch
// ALMA_NODE_PATH_HEAL=1: such a read is Node's, as before.

// pathHealOn is G458's kill switch.
func pathHealOn() bool { return os.Getenv("ALMA_NODE_PATH_HEAL") != "1" }

// pathHeal is healPath's plan: the stored path, the path deduped by slot,
// and the deduped entries that have a row.
type pathHeal struct {
	path, deduped, kept []string
}

// planPathHeal reads whether thread id is G458's: a settled, rebuilt
// thread with message rows, no orphan row, a path of strings the audit
// leaves alone, and a duplicate slot member or a dangling entry in it.
func planPathHeal(tx dbtx, id string) (*pathHeal, error) {
	if !pathHealOn() {
		return nil, nil
	}
	t, err := threadsTable.One(tx, `WHERE "id" = ?`, id)
	if err != nil || t == nil || jsonx.Truthy(t.Val("isGenerating")) {
		return nil, err
	}
	if good, err := rawMetadataOK(tx, id); err != nil || !good {
		return nil, err
	}
	meta, isObj := jsonx.AsObject(t.Val("metadata"))
	if !isObj || !jsonx.Truthy(meta.Val("_activePathRebuilt")) {
		return nil, nil
	}
	raw, isArr := meta.Val("activePath").([]any)
	if !isArr || len(raw) == 0 {
		return nil, nil
	}
	path := make([]string, len(raw))
	for i, v := range raw {
		s, isStr := v.(string)
		if !isStr {
			return nil, nil
		}
		path[i] = s
	}
	all, err := lightRows(tx, id)
	if err != nil || len(all) == 0 {
		if errors.Is(err, errDefer) {
			err = nil // the read says why
		}
		return nil, err
	}
	byID := make(map[string]lightRow, len(all))
	for _, m := range all {
		byID[m.id] = m
	}
	for _, m := range all {
		if m.parentTool == "" && m.parent != "" {
			if _, ok := byID[m.parent]; !ok {
				return nil, nil // the orphan re-parent is Node's
			}
		}
	}
	if ext, err := auditExtends(all, path); err != nil || ext {
		return nil, nil
	}
	// The dedupe: the last index of each slot; an entry with no row stays.
	last := map[string]int{}
	for i, mid := range path {
		if m, ok := byID[mid]; ok {
			last[m.slotKey()] = i
		}
	}
	h := &pathHeal{path: path}
	for i, mid := range path {
		if m, ok := byID[mid]; !ok || last[m.slotKey()] == i {
			h.deduped = append(h.deduped, mid)
		}
	}
	for _, mid := range h.deduped {
		if _, ok := byID[mid]; ok {
			h.kept = append(h.kept, mid)
		}
	}
	if len(h.deduped) == len(path) && len(h.kept) == len(path) {
		return nil, nil
	}
	return h, nil
}

// healPath makes Node's two writes for thread id, planned again inside tx.
func healPath(tx *sql.Tx, id string) error {
	h, err := planPathHeal(tx, id)
	if err != nil {
		return err
	}
	if h == nil {
		return deferWhy("path heal changed before the write")
	}
	write := func(set func(*jsonx.Object)) error {
		meta := jsonx.NewObject()
		set(meta)
		upd := jsonx.NewObject()
		upd.Set("metadata", meta)
		row, err := updateRow(tx, id, upd, true)
		if err == nil && row == nil {
			err = deferWhy("thread gone during the path heal")
		}
		return err
	}
	if len(h.deduped) != len(h.path) {
		log.Printf("[getThreadWithMessages] Removed %d duplicate slot member(s) from activePath for thread %s", len(h.path)-len(h.deduped), id)
		if err := write(func(m *jsonx.Object) { m.Set("activePath", strs(h.deduped)) }); err != nil {
			return err
		}
	}
	if len(h.kept) != len(h.deduped) {
		kept := make(map[string]bool, len(h.kept))
		for _, mid := range h.kept {
			kept[mid] = true
		}
		var dropped []string
		for _, mid := range h.deduped {
			if !kept[mid] {
				dropped = append(dropped, mid)
			}
		}
		entries := "entries"
		if len(dropped) == 1 {
			entries = "entry"
		}
		shown := strings.Join(dropped[:min(3, len(dropped))], ", ")
		if len(dropped) > 3 {
			shown += ", …"
		}
		log.Printf("[getThreadWithMessages] Thread %s: dropped %d activePath %s with no message row (%s)", id, len(dropped), entries, shown)
		if err := write(func(m *jsonx.Object) {
			m.Set("activePath", strs(h.kept))
			m.Set("_activePathRebuilt", false)
		}); err != nil {
			return err
		}
	}
	return nil
}

func strs(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}
