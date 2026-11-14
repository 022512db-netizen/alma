package usage

import (
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestStatus(t *testing.T) {
	db := routetest.DB(t, "")
	if _, err := Status(db); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("no table: %v", err)
	}
	db.Exec(`CREATE TABLE usage_migration_status (id INTEGER PRIMARY KEY CHECK (id = 1), status TEXT NOT NULL DEFAULT 'pending', total_count INTEGER DEFAULT 0, migrated_count INTEGER DEFAULT 0, last_migrated_id TEXT, started_at TEXT, completed_at TEXT, error_message TEXT)`)
	check := func(want string) {
		t.Helper()
		o, err := Status(db)
		if err != nil {
			t.Fatal(err)
		}
		if got := jsonx.MarshalString(o); got != want {
			t.Fatalf("status = %s\nwant %s", got, want)
		}
	}
	check(`{"status":"pending","progress":0,"total":0,"percentage":0}`)
	db.Exec(`INSERT INTO usage_migration_status (id, status, total_count, migrated_count, started_at) VALUES (1, 'running', 3, 1, 't0')`)
	check(`{"status":"running","progress":1,"total":3,"percentage":33.3,"startedAt":"t0","completedAt":null,"error":null}`)
	db.Exec(`UPDATE usage_migration_status SET total_count = 8, migrated_count = 1`)
	check(`{"status":"running","progress":1,"total":8,"percentage":12.5,"startedAt":"t0","completedAt":null,"error":null}`)
	db.Exec(`UPDATE usage_migration_status SET total_count = 0, migrated_count = NULL`)
	check(`{"status":"running","progress":null,"total":0,"percentage":0,"startedAt":"t0","completedAt":null,"error":null}`)
}

func TestJSRound(t *testing.T) {
	for in, want := range map[float64]float64{0.5: 1, 1.5: 2, 2.5: 3, -0.5: 0, -1.5: -1, 124.99999: 125} {
		if got := jsRound(in); got != want {
			t.Errorf("jsRound(%v) = %v, want %v", in, got, want)
		}
	}
}
