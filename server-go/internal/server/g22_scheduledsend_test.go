package server

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/store"
)

// restoreScheduledSends' scan: a send still to go out starts Node at boot.
func TestScheduledSendBootNeed(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), store.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.Exec(`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, metadata TEXT)`); err != nil {
		t.Fatal(err)
	}
	ins := func(id, meta string) {
		if _, err := db.Exec(`INSERT INTO chat_threads VALUES (?, ?)`, id, meta); err != nil {
			t.Fatal(err)
		}
	}
	ins("t0", `{}`)
	ins("t1", `{"scheduledSend":null,"note":"scheduledSend"}`)
	ins("t2", `{"scheduledSend":{"text":"  ","at":5}}`)
	ins("t3", `{"scheduledSend":{"text":"继续","at":"soon"}}`)
	ins("t4", `["scheduledSend"]`)
	if n, sure := scheduledSends(ctx, db); n != 0 || !sure {
		t.Fatalf("none: %d %v", n, sure)
	}
	if r := scheduledSendBootNeed(ctx, db); r != "" {
		t.Fatalf("boot: %q", r)
	}
	ins("t5", `{"scheduledSend":{"text":"继续","at":1800000000000,"createdAt":1}}`)
	if n, sure := scheduledSends(ctx, db); n != 1 || !sure {
		t.Fatalf("one: %d %v", n, sure)
	}
	if r := scheduledSendBootNeed(ctx, db); r != "scheduled sends" {
		t.Fatalf("boot: %q", r)
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_SCHEDULEDSEND", "1")
	if r := scheduledSendBootNeed(ctx, db); r != "" {
		t.Fatalf("kill switch: %q", r)
	}
}
