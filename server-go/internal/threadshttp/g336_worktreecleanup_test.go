package threadshttp_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

// G336: the finished-worktree sweep (worktree-auto-cleanup.ts) in Go, on
// the real schema. git never runs: RemoveWorktree is a fake that removes
// the folder, or refuses as git does a worktree with changes.
func TestG336SweepWorktrees(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "chat_threads.db")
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
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) string { return now.Add(-d).Format("2006-01-02T15:04:05.000Z") }
	mkdir := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	proj := mkdir("proj")
	exec(`INSERT INTO workspaces (id, path, name, created_at, updated_at) VALUES ('proj', ?, 'Proj', ?, ?)`, proj, ago(48*time.Hour), ago(48*time.Hour))
	wt := func(id, p string, created time.Duration) {
		exec(`INSERT INTO workspaces (id, path, name, created_at, updated_at, is_worktree, parent_workspace_id) VALUES (?, ?, ?, ?, ?, 1, 'proj')`, id, p, id, ago(created), ago(created))
	}
	th := func(id, ws, meta string, updated time.Duration, generating bool) {
		g := 0
		if generating {
			g = 1
		}
		exec(`INSERT INTO chat_threads (id, title, workspace_id, metadata, is_generating, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`, id, id, ws, meta, g, ago(48*time.Hour), ago(updated))
	}
	const archived = `{"gtdStatus":"archived"}`
	// done: every chat archived, quiet for hours.
	wt("done", mkdir("wt-done"), 5*time.Hour)
	th("d1", "done", archived, 3*time.Hour, false)
	th("d2", "done", archived, 4*time.Hour, false)
	// open: one chat still in the inbox.
	wt("open", mkdir("wt-open"), 5*time.Hour)
	th("o1", "open", archived, 3*time.Hour, false)
	th("o2", "open", `{}`, 3*time.Hour, false)
	// fresh: made ten minutes ago, no chat points at it yet.
	wt("fresh", mkdir("wt-fresh"), 10*time.Minute)
	// recent: its archived chat was touched twenty minutes ago.
	wt("recent", mkdir("wt-recent"), 5*time.Hour)
	th("r1", "recent", archived, 20*time.Minute, false)
	// gen / busy: an archived chat still generating.
	wt("gen", mkdir("wt-gen"), 5*time.Hour)
	th("g1", "gen", archived, 3*time.Hour, true)
	wt("busy", mkdir("wt-busy"), 5*time.Hour)
	th("b1", "busy", archived, 3*time.Hour, false)
	// dirty: git refuses (uncommitted changes); it stays.
	wt("dirty", mkdir("wt-dirty"), 5*time.Hour)
	th("x1", "dirty", archived, 3*time.Hour, false)
	// gone: its folder was removed by hand; the row goes without git.
	wt("gone", filepath.Join(dir, "wt-gone"), 5*time.Hour)
	// temp: a temporary worktree row is never a candidate.
	exec(`INSERT INTO workspaces (id, path, name, created_at, updated_at, is_worktree, parent_workspace_id, is_temporary) VALUES ('temp', ?, 'temp', ?, ?, 1, 'proj', 1)`, mkdir("wt-temp"), ago(5*time.Hour), ago(5*time.Hour))

	var removedDirs []string
	var synced []string
	s := &threadshttp.Service{
		DB: func() *sql.DB { return db },
		ThreadSync: func(_ context.Context, typ string, data any) error {
			synced = append(synced, typ+" "+string(jsonx.Marshal(data)))
			return nil
		},
		Busy: func(id string) bool { return id == "b1" },
		RemoveWorktree: func(_ context.Context, parent, p string) error {
			if parent != proj {
				t.Errorf("remove in %q", parent)
			}
			if strings.HasSuffix(p, "wt-dirty") {
				return errors.New("fatal: 'wt-dirty' contains modified or untracked files, use --force to delete it\nmore")
			}
			removedDirs = append(removedDirs, filepath.Base(p))
			return os.RemoveAll(p)
		},
	}
	ids, err := s.SweepWorktrees(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(ids)
	if got := strings.Join(ids, ","); got != "done,gone" {
		t.Fatalf("removed %q", got)
	}
	if got := strings.Join(removedDirs, ","); got != "wt-done" {
		t.Fatalf("git ran on %q", got)
	}
	sort.Strings(synced)
	if got := strings.Join(synced, "|"); got != `workspace_deleted {"id":"done"}|workspace_deleted {"id":"gone"}` {
		t.Fatalf("broadcasts %q", got)
	}
	// The chats moved to the parent project; the rows of the kept stay.
	for _, id := range []string{"d1", "d2"} {
		var ws string
		if err := db.QueryRow(`SELECT workspace_id FROM chat_threads WHERE id = ?`, id).Scan(&ws); err != nil || ws != "proj" {
			t.Fatalf("%s workspace %q %v", id, ws, err)
		}
	}
	var left []string
	rows, err := db.Query(`SELECT id FROM workspaces ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		rows.Scan(&id) //nolint:errcheck
		left = append(left, id)
	}
	rows.Close()
	if got := strings.Join(left, ","); got != "busy,dirty,fresh,gen,open,proj,recent,temp" {
		t.Fatalf("rows left %q", got)
	}

	// No remover: no sweep.
	if ids, err := (&threadshttp.Service{DB: s.DB}).SweepWorktrees(context.Background(), now); err != nil || ids != nil {
		t.Fatalf("no remover: %v %v", ids, err)
	}
}

func TestG336AutoCleanupWorktrees(t *testing.T) {
	for raw, want := range map[string]bool{
		`{"general":{"autoCleanupWorktrees":true}}`:   true,
		`{"general":{"autoCleanupWorktrees":"true"}}`: false,
		`{"general":{"autoCleanupWorktrees":1}}`:      false,
		`{"general":{}}`:                              false,
		`{"general":null}`:                            false,
		`{}`:                                          false,
	} {
		v, err := jsonx.Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		if got := threadshttp.AutoCleanupWorktrees(o); got != want {
			t.Errorf("%s: %v", raw, got)
		}
	}
	if threadshttp.AutoCleanupWorktrees(nil) {
		t.Error("nil settings")
	}
	t.Setenv("ALMA_NODE_WORKTREE_CLEANUP", "1")
	if threadshttp.WorktreeCleanupInGo() {
		t.Error("kill switch")
	}
}
