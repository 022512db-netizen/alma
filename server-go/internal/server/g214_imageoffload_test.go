package server

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// G214: the threshold is read from the settings row as Node reads it.
func TestG214ImageOffloadSetting(t *testing.T) {
	ctx := context.Background()
	db := routetest.DB(t, `CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL)`)
	if at, ok := imageOffloadSetting(ctx, db); !ok || at != 16 {
		t.Fatalf("no row: %d %t", at, ok)
	}
	for raw, want := range map[string]int{`{}`: 16, `{"chat":{}}`: 16, `{"chat":{"imageOffloadAt":0}}`: 0, `{"chat":{"imageOffloadAt":30.5}}`: 30, `{"chat":{"imageOffloadAt":1}}`: 2} {
		if _, err := db.Exec(`INSERT OR REPLACE INTO app_settings (id, settings_data) VALUES ('default', ?)`, raw); err != nil {
			t.Fatal(err)
		}
		if at, ok := imageOffloadSetting(ctx, db); !ok || at != want {
			t.Errorf("%s: %d %t, want %d", raw, at, ok, want)
		}
	}
	db.Exec(`UPDATE app_settings SET settings_data = 'not json'`)
	if _, ok := imageOffloadSetting(ctx, db); ok {
		t.Error("bad JSON: read")
	}
	if _, ok := imageOffloadSetting(ctx, routetest.DB(t, `CREATE TABLE x (id TEXT)`)); ok {
		t.Error("no table: read")
	}
}
