//go:build contract

package contract

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestCtProjectSuggestionsB50 dismisses and accepts stored suggestions
// (B50): the 404/409 answers, persist()'s rewrite of the row (kind, the
// re-serialized ids and draft), a new project at the draft's location (the
// folder made, the confirmed card and name), a project found at that path,
// a link suggestion with requested ids, the threads linked without touching
// updated_at, and the broadcasts. Node, Go, go-proxy and TURNS share one
// golden.
func TestCtProjectSuggestionsB50(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	ws := wsDial(t, "/ws/threads")
	n := newB22Norm()
	root := ctTempDir(t)
	n.sub(root, "<root>")
	var lines []string
	t.Cleanup(func() {
		ctExec(t, db, `DELETE FROM project_suggestions WHERE id LIKE 'ct-b50-%'`)
		ctExec(t, db, `DELETE FROM chat_threads WHERE id LIKE 'ct-b50-%'`)
		ctExec(t, db, `DELETE FROM workspaces WHERE path LIKE ?`, root+"%")
	})
	step := func(name string, r *ctResp) {
		lines = append(lines, name+" "+itoa(r.Status)+" "+n.str(string(r.Body)))
	}
	row := func(name, id string) {
		var kind, threads, draft, status, sig string
		var wsID sql.NullString
		if err := db.QueryRow(`SELECT kind, workspace_id, thread_ids, draft, status, signature FROM project_suggestions WHERE id = ?`, id).
			Scan(&kind, &wsID, &threads, &draft, &status, &sig); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, name+" row "+n.str(kind+" "+wsID.String+" "+threads+" "+draft+" "+status+" "+sig))
	}
	project := func(name, id string) {
		var path, wname string
		var card sql.NullString
		var show, temp, wt int
		if err := db.QueryRow(`SELECT path, name, project_card, show_in_list, is_temporary, is_worktree FROM workspaces WHERE id = ?`, id).
			Scan(&path, &wname, &card, &show, &temp, &wt); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, name+" project "+n.str(path+" "+wname+" "+card.String+" "+itoa(show)+itoa(temp)+itoa(wt)))
	}
	threads := func(name string) {
		rows, err := db.Query(`SELECT id, IFNULL(workspace_id, '-'), updated_at FROM chat_threads WHERE id LIKE 'ct-b50-%' ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		line := name + " threads"
		for rows.Next() {
			var id, w, up string
			if err := rows.Scan(&id, &w, &up); err != nil {
				t.Fatal(err)
			}
			line += " " + id + "=" + n.str(w) + "@" + up
		}
		lines = append(lines, line)
	}
	sug := func(id, kind, wsID, ids, draft, status string) {
		var w any
		if wsID != "" {
			w = wsID
		}
		ctExec(t, db, `INSERT INTO project_suggestions (id, kind, workspace_id, thread_ids, draft, reason, status, signature, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'a reason', ?, ?, '2026-03-01T00:00:00.000Z', '2026-03-01T00:00:00.000Z')`,
			id, kind, w, ids, draft, status, "sig-"+id)
	}
	for _, tid := range []string{"ct-b50-t1", "ct-b50-t2", "ct-b50-t3"} {
		ctExec(t, db, `INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES (?, 'B50', '{"activePath":[],"_activePathRebuilt":true}', '2026-03-01T00:00:00.000Z', '2026-03-01T00:00:00.000Z')`, tid)
	}
	newLoc := filepath.Join(root, "new-proj")
	foundLoc := filepath.Join(root, "found-proj")
	for _, d := range []string{foundLoc, filepath.Join(root, "link-proj")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	found := str(ctWorkspace(t, c, foundLoc)["id"])
	n.add(found, "<found>")
	link := str(ctWorkspace(t, c, filepath.Join(root, "link-proj"))["id"])
	n.add(link, "<link>")

	sug("ct-b50-open", "other", "", ` ["ct-b50-t1"] `, `{"name":"N", "x":1.50,"threads":[]}`, "open")
	sug("ct-b50-acc", "create", "", `[]`, `{}`, "accepted")
	sug("ct-b50-new", "create", "", `["ct-b50-t1","ct-b50-gone","ct-b50-t2"]`,
		`{"name":"Draft","brief":"draft brief","focus":"draft focus","threads":[],"conclusions":["c"],"location":"`+newLoc+`"}`, "open")
	sug("ct-b50-found", "create", "", `["ct-b50-t3"]`,
		`{"name":"Found","brief":"b","focus":"f","threads":[],"conclusions":[],"location":"`+foundLoc+`"}`, "open")
	sug("ct-b50-link", "link", link, `["ct-b50-t3"]`, `{"name":"Linked","brief":"lb","focus":"lf"}`, "open")
	sug("ct-b50-gone", "link", link, `["ct-b50-gone"]`, `{"name":"L","brief":"b","focus":"f"}`, "open")
	sug("ct-b50-noloc", "create", "", `["ct-b50-t1"]`, `{"name":"L","brief":"b","focus":"f","location":""}`, "open")

	// route: POST /api/project-suggestions/:id/dismiss
	base := "/api/project-suggestions/"
	step("dismiss missing", c.post(base+"ct-b50-none/dismiss", nil))
	step("dismiss accepted", c.post(base+"ct-b50-acc/dismiss", nil))
	mark := ws.mark()
	step("dismiss", c.post(base+"ct-b50-open/dismiss", map[string]any{}))
	ws.waitFor(mark, 10*time.Second, "dismiss broadcast", wsEvent("project_suggestion_updated", "ct-b50-open"))
	row("dismiss", "ct-b50-open")
	step("dismiss again", c.post(base+"ct-b50-open/dismiss", nil))

	// route: POST /api/project-suggestions/:id/accept
	step("accept missing", c.post(base+"ct-b50-none/accept", nil))
	step("accept accepted", c.post(base+"ct-b50-acc/accept", nil))
	step("accept no threads", c.post(base+"ct-b50-gone/accept", nil))
	step("accept no location", c.post(base+"ct-b50-noloc/accept", map[string]any{"location": "   "}))
	threads("before")

	mark = ws.mark()
	r := c.post(base+"ct-b50-new/accept", map[string]any{"name": "  Mine  ", "threadIds": []any{}, "brief": 3})
	newID := str(r.Obj()["workspaceId"])
	n.add(newID, "<new>")
	step("accept new", r)
	ws.waitFor(mark, 10*time.Second, "accept broadcast", wsEvent("project_suggestion_updated", "ct-b50-new"))
	ws.waitFor(mark, 10*time.Second, "workspaces_updated", func(m map[string]any) bool { return m["type"] == "workspaces_updated" })
	ws.waitFor(mark, 10*time.Second, "thread_updated", wsEvent("thread_updated", "ct-b50-t2"))
	project("accept new", newID)
	row("accept new", "ct-b50-new")
	threads("accept new")
	if fi, err := os.Stat(newLoc); err != nil || !fi.IsDir() {
		t.Fatalf("project folder %s: %v", newLoc, err)
	}
	var made int
	if err := db.QueryRow(`SELECT COUNT(*) FROM workspaces WHERE path = ?`, newLoc).Scan(&made); err != nil || made != 1 {
		t.Fatalf("workspaces at %s: %d %v", newLoc, made, err)
	}
	step("accept again", c.post(base+"ct-b50-new/accept", nil))

	step("accept found", c.post(base+"ct-b50-found/accept", map[string]any{"focus": "  new focus  "}))
	project("accept found", found)
	row("accept found", "ct-b50-found")

	step("accept link", c.post(base+"ct-b50-link/accept", map[string]any{"threadIds": []any{"ct-b50-t1", "ct-b50-zz"}}))
	project("accept link", link)
	row("accept link", "ct-b50-link")
	threads("accept link")

	if ctServer() == "go" && b24HasLog(t) {
		for _, needle := range []string{
			"[thread-briefs-b50] dismissed suggestion ct-b50-open in Go",
			"[thread-briefs-b50] accepted suggestion ct-b50-link in Go",
		} {
			eventually(t, 10*time.Second, needle, func() bool { return b27Count(t, 0, needle) >= 1 })
		}
	}
	goldenCompare(t, "projectsuggestions_b50.golden", lines)
}
