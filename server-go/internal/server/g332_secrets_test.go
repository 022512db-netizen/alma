package server

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

// g332Key is a made-up keychain key (the bytes 1..32).
const g332Key = "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA="

func g332DB(t *testing.T) *Server {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "chat_threads.db")
	if _, err := schema.Migrate(context.Background(), dbPath); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &Server{db: db, nodeEnv: []string{"ALMA_SAFE_STORAGE_KEY=" + g332Key}}
}

// The boot seals plain secrets in Go instead of starting Node for it.
func TestG332BootSeals(t *testing.T) {
	t.Setenv("ALMA_NODE_SECRET_VALUES", "")
	ctx := context.Background()
	s := g332DB(t)
	db := s.DB()
	if _, err := db.Exec(`INSERT INTO secrets (name, encrypted_value, note, env, created_at, updated_at) VALUES ('GH_TOKEN', 'plain:bWFkZS11cC12YWx1ZQ==', NULL, 1, 'c', 'u')`); err != nil {
		t.Fatal(err)
	}
	if got := plainSecretsNeed(ctx, db, g332Key); got != "" {
		t.Fatalf("need %q", got)
	}
	var enc string
	if err := db.QueryRow(`SELECT encrypted_value FROM secrets WHERE name = 'GH_TOKEN'`).Scan(&enc); err != nil || !strings.HasPrefix(enc, "enc:") {
		t.Fatalf("not sealed: %q %v", enc, err)
	}
	if _, err := db.Exec(`INSERT INTO secrets (name, encrypted_value, note, env, created_at, updated_at) VALUES ('P2', 'plain:bWFkZS11cC12YWx1ZQ==', NULL, 1, 'c', 'u')`); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ALMA_NODE_SECRET_VALUES", "1")
	if got := plainSecretsNeed(ctx, db, g332Key); got != "secrets to seal" {
		t.Fatalf("kill switch: %q", got)
	}
}

// A secret Go does not open as Node does keeps the turn's Bash on Node.
func TestG332BashBlockLeavesToNode(t *testing.T) {
	t.Setenv("ALMA_NODE_WIN_BASH", "")
	t.Setenv("ALMA_NODE_SECRET_VALUES", "")
	if runtime.GOOS == "windows" {
		t.Setenv("ALMA_NODE_WIN_PWSH", "")
	}
	ctx := context.Background()
	s := g332DB(t)
	db := s.DB()
	// "enc:" + base64("v10xxxx"): a value Electron Alma's safeStorage sealed.
	if _, err := db.Exec(`INSERT INTO secrets (name, encrypted_value, note, env, created_at, updated_at) VALUES ('OLD', 'enc:djEweHh4eA==', NULL, 1, 'c', 'u')`); err != nil {
		t.Fatal(err)
	}
	if b, why := s.goBashBlock(ctx, db, "t1"); b != nil || why != "secrets: a secret only Node opens" {
		t.Fatalf("%+v %q", b, why)
	}
	t.Setenv("ALMA_NODE_SECRET_VALUES", "1")
	if b, why := s.goBashBlock(ctx, db, "t1"); b != nil || !strings.Contains(why, "secrets are set") {
		t.Fatalf("kill switch: %+v %q", b, why)
	}
}
