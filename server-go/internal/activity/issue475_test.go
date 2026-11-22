package activity

import (
	"fmt"
	"testing"
)

// #475: a busy session's first events are app switches; visits and titles
// are read by kind, past any LIMIT over all kinds.
func TestEventsByKindPastTheLimit(t *testing.T) {
	f := setup(t)
	for i := 0; i < 300; i++ {
		f.exec(t, `INSERT INTO activity_events (id, session_id, timestamp, kind, app_name, data, created_at) VALUES (?, 's', ?, 'app_focus', 'Code', '{}', 1)`, fmt.Sprint("f", i), i)
	}
	f.exec(t, `INSERT INTO activity_events (id, session_id, timestamp, kind, app_name, data, created_at) VALUES
		('v', 's', 400, 'browser_visit', 'Chrome', '{"url":"https://a.com/","title":"A"}', 1),
		('w', 's', 401, 'window_title', 'Code', '{"title":"main.go"}', 1)`)
	all, err := listEventObjs(f.db, "s", 200)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range all {
		if e.kind != "app_focus" {
			t.Fatalf("first 200 hold %s", e.kind)
		}
	}
	got, err := listEventObjs(f.db, "s", 1000, "browser_visit", "window_title")
	if err != nil || len(got) != 2 || got[0].kind != "browser_visit" || got[1].kind != "window_title" {
		t.Fatalf("by kind: %v %v", got, err)
	}
}

// #475: the journal report has its own kind, so the stats summary can't
// overwrite it; one written into "daily" before that still reads.
func TestReportCacheKind(t *testing.T) {
	f := setup(t)
	f.exec(t, `INSERT INTO activity_summaries (id, kind, date_key, summary, stats, model, is_partial, created_at, updated_at)
		VALUES ('daily:2026-01-02', 'daily', '2026-01-02', NULL, '{"report":"# old"}', NULL, 0, 1, 1)`)
	if c, err := readReportCache(f.db, "2026-01-02"); err != nil || c == nil || c.markdown != "# old" {
		t.Fatalf("legacy: %v %v", c, err)
	}
	if err := writeReportCache(f.db, "2026-01-02", "# new\nbody", reportStats{}, nil, false, 5); err != nil {
		t.Fatal(err)
	}
	// The daily stats summary rewrites its own row.
	f.exec(t, `UPDATE activity_summaries SET stats = '{"totalActiveMinutes":5}' WHERE kind = 'daily'`)
	if c, err := readReportCache(f.db, "2026-01-02"); err != nil || c == nil || c.markdown != "# new\nbody" {
		t.Fatalf("own kind: %v %v", c, err)
	}
	var n int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM activity_summaries WHERE kind = 'daily_report'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("daily_report rows: %d %v", n, err)
	}
}
