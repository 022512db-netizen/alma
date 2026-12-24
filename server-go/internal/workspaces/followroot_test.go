package workspaces

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// The chat folder moved to another drive and the setting with it: older
// chats kept the old path, which the next command made again, empty
// (Discord: aLezy).
func TestFollowRoot(t *testing.T) {
	db := sessionDB(t)
	if _, err := db.Exec(`CREATE TABLE chat_threads (id TEXT, workspace_id TEXT)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	old, now := filepath.Join(t.TempDir(), "Alma"), filepath.Join(t.TempDir(), "Chats")
	mk := func(parts ...string) string {
		t.Helper()
		p := filepath.Join(parts...)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	file := func(parts ...string) {
		t.Helper()
		p := filepath.Join(parts...)
		mk(filepath.Dir(p))
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const day = "2026-12-01"
	add := func(id, path string, session int, host any) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, is_session, remote_host_id) VALUES (?, ?, ?, ?, ?)`, id, path, id, session, host); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO chat_threads VALUES (?, ?)`, "t-"+id, id); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]string{}
	row := func(id, slug string, session int, host any, follows bool) {
		p := filepath.Join(old, day, slug)
		add(id, p, session, host)
		want[id] = p
		if follows {
			want[id] = filepath.Join(now, day, slug)
		}
	}

	// Moved, and gone from the old place (its folders may all be empty).
	row("gone", "gone", 1, nil, true)
	mk(now, day, "gone", "outputs")
	// Moved, and made again empty by a command.
	row("again", "again", 1, "", true)
	mk(old, day, "again", "outputs")
	file(old, day, "again", ".DS_Store")
	file(now, day, "again", "outputs", "report.md")
	// Still where it was, with files of its own.
	row("stays", "stays", 1, nil, false)
	file(old, day, "stays", "work", "a.py")
	file(now, day, "stays", "work", "b.py")
	// Both empty: nothing says which.
	row("empty", "empty", 1, nil, false)
	mk(old, day, "empty")
	mk(now, day, "empty")
	// Not moved anywhere.
	row("lost", "lost", 1, nil, false)
	// A project, another computer's folder: not chat folders of this one.
	row("project", "project", 0, nil, false)
	file(now, day, "project", "x")
	row("remote", "remote", 1, "host-1", false)
	file(now, day, "remote", "x")
	// The new place is another chat's already.
	row("taken", "taken", 1, nil, false)
	file(now, day, "taken", "x")
	add("holder", filepath.Join(now, day, "taken"), 1, nil)
	want["holder"] = filepath.Join(now, day, "taken")
	// Not under a day folder: not one Alma made.
	add("odd", filepath.Join(old, "notes", "odd"), 1, nil)
	want["odd"] = filepath.Join(old, "notes", "odd")
	file(now, "notes", "odd", "x")

	paths := func() map[string]string {
		t.Helper()
		got := map[string]string{}
		rows, err := db.Query(`SELECT id, path FROM workspaces`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var id, p string
			if err := rows.Scan(&id, &p); err != nil {
				t.Fatal(err)
			}
			got[id] = p
		}
		return got
	}

	svc := &Service{
		DB:          func() *sql.DB { return db },
		SessionRoot: func(context.Context, *sql.DB) (string, error) { return now, nil },
	}
	// A turn moves its own chat only.
	if n := svc.FollowRoot(ctx, "t-again"); n != 1 {
		t.Fatalf("one chat: %d moved", n)
	}
	if got := paths(); got["again"] != want["again"] || got["gone"] != filepath.Join(old, day, "gone") {
		t.Fatalf("one chat: again %q, gone %q", got["again"], got["gone"])
	}
	if n := svc.FollowRoot(ctx, "t-stays"); n != 0 {
		t.Fatalf("a chat with files of its own: %d moved", n)
	}
	// The rest in one go, and nothing left for the next.
	if n := svc.FollowRoot(ctx, ""); n != 1 {
		t.Fatalf("every chat: %d moved", n)
	}
	for id, p := range paths() {
		if p != want[id] {
			t.Errorf("%s: %q, want %q", id, p, want[id])
		}
	}
	if n := svc.FollowRoot(ctx, ""); n != 0 {
		t.Fatalf("again: %d moved", n)
	}
	// Nothing on disk was touched.
	if _, err := os.Stat(filepath.Join(old, day, "again", "outputs")); err != nil {
		t.Errorf("the old folder: %v", err)
	}
}
