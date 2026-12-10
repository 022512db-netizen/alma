package server

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

// G219: the first message of a thread whose project works in worktrees is
// prepared Node-less, its worktree made in Go (a fake Create: no git runs).
func TestG219IdleWorktree(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "chat_threads.db")
	if _, err := schema.Migrate(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	const at = "2026-03-01T10:00:00.000Z"
	exec(`INSERT INTO workspaces (id, path, name, created_at, updated_at, auto_worktree) VALUES ('proj', '/example/proj', 'Proj', ?, ?, 1)`, at, at)
	exec(`INSERT INTO workspaces (id, path, name, created_at, updated_at, is_worktree, parent_workspace_id) VALUES ('wt1', '/example/wt/proj/brave-otter', 'Proj (brave-otter)', ?, ?, 1, 'proj')`, at, at)
	exec(`INSERT INTO chat_threads (id, title, workspace_id, metadata, created_at, updated_at) VALUES ('t', 'New Chat', 'proj', '{}', ?, ?)`, at, at)
	exec(`INSERT INTO chat_messages (id, thread_id, message, timestamp, metadata, created_at, updated_at) VALUES ('u1', 't', '{"id":"u1","role":"user","parts":[]}', ?, '{}', ?, ?)`, at, at, at)

	var mu sync.Mutex
	var sent []string
	var created []string
	ths := &threadshttp.Service{
		DB: func() *sql.DB { return db },
		ThreadSync: func(_ context.Context, typ string, _ any) error {
			mu.Lock()
			sent = append(sent, typ)
			mu.Unlock()
			return nil
		},
	}
	ths.Worktrees = &threadshttp.Worktrees{
		Create: func(_ context.Context, _ *sql.DB, id string) (*threadshttp.AutoWorktree, error) {
			created = append(created, id)
			return &threadshttp.AutoWorktree{Workspace: map[string]any{"id": "wt1"}, ID: "wt1", Path: "/example/wt/proj/brave-otter", Branch: "brave-otter", ParentName: "Proj"}, nil
		},
		Rename: func(context.Context, *sql.DB, string, string, string, string, string) (any, error) {
			t.Error("no branch rename without text")
			return nil, nil
		},
	}
	s := &Server{worktrees: ths}

	if got := s.idleWorkspaceWhy(context.Background(), db, "t"); got != idleAutoWorktree {
		t.Fatalf("idleWorkspaceWhy = %q", got)
	}
	ctx := context.Background()
	// A text part needs the tool model for the branch name; with no
	// generator Go leaves it to Node and makes nothing.
	withText := []byte(`{"type":"generate_response","data":{"threadId":"t","userMessage":{"role":"user","parts":[{"type":"text","text":"add dark mode"}]}}}`)
	if why := s.idleWorktree(ctx, db, "t", withText); !strings.HasSuffix(why, ", toolmodel") {
		t.Fatalf("no tool model: %q", why)
	}
	// Node's text read throws on a null part: Node's.
	nullPart := []byte(`{"type":"generate_response","data":{"threadId":"t","userMessage":{"role":"user","parts":[null]}}}`)
	if why := s.idleWorktree(ctx, db, "t", nullPart); why == "" {
		t.Fatal("a null part was taken")
	}
	if len(created) != 0 {
		t.Fatalf("made on a fallback: %v", created)
	}

	frame := []byte(`{"type":"generate_response","data":{"threadId":"t","userMessage":{"role":"user","parts":[{"type":"file","url":"x"}]}}}`)
	if why := s.idleWorktree(ctx, db, "t", frame); why != "" {
		t.Fatalf("idleWorktree: %q", why)
	}
	if len(created) != 1 || created[0] != "proj" {
		t.Fatalf("created %v", created)
	}
	var ws string
	if err := db.QueryRow(`SELECT workspace_id FROM chat_threads WHERE id = 't'`).Scan(&ws); err != nil || ws != "wt1" {
		t.Fatalf("thread workspace %q %v", ws, err)
	}
	mu.Lock()
	got := strings.Join(sent, ",")
	mu.Unlock()
	if got != "workspace_created,thread_updated" {
		t.Fatalf("broadcasts %q", got)
	}
	// The thread now works in a worktree: the next turn needs nothing.
	if got := s.idleWorkspaceWhy(ctx, db, "t"); got != "" {
		t.Fatalf("after: %q", got)
	}

	t.Setenv("ALMA_NODE_IDLE_WORKTREE", "1")
	if idleWorktreeEnabled() {
		t.Fatal("kill switch")
	}
}

func TestG219IdleWorktreeText(t *testing.T) {
	for frame, want := range map[string]string{
		`{"data":{"userMessage":{"parts":[{"type":"text","text":"a"},{"type":"file"},{"type":"text","text":"b"},5]}}}`: "a\nb|true",
		`{"data":{"userMessage":{"parts":"hi"}}}`:   "|false",
		`{"data":{"userMessage":{"parts":[null]}}}`: "|false",
		`{"data":{"userMessage":{"parts":""}}}`:     "|true",
		`{"data":{"userMessage":{}}}`:               "|true",
		`{"data":{"userMessage":null}}`:             "|true",
		`{"data":{"userMessage":"x"}}`:              "|true",
		`{"type":"generate_response"}`:              "|false",
	} {
		text, ok := idleWorktreeText([]byte(frame))
		if got := text + "|" + map[bool]string{true: "true", false: "false"}[ok]; got != want {
			t.Errorf("%s: %q, want %q", frame, got, want)
		}
	}
}
