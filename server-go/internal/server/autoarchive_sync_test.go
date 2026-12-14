package server

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/threadshttp"
	"github.com/yetone/alma/server-go/internal/wshub"
)

// A deferred PUT /api/settings (or Node-side settings write) reaches Go as a
// settings_updated syncBroadcast instead of s.Settings.AfterWrite; Go's
// auto-archiver must still be kicked because ALMA_GO_THREAD_AUTO_ARCHIVE=1
// keeps Node's ThreadAutoArchiver idle.
func TestSyncBroadcastSettingsKicksAutoArchive(t *testing.T) {
	const schema = `CREATE TABLE chat_threads (
		id TEXT PRIMARY KEY, title TEXT NOT NULL, model TEXT, tools TEXT, tools_compact_view INTEGER,
		prompt_app_id TEXT, workspace_id TEXT, artifact_workspace_id TEXT,
		is_generating INTEGER DEFAULT 0, is_favorited INTEGER DEFAULT 0, is_favorite_pinned INTEGER DEFAULT 0,
		favorite_pinned_order INTEGER, sidebar_pin_slot INTEGER, is_incognito INTEGER DEFAULT 0,
		enable_artifacts INTEGER DEFAULT 0, parent_thread_id TEXT, reasoning_effort TEXT, fast_mode INTEGER,
		skill_ids TEXT, metadata TEXT DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL
	);
	CREATE TABLE chat_messages (
		id TEXT PRIMARY KEY, thread_id TEXT NOT NULL, parent_id TEXT, slot_id TEXT, depth INTEGER NOT NULL,
		parent_tool_call_id TEXT, message TEXT NOT NULL, timestamp TEXT NOT NULL, metadata TEXT,
		created_at TEXT NOT NULL, updated_at TEXT NOT NULL
	);`
	db := routetest.DB(t, schema)
	old := time.Now().Add(-10 * 24 * time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")
	if _, err := db.Exec(`INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES ('stale', 'stale', '{}', ?, ?)`, old, old); err != nil {
		t.Fatal(err)
	}
	ths := &threadshttp.Service{
		DB:         func() *sql.DB { return db },
		ThreadSync: func(context.Context, string, any) error { return nil },
	}
	s := &Server{
		Registry:  router.New("all"),
		SettingsW: &wshub.Channel{Name: settings.Group},
		trash:     ths,
	}

	daysCh := make(chan float64, 4)
	daysCh <- 0 // startup pass: off
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		ths.RunAutoArchive(ctx, nil, func(context.Context) (float64, error) {
			select {
			case d := <-daysCh:
				return d, nil
			default:
				return 3, nil
			}
		})
		close(done)
	}()

	deadline := time.Now().Add(3 * time.Second)
	for len(daysCh) > 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !s.syncBroadcast("settings", []byte(`{"type":"settings_updated","data":{"chat":{"autoArchiveInactiveDays":3}}}`)) {
		t.Fatal("syncBroadcast returned false")
	}

	for {
		var status sql.NullString
		if err := db.QueryRow(`SELECT json_extract(metadata, '$.gtdStatus') FROM chat_threads WHERE id = 'stale'`).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status.String == "archived" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("syncBroadcast did not kick RunAutoArchive (status=%q)", status.String)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
}
