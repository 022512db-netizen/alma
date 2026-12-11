package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

// G335: a new chat whose session folder cannot be made (here its root is
// under a regular file, as a refused Documents would be) gets a temporary
// folder under userData from Go, as Node's
// provisionSessionWorkspaceOrTemporary does, without handing the send to
// Node. ALMA_NODE_SESSION_FALLBACK=1 leaves it to Node.
func TestG335SessionFallback(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	t.Setenv("ALMA_NODE_SESSION_FALLBACK", "")
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	path := filepath.Join(dir, "chat_threads.db")
	if _, err := schema.Migrate(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	settingsJSON := jsonx.Marshal(map[string]any{"general": map[string]any{"sessionWorkspaceRoot": filepath.Join(blocker, "root")}})
	const at = "2026-03-01T10:00:00.000Z"
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', ?, ?, ?)`, []any{string(settingsJSON), at, at}},
		{`INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES ('t', 'New Chat', '{}', ?, ?)`, []any{at, at}},
		{`INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES ('t2', 'New Chat', '{}', ?, ?)`, []any{at, at}},
	} {
		if _, err := db.Exec(q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	userData := filepath.Join(dir, "userData")
	var synced []string
	s := &Server{cfg: Config{DataDir: userData}}
	s.Bridge = &nodebridge.Client{Idle: func() bool { return true }, IdleSync: func(typ string, _ any) {
		synced = append(synced, typ)
	}}
	ctx := context.Background()
	// No text part: no slug, so no tool model is asked.
	frame := []byte(`{"type":"generate_response","data":{"threadId":"t","userMessage":{"role":"user","parts":[{"type":"file","url":"x"}]}}}`)

	if why := s.idleProvision(ctx, db, "t", frame); why != "" {
		t.Fatalf("idleProvision: %q", why)
	}
	var wsID, wsPath string
	var temporary int
	if err := db.QueryRow(`SELECT w.id, w.path, w.is_temporary FROM chat_threads t JOIN workspaces w ON w.id = t.workspace_id WHERE t.id = 't'`).Scan(&wsID, &wsPath, &temporary); err != nil {
		t.Fatal(err)
	}
	if temporary != 1 || !strings.HasPrefix(wsPath, filepath.Join(userData, "workspaces", "temp-")) {
		t.Fatalf("workspace %q temporary=%d", wsPath, temporary)
	}
	if fi, err := os.Stat(wsPath); err != nil || !fi.IsDir() {
		t.Fatalf("folder: %v", err)
	}
	if got := strings.Join(synced, ","); got != "thread_workspace_set,workspace_created" {
		t.Fatalf("broadcasts %q", got)
	}

	// The kill switch: the failure is Node's again, nothing written.
	t.Setenv("ALMA_NODE_SESSION_FALLBACK", "1")
	synced = nil
	if why := s.idleProvision(ctx, db, "t2", frame); !strings.Contains(why, "session workspace") {
		t.Fatalf("kill switch: %q", why)
	}
	var ws2 any
	if err := db.QueryRow(`SELECT workspace_id FROM chat_threads WHERE id = 't2'`).Scan(&ws2); err != nil || ws2 != nil {
		t.Fatalf("t2 workspace %v %v", ws2, err)
	}
	if len(synced) != 0 {
		t.Fatalf("broadcasts %v", synced)
	}
}
