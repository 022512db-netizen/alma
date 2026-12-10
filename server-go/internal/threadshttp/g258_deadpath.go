package threadshttp

import (
	"database/sql"
	"log"
	"os"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G258: a thread with no message rows whose activePath still names
// messages (all of them gone; on a long-used install, over a thousand old
// threads) is read in Go. Node's getThreadWithMessages writes, in its one
// transaction:
//
//  1. without _activePathRebuilt, the one-time migration {...metadata,
//     activePath, _activePathRebuilt: true}; the tree has no root, so the
//     stored path is written back and updateThread's guard refuses every
//     entry (activePath []);
//  2. the dangling-entry drop: {...currentMeta, activePath: [],
//     _activePathRebuilt: false}, with its console.warn;
//  3. on a full read, the chronology refresh.
//
// The read then answers that state (messages [], _activePathRebuilt false),
// and the next read is migrateEmptyPath's. Kill switch
// ALMA_NODE_DEAD_PATH=1: such a read is Node's, as before.

// deadPath is repairDeadPath's condition: a settled thread whose metadata
// is an object with a non-empty activePath of strings, and no message
// rows. rebuilt is its _activePathRebuilt.
func deadPath(tx dbtx, id string) (path []string, rebuilt, ok bool, err error) {
	if os.Getenv("ALMA_NODE_DEAD_PATH") == "1" {
		return nil, false, false, nil
	}
	t, err := threadsTable.One(tx, `WHERE "id" = ?`, id)
	if err != nil || t == nil || jsonx.Truthy(t.Val("isGenerating")) {
		return nil, false, false, err
	}
	if good, err := rawMetadataOK(tx, id); err != nil || !good {
		return nil, false, false, err
	}
	meta, isObj := jsonx.AsObject(t.Val("metadata"))
	if !isObj {
		return nil, false, false, nil
	}
	raw, isArr := meta.Val("activePath").([]any)
	if !isArr || len(raw) == 0 {
		return nil, false, false, nil
	}
	path = make([]string, len(raw))
	for i, v := range raw {
		s, isStr := v.(string)
		if !isStr {
			return nil, false, false, nil
		}
		path[i] = s
	}
	rebuilt = jsonx.Truthy(meta.Val("_activePathRebuilt"))
	if !rebuilt && !PathMigrateEnabled() {
		return nil, false, false, nil
	}
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM "chat_messages" WHERE "thread_id" = ?`, id).Scan(&n); err != nil || n > 0 {
		return nil, false, false, err
	}
	return path, rebuilt, true, nil
}

// repairDeadPath writes Node's repairs of a deadPath thread (refresh: the
// chronology refresh too, which a windowed read skips). synced is the row
// getThread broadcasts as thread_updated, when the chronology changed.
func repairDeadPath(tx *sql.Tx, id string, refresh bool) (synced *jsonx.Object, err error) {
	path, rebuilt, ok, err := deadPath(tx, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, deferWhy("dead path changed before the write")
	}
	if !rebuilt {
		t, err := threadsTable.One(tx, `WHERE "id" = ?`, id)
		if err != nil || t == nil {
			if err == nil {
				err = deferWhy("thread gone during the dead path repair")
			}
			return nil, err
		}
		meta, _ := jsonx.AsObject(t.Val("metadata"))
		stored := make([]any, len(path))
		for i, s := range path {
			stored[i] = s
		}
		next := meta.Clone()
		next.Set("activePath", stored)
		next.Set("_activePathRebuilt", true)
		upd := jsonx.NewObject()
		upd.Set("metadata", next)
		if _, err := updateRow(tx, id, upd, true); err != nil {
			return nil, err
		}
	}
	entries := "entries"
	if len(path) == 1 {
		entries = "entry"
	}
	shown := strings.Join(path[:min(3, len(path))], ", ")
	if len(path) > 3 {
		shown += ", …"
	}
	log.Printf("[getThreadWithMessages] Thread %s: dropped %d activePath %s with no message row (%s)", id, len(path), entries, shown)
	heal := jsonx.NewObject()
	heal.Set("activePath", []any{})
	heal.Set("_activePathRebuilt", false)
	upd := jsonx.NewObject()
	upd.Set("metadata", heal)
	row, err := updateRow(tx, id, upd, true)
	if err != nil || row == nil {
		if err == nil {
			err = deferWhy("thread gone during the dead path repair")
		}
		return nil, err
	}
	if !refresh {
		return nil, nil
	}
	cur, isObj := jsonx.AsObject(row.Val("metadata"))
	if !isObj {
		return nil, deferWhy("metadata not an object after the dead path repair")
	}
	chron, err := chronology(nil)
	if err != nil {
		return nil, err
	}
	if prev, had := cur.Get("chronology"); had && string(jsonx.Marshal(prev)) == string(jsonx.Marshal(chron)) {
		return nil, nil
	}
	cm := jsonx.NewObject()
	cm.Set("chronology", chron)
	upd = jsonx.NewObject()
	upd.Set("metadata", cm)
	return updateRow(tx, id, upd, true)
}
