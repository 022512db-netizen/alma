package discord

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/store"
)

// TestG359SystemProxyGo: with Go reading the OS proxy settings, a "system"
// proxy no longer sends Discord's socket, REST wire or sends to Node.
func TestG359SystemProxyGo(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), store.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL, created_at TEXT, updated_at TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO app_settings (id, settings_data) VALUES ('default', ?)`, `{"network":{"proxy":{"enabled":true,"type":"system"}}}`); err != nil {
		t.Fatal(err)
	}
	dbf := func() *sql.DB { return db }
	ctx := context.Background()
	node := New(Config{DB: dbf})
	if !node.defers(ctx, "wss://gateway.discord.gg") || !node.systemProxyNode(ctx, "discord.com") {
		t.Fatal("Node's system proxy: Go must defer")
	}
	goRT := New(Config{DB: dbf, SystemProxyGo: true})
	if goRT.defers(ctx, "wss://gateway.discord.gg") || goRT.systemProxyNode(ctx, "discord.com") {
		t.Fatal("Go's system proxy: nothing defers")
	}
}
