package cronops

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const effortSchema = `
CREATE TABLE workspaces (id TEXT PRIMARY KEY, name TEXT, path TEXT, is_temporary INTEGER NOT NULL DEFAULT 0, project_config TEXT);
CREATE TABLE chat_threads (id TEXT PRIMARY KEY NOT NULL, title TEXT NOT NULL, model TEXT, tools TEXT, tools_compact_view INTEGER,
 prompt_app_id TEXT, workspace_id TEXT REFERENCES workspaces(id), artifact_workspace_id TEXT REFERENCES workspaces(id),
 is_generating INTEGER DEFAULT 0, is_favorited INTEGER DEFAULT 0, is_favorite_pinned INTEGER DEFAULT 0, favorite_pinned_order INTEGER,
 sidebar_pin_slot INTEGER, is_incognito INTEGER DEFAULT 0, enable_artifacts INTEGER DEFAULT 0, parent_thread_id TEXT,
 reasoning_effort TEXT DEFAULT 'medium', fast_mode INTEGER, skill_ids TEXT, metadata TEXT DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE chat_messages (id TEXT PRIMARY KEY NOT NULL, thread_id TEXT NOT NULL REFERENCES chat_threads(id) ON DELETE CASCADE, parent_id TEXT, slot_id TEXT,
 depth INTEGER NOT NULL DEFAULT 0, parent_tool_call_id TEXT, message TEXT NOT NULL, timestamp TEXT NOT NULL, metadata TEXT DEFAULT '{}',
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL);
`

func TestThreadAndMainPrepareReasoningEffort(t *testing.T) {
	db := routetest.DB(t, effortSchema)
	dataDir := t.TempDir()
	defPath := filepath.Join(dataDir, "workspaces", "default")
	for _, q := range []string{
		`INSERT INTO workspaces (id, name, path, is_temporary, project_config) VALUES ('ws-default', 'Default', '` + defPath + `', 0, NULL)`,
		`INSERT INTO workspaces (id, name, path, is_temporary, project_config) VALUES ('ws-high', 'HighProj', '/tmp/hp', 0, '{"defaultReasoningEffort":"xhigh"}')`,
		`INSERT INTO chat_threads (id, title, model, workspace_id, reasoning_effort, metadata, created_at, updated_at)
		 VALUES ('parent-high', 'Parent High', 'p:m', 'ws-default', 'high', '{}', '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z')`,
		`INSERT INTO chat_threads (id, title, model, workspace_id, reasoning_effort, metadata, created_at, updated_at)
		 VALUES ('parent-null', 'Parent Null', 'p:m', 'ws-default', NULL, '{}', '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	ops := &Ops{
		DB:      func() *sql.DB { return db },
		DataDir: dataDir,
		Settings: func(context.Context) (*jsonx.Object, error) {
			return jsonx.NewObject(), nil
		},
	}

	readEffort := func(id string) string {
		t.Helper()
		var eff sql.NullString
		if err := db.QueryRow(`SELECT reasoning_effort FROM chat_threads WHERE id = ?`, id).Scan(&eff); err != nil {
			t.Fatal(err)
		}
		return eff.String
	}

	// 1. Explicit reasoningEffort on isolated thread creation writes that effort.
	out, handled, err := ops.Handle("thread", obj(
		"title", "⏰ Cron: explicit",
		"model", "p:m",
		"workspaceId", nil,
		"reasoningEffort", "max",
		"metadata", obj("isCron", true),
	))
	if err != nil || !handled {
		t.Fatalf("thread explicit: handled=%v err=%v", handled, err)
	}
	if got := readEffort(out.Val("id").(string)); got != "max" {
		t.Fatalf("explicit thread reasoning_effort = %q, want max", got)
	}

	// 2. Omitted reasoningEffort on workspace with defaultReasoningEffort inherits project default.
	out, handled, err = ops.Handle("thread", obj(
		"title", "⏰ Cron: proj default",
		"model", "p:m",
		"workspaceId", "ws-high",
		"metadata", obj("isCron", true),
	))
	if err != nil || !handled {
		t.Fatalf("thread proj default: handled=%v err=%v", handled, err)
	}
	if got := readEffort(out.Val("id").(string)); got != "xhigh" {
		t.Fatalf("project default thread reasoning_effort = %q, want xhigh", got)
	}

	// 3. Omitted reasoningEffort with no project default falls back to medium.
	out, handled, err = ops.Handle("thread", obj(
		"title", "⏰ Cron: fallback",
		"model", "p:m",
		"workspaceId", nil,
		"metadata", obj("isCron", true),
	))
	if err != nil || !handled {
		t.Fatalf("thread fallback: handled=%v err=%v", handled, err)
	}
	if got := readEffort(out.Val("id").(string)); got != "medium" {
		t.Fatalf("fallback thread reasoning_effort = %q, want medium", got)
	}

	// 4. main-prepare with explicit payload.reasoningEffort overrides parent thread without modifying it.
	prep, handled, err := ops.Handle("main-prepare", obj(
		"threadId", "parent-high",
		"job", obj("name", "override", "payload", obj("systemEvent", "check", "reasoningEffort", "low")),
	))
	if err != nil || !handled {
		t.Fatalf("main-prepare override: handled=%v err=%v", handled, err)
	}
	if got := prep.Val("reasoningEffort"); got != "low" {
		t.Fatalf("main-prepare override reasoningEffort = %v, want low", got)
	}
	if got := readEffort("parent-high"); got != "high" {
		t.Fatalf("parent thread reasoning_effort clobbered to %q, want high", got)
	}

	// 5. main-prepare with omitted payload.reasoningEffort inherits parent thread's reasoning_effort.
	prep, handled, err = ops.Handle("main-prepare", obj(
		"threadId", "parent-high",
		"job", obj("name", "inherit", "payload", obj("systemEvent", "check")),
	))
	if err != nil || !handled {
		t.Fatalf("main-prepare inherit: handled=%v err=%v", handled, err)
	}
	if got := prep.Val("reasoningEffort"); got != "high" {
		t.Fatalf("main-prepare inherit reasoningEffort = %v, want high", got)
	}

	// 6. main-prepare on thread with NULL reasoning_effort and no payload effort returns nil.
	prep, handled, err = ops.Handle("main-prepare", obj(
		"threadId", "parent-null",
		"job", obj("name", "unset", "payload", obj("systemEvent", "check")),
	))
	if err != nil || !handled {
		t.Fatalf("main-prepare unset: handled=%v err=%v", handled, err)
	}
	if got := prep.Val("reasoningEffort"); got != nil {
		t.Fatalf("main-prepare unset reasoningEffort = %v, want nil", got)
	}
}
