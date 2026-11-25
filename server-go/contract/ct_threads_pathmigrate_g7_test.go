//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

// pmRow is one chat_messages row of a TestCtThreadsPathMigrateG7 thread.
// parent and slot are short ids of the same thread ("" stores NULL, "”"
// an empty string, "!x" an id of no row); tool is parent_tool_call_id; at
// is created_at (and timestamp) in seconds after the thread's base, or a
// raw value when loose is set.
type pmRow struct {
	id, role, parent, slot, tool string
	at                           int
	loose                        string
}

type pmThread struct {
	name string
	rows []pmRow
	meta string // metadata, with {path} standing for the activePath JSON
	path []string
	inGo bool // the go modes migrate it in Go (else the read defers to Node)
}

// TestCtThreadsPathMigrateG7 is getThreadWithMessages' one-time activePath
// migration (the tree walk) on threads seeded without _activePathRebuilt:
// branched threads, retried and edited slots, orphan rows, tool children,
// legacy multi-root rows, ties, a healed flag, ghost ids, and the shapes Go
// leaves to Node (a loose createdAt, no activePath, a row whose parent is
// missing, which Node re-parents). Each thread's first
// GET, its stored metadata and updated_at, a second GET, and the
// thread_updated broadcasts are one golden that Node records; Go must write
// the same bytes in one transaction and broadcast only what Node does.
func TestCtThreadsPathMigrateG7(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	ws := wsDial(t, "/ws/threads")
	const pre = "ct-pm-"
	clean := func() {
		ctExec(t, db, `DELETE FROM chat_messages WHERE thread_id LIKE 'ct-pm-%'`)
		ctExec(t, db, `DELETE FROM chat_threads WHERE id LIKE 'ct-pm-%'`)
	}
	clean()
	t.Cleanup(clean)

	u := func(id, parent string, at int) pmRow { return pmRow{id: id, role: "user", parent: parent, at: at} }
	a := func(id, parent string, at int) pmRow { return pmRow{id: id, role: "assistant", parent: parent, at: at} }
	slot := func(r pmRow, s string) pmRow { r.slot = s; return r }
	retryTree := []pmRow{
		u("u1", "", 0), a("a1", "u1", 1), slot(a("a1r", "u1", 3), "a1"),
		u("u2", "a1", 2), u("u2r", "a1r", 4),
	}
	editTree := []pmRow{
		u("u1", "", 0), a("a1", "u1", 1),
		u("u2", "a1", 2), a("a2", "u2", 3),
		slot(u("u2e", "a1", 4), "u2"), a("a2e", "u2e", 5),
	}
	branchTree := []pmRow{
		u("u1", "", 0), a("a1", "u1", 1),
		u("u2", "a1", 2), a("a2", "u2", 3),
		u("b2", "a1", 4), a("b3", "b2", 5),
	}
	threads := []pmThread{
		{name: "linear", rows: []pmRow{u("u1", "", 0), a("a1", "u1", 1), u("u2", "a1", 2), a("a2", "u2", 3)},
			path: []string{"u1", "a1", "u2", "a2"}, inGo: true},
		{name: "retry-both-in-path", rows: retryTree[:3], path: []string{"u1", "a1", "a1r"}, inGo: true},
		{name: "retry-old-in-path", rows: retryTree, path: []string{"u1", "a1", "u2"}, inGo: true},
		{name: "retry-truncated", rows: retryTree, path: []string{"u1"}, inGo: true},
		{name: "retry-none-in-path", rows: retryTree, path: []string{"u1", "zz"}, inGo: true},
		{name: "edit-new-in-path", rows: editTree, path: []string{"u1", "a1", "u2e", "a2e"}, inGo: true},
		{name: "edit-mixed-path", rows: editTree, path: []string{"u1", "a1", "u2", "a2e"}, inGo: true},
		{name: "edit-both-in-path", rows: editTree, path: []string{"u1", "a1", "u2", "u2e"}, inGo: true},
		{name: "branch-old-in-path", rows: branchTree, path: []string{"u1", "a1", "u2", "a2"}, inGo: true},
		{name: "branch-none-in-path", rows: branchTree, path: []string{"u1", "a1"}, inGo: true},
		{name: "branch-both-in-path", rows: branchTree, path: []string{"u1", "a1", "b2", "u2"}, inGo: true},
		{name: "orphans", rows: []pmRow{
			u("u1", "", 0), a("a1", "u1", 1), u("o1", "!gone", 2), a("o2", "o1", 3),
			u("o3", "''", 4), slot(u("o4", "!gone", 5), "''"),
		}, path: []string{"u1", "a1", "o1", "o2"}},
		{name: "orphan-only-path", rows: []pmRow{u("u1", "", 0), a("a1", "u1", 1), u("o1", "!gone", 2)},
			path: []string{"o1"}},
		{name: "empty-parent", rows: []pmRow{u("u1", "", 0), a("a1", "u1", 1), u("o3", "''", 2)},
			path: []string{"u1", "a1", "o3"}, inGo: true},
		{name: "tool-children", rows: []pmRow{
			u("u1", "", 0), a("a1", "u1", 1),
			{id: "s1", role: "user", parent: "a1", tool: "call-1", at: 2},
			{id: "s2", role: "assistant", parent: "s1", tool: "call-1", at: 3},
			{id: "s0", role: "user", tool: "call-2", at: 4},
		}, path: []string{"u1", "a1", "s1"}, inGo: true},
		{name: "legacy-multi-root", rows: []pmRow{u("u1", "", 0), a("a1", "", 1), u("u2", "", 2), a("a2", "", 3)},
			path: []string{"u1", "a1", "u2"}, inGo: true},
		{name: "root-retry", rows: []pmRow{
			u("u1", "", 0), a("a1", "u1", 1), slot(u("u1r", "", 2), "u1"), a("a1r", "u1r", 3),
		}, path: []string{"u1r"}, inGo: true},
		{name: "root-retry-none-in-path", rows: []pmRow{
			u("u1", "", 0), a("a1", "u1", 1), slot(u("u1r", "", 2), "u1"), a("a1r", "u1r", 3),
		}, path: []string{}, inGo: true},
		{name: "tie-first-row", rows: []pmRow{u("u1", "", 0), a("a1", "u1", 1), slot(a("a1r", "u1", 1), "a1")},
			path: []string{"u1"}, inGo: true},
		{name: "tie-retry-row-first", rows: []pmRow{u("u1", "", 0), slot(a("a1r", "u1", 1), "a1"), a("a1", "u1", 1)},
			path: []string{"u1"}, inGo: true},
		{name: "tie-both-in-path", rows: []pmRow{u("u1", "", 0), a("a1", "u1", 1), slot(a("a1r", "u1", 1), "a1")},
			path: []string{"u1", "a1r", "a1"}, inGo: true},
		{name: "empty-slot-ids", rows: []pmRow{
			u("u1", "", 0), slot(a("a1", "u1", 1), "''"), slot(a("a1x", "u1", 2), "''"),
		}, path: []string{"u1", "a1"}, inGo: true},
		{name: "healed-flag-false", rows: []pmRow{u("u1", "", 0), a("a1", "u1", 1), u("u2", "a1", 2)},
			meta: `{"x":2,"activePath":{path},"_activePathRebuilt":false,"y":[1]}`, path: []string{"u1", "a1"}, inGo: true},
		{name: "ghost-ids", rows: []pmRow{u("u1", "", 0), a("a1", "u1", 1)},
			path: []string{"u1", "ghost", "a1", "ghost2"}, inGo: true},
		{name: "loose-created-at", rows: []pmRow{u("u1", "", 0), {id: "a1", role: "assistant", parent: "u1", loose: "2026-03-02 10:00:01"}},
			path: []string{"u1", "a1"}},
		{name: "no-active-path", rows: []pmRow{u("u1", "", 0), a("a1", "u1", 1)}, meta: `{"x":1}`},
	}

	full := func(th pmThread, short string) string {
		switch {
		case strings.HasPrefix(short, "!"):
			return pre + th.name + "-" + short[1:]
		case short == "''":
			return ""
		}
		return pre + th.name + "-" + short
	}
	at := func(sec int) string {
		return time.Date(2026, 3, 2, 10, 0, sec, 0, time.UTC).Format("2006-01-02T15:04:05.000Z")
	}
	for _, th := range threads {
		tid := pre + th.name
		path := make([]string, 0, len(th.path))
		for _, s := range th.path {
			path = append(path, full(th, s))
		}
		pj, _ := json.Marshal(path)
		meta := th.meta
		if meta == "" {
			meta = `{"activePath":{path},"k":1}`
		}
		meta = strings.ReplaceAll(meta, "{path}", string(pj))
		ctExec(t, db, `INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			tid, "PM "+th.name, meta, at(0), at(0))
		for _, r := range th.rows {
			id := full(th, r.id)
			var parent, slotID, tool any
			if r.parent != "" {
				parent = full(th, r.parent)
			}
			if r.slot != "" {
				slotID = full(th, r.slot)
			}
			if r.tool != "" {
				tool = r.tool
			}
			when := r.loose
			if when == "" {
				when = at(r.at)
			}
			msg, _ := json.Marshal(map[string]any{"id": id, "role": r.role, "parts": []any{map[string]any{"type": "text", "text": r.role + " " + r.id}}})
			ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, parent_tool_call_id, depth, message, timestamp, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 0, ?, ?, ?, ?)`,
				id, tid, parent, slotID, tool, string(msg), when, when, when)
		}
	}

	logFrom := 0
	if b24HasLog(t) {
		logFrom = len(b24Log(t))
	}
	var lines []string
	stored := func(label, tid string) {
		var m, up string
		if err := db.QueryRow(`SELECT metadata, updated_at FROM chat_threads WHERE id = ?`, tid).Scan(&m, &up); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, "  stored "+label+" "+m+" "+up)
	}
	ours := func(m map[string]any) string {
		for _, k := range []string{"id", "threadId"} {
			if v := str(dig(m, "data", k)); strings.HasPrefix(v, pre) {
				return v
			}
		}
		return ""
	}
	collect := func(mark int) {
		var evs []string
		for _, m := range ws.since(mark) {
			if ours(m) != "" {
				evs = append(evs, "  ws "+str(m["type"])+" "+string(mustJSON(m["data"])))
			}
		}
		// One GET at a time, but a deferred read's broadcast and Go's own
		// may reach the client in either order: sorted.
		sort.Strings(evs)
		lines = append(lines, evs...)
	}

	mark := ws.mark()
	for _, th := range threads {
		tid := pre + th.name
		r := c.get("/api/threads/" + tid)
		lines = append(lines, th.name+" get "+itoa(r.Status)+" "+string(r.Body))
		stored(th.name, tid)
		r = c.get("/api/threads/" + tid)
		lines = append(lines, th.name+" again "+itoa(r.Status)+" "+string(r.Body))
	}
	// The last thread to broadcast, then a beat for any later frame.
	ws.waitFor(mark, 10*time.Second, "thread_updated of the last thread", func(m map[string]any) bool {
		return str(m["type"]) == "thread_updated" && ours(m) == pre+threads[len(threads)-1].name
	})
	ws.tryWaitFor(ws.mark(), time.Second, func(map[string]any) bool { return false })
	lines = append(lines, "broadcasts")
	collect(mark)

	// A migrated thread whose flag is cleared again: the chronology is
	// already current, so Node's read writes the migration and broadcasts
	// nothing.
	tid := pre + "linear"
	ctExec(t, db, `UPDATE chat_threads SET metadata = json_remove(metadata, '$._activePathRebuilt') WHERE id = ?`, tid)
	mark = ws.mark()
	r := c.get("/api/threads/" + tid)
	lines = append(lines, "linear remigrate "+itoa(r.Status)+" "+string(r.Body))
	stored("linear remigrate", tid)
	ws.tryWaitFor(mark, 1500*time.Millisecond, func(map[string]any) bool { return false })
	collect(mark)

	if ctServer() == "go" && b24HasLog(t) {
		on := os.Getenv("ALMA_NODE_GEN_PATH_MIGRATE") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
			os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
		for _, th := range threads {
			needle := "[threads-http] thread " + pre + th.name + ": activePath migration in Go"
			n := b27Count(t, logFrom, needle)
			want := 0
			if on && th.inGo {
				want = 1
				if th.name == "linear" {
					want = 2 // and the remigrate
				}
			}
			if n != want {
				t.Errorf("%s: %d Go migrations, want %d", th.name, n, want)
			}
		}
	}
	goldenCompare(t, "threads_pathmigrate_g7.golden", lines)
}
