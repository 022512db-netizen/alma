package server

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/personal"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const g173Schema = `
CREATE TABLE workspaces (id TEXT PRIMARY KEY, path TEXT NOT NULL, name TEXT NOT NULL,
	is_temporary INTEGER NOT NULL DEFAULT 0, show_in_list INTEGER NOT NULL DEFAULT 1,
	is_session INTEGER NOT NULL DEFAULT 0, is_worktree INTEGER NOT NULL DEFAULT 0,
	auto_worktree INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE chat_threads (id TEXT PRIMARY KEY NOT NULL, title TEXT NOT NULL, model TEXT, tools TEXT, tools_compact_view INTEGER,
 prompt_app_id TEXT, workspace_id TEXT, artifact_workspace_id TEXT,
 is_generating INTEGER DEFAULT 0, is_favorited INTEGER DEFAULT 0, is_favorite_pinned INTEGER DEFAULT 0, favorite_pinned_order INTEGER,
 sidebar_pin_slot INTEGER, is_incognito INTEGER DEFAULT 0, enable_artifacts INTEGER DEFAULT 0, parent_thread_id TEXT,
 reasoning_effort TEXT DEFAULT 'medium', fast_mode INTEGER, skill_ids TEXT, metadata TEXT DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
INSERT INTO workspaces (id, path, name, created_at, updated_at) VALUES
 ('wsP', '/w/p', 'P', '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z'),
 ('wsQ', '/w/q', 'Q', '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z');
INSERT INTO chat_threads (id, title, workspace_id, created_at, updated_at) VALUES
 ('parent', 'Main', 'wsQ', '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z'),
 ('orphan', 'Lost', 'gone', '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z');
`

// G173: the personal agent's createThread in Go: the follow's project,
// else the dispatching conversation's workspace, else the default; the
// metadata without projectId.
func TestG173CreateThread(t *testing.T) {
	db := routetest.DB(t, g173Schema)
	dir := t.TempDir()
	t.Setenv("ALMA_USER_DATA_DIR", dir)
	s := &Server{db: db}
	s.cfg.DataDir = dir
	var asked int
	h := &personal.NodeHost{DB: s.DB, Call: func(context.Context, any, bool) (any, error) {
		asked++
		return "node-id", nil
	}}
	s.personalCreateThreadGo(h)
	ctx := context.Background()
	meta := func(js string) *jsonx.Object {
		v, err := jsonx.Parse([]byte(js))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		return o
	}
	row := func(id string) (title, model, ws, md string) {
		t.Helper()
		var m, w *string
		if err := db.QueryRow(`SELECT title, model, workspace_id, metadata FROM chat_threads WHERE id = ?`, id).Scan(&title, &m, &w, &md); err != nil {
			t.Fatal(id, err)
		}
		if m != nil {
			model = *m
		}
		if w != nil {
			ws = *w
		}
		return
	}
	var defaultWS string

	for i, c := range []struct {
		title, model, meta string
		wantWS, wantMeta   string
	}{
		{"Job", "openai:gpt", `{"personalRun":{"runId":"r1","kind":"dispatch","parentThreadId":"parent"},"projectId":"wsP"}`,
			"wsP", `{"personalRun":{"runId":"r1","kind":"dispatch","parentThreadId":"parent"}}`},
		{"Job 2", "", `{"personalRun":{"runId":"r2","kind":"dispatch","parentThreadId":"parent"},"projectId":"nope"}`,
			"wsQ", `{"personalRun":{"runId":"r2","kind":"dispatch","parentThreadId":"parent"}}`},
		{"Inbound", "m", `{"personalRun":{"runId":"r3","kind":"inbound","parentThreadId":"parent"}}`,
			"default", `{"personalRun":{"runId":"r3","kind":"inbound","parentThreadId":"parent"}}`},
		{"Orphan", "m", `{"personalRun":{"runId":"r4","kind":"dispatch","parentThreadId":"orphan"}}`,
			"default", `{"personalRun":{"runId":"r4","kind":"dispatch","parentThreadId":"orphan"}}`},
		{"Root", "m", `{"personalRun":{"runId":"r5","kind":"dispatch","parentThreadId":""}}`,
			"default", `{"personalRun":{"runId":"r5","kind":"dispatch","parentThreadId":""}}`},
	} {
		id, err := h.CreateThread(ctx, c.title, c.model, meta(c.meta))
		if err != nil || id == "" || id == "node-id" || asked != 0 {
			t.Fatal(i, id, err, asked)
		}
		title, model, ws, md := row(id)
		if c.wantWS == "default" {
			if defaultWS == "" {
				defaultWS = ws
			}
			if ws != defaultWS || ws == "wsP" || ws == "wsQ" || ws == "" {
				t.Fatal(i, ws, defaultWS)
			}
		} else if ws != c.wantWS {
			t.Fatal(i, ws)
		}
		if title != c.title || model != c.model || md != c.wantMeta {
			t.Fatal(i, title, model, md)
		}
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM workspaces`).Scan(&n); err != nil || n != 3 {
		t.Fatal(n, err)
	}

	// To Node: an empty title, a parentThreadId that is not a string.
	for i, c := range []struct{ title, meta string }{
		{"", `{}`},
		{"Odd", `{"personalRun":{"kind":"dispatch","parentThreadId":7}}`},
	} {
		if id, err := h.CreateThread(ctx, c.title, "m", meta(c.meta)); id != "node-id" || err != nil || asked != i+1 {
			t.Fatal(i, id, err, asked)
		}
	}
	if err := db.QueryRow(`SELECT count(*) FROM chat_threads`).Scan(&n); err != nil || n != 7 {
		t.Fatal(n, err)
	}

	t.Setenv(personalNoticesNodeKey, "1")
	h2 := &personal.NodeHost{}
	s.personalCreateThreadGo(h2)
	if h2.GoCreateThread != nil {
		t.Fatal("kill switch: want Node")
	}
}
