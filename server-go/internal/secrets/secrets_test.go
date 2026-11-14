package secrets

import (
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestList(t *testing.T) {
	db := routetest.DB(t, "")
	if _, err := List(db); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("no table: %v", err)
	}
	db.Exec(`CREATE TABLE secrets (name TEXT PRIMARY KEY, encrypted_value TEXT NOT NULL, note TEXT, env INTEGER NOT NULL DEFAULT 1, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
		INSERT INTO secrets VALUES ('B', 'enc:xyz', 'n', 1, 'c', 'u'), ('A', 'plain', NULL, 0, 'c2', 'u2')`)
	l, err := List(db)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"name":"B","note":"n","env":true,"createdAt":"c","updatedAt":"u","encrypted":true},{"name":"A","note":null,"env":false,"createdAt":"c2","updatedAt":"u2","encrypted":false}]`
	if got := jsonx.MarshalString(l); got != want {
		t.Fatalf("list = %s\nwant %s", got, want)
	}
}
