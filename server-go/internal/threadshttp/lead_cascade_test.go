package threadshttp

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestLeadStatusCascadeUpdateAndRestore(t *testing.T) {
	db := routetest.DB(t, schema)
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	now := "2026-12-15T10:00:00.000Z"
	ins := func(id, title, meta string, gen int) {
		mustExec(`INSERT INTO "chat_threads" ("id","title","is_generating","is_favorited","is_favorite_pinned","is_incognito","enable_artifacts","reasoning_effort","metadata","created_at","updated_at")
			VALUES (?,?,?,0,0,0,0,'medium',?,?,?)`, id, title, gen, meta, now, now)
	}
	ins("lead", "Main Lead", `{"gtdStatus":"inbox"}`, 0)
	ins("k1", "Child 1", `{"gtdStatus":"inbox","leadParentId":"lead"}`, 0)
	ins("k2", "Child 2", `{"gtdStatus":"todo","leadParentId":"lead"}`, 0)
	ins("k3", "Already Archived", `{"gtdStatus":"archived","leadParentId":"lead"}`, 0)
	ins("gk1", "Grandchild", `{"gtdStatus":"in_progress","leadParentId":"k1"}`, 0)
	ins("legacy", "Legacy Child", `{"gtdStatus":"inbox"}`, 0) // only in leads.json callback
	ins("other", "Unrelated", `{"gtdStatus":"inbox"}`, 0)

	var events []string
	svc := &Service{
		DB: func() *sql.DB { return db },
		ThreadSync: func(_ context.Context, typ string, data any) error {
			if o, ok := jsonx.AsObject(data); ok {
				if id, ok := o.Val("id").(string); ok {
					events = append(events, typ+":"+id)
				}
			}
			return nil
		},
		LeadChildren: func(parentID string) []string {
			if parentID == "lead" {
				return []string{"legacy"}
			}
			return nil
		},
	}
	reg := router.New("")
	Register(reg, svc)

	metaOf := func(id string) map[string]any {
		t.Helper()
		var raw string
		if err := db.QueryRow(`SELECT "metadata" FROM "chat_threads" WHERE "id" = ?`, id).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		m := map[string]any{}
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}

	// 1. Mark Lead Done -> cascades to k1, k2, gk1, legacy; skips already-archived k3 and unrelated other.
	events = nil
	routetest.Obj(t, reg, "PUT", "/api/threads/lead", `{"metadata":{"gtdStatus":"done"},"skipUpdatedAt":true}`, 200)
	for _, id := range []string{"lead", "k1", "k2", "gk1", "legacy"} {
		if got := metaOf(id)["gtdStatus"]; got != "done" {
			t.Fatalf("%s gtdStatus = %v, want done", id, got)
		}
	}
	if got := metaOf("k3")["gtdStatus"]; got != "archived" {
		t.Fatalf("already-archived k3 downgraded to %v", got)
	}
	if got := metaOf("other")["gtdStatus"]; got != "inbox" {
		t.Fatalf("unrelated thread changed to %v", got)
	}
	if len(events) < 5 {
		t.Fatalf("expected thread_updated broadcasts for parent + 4 children, got %v", events)
	}

	// 2. Manual status change on k2 clears leadStatusCascade so parent Undo won't clobber it.
	routetest.Obj(t, reg, "PUT", "/api/threads/k2", `{"metadata":{"gtdStatus":"in_progress"},"skipUpdatedAt":true}`, 200)
	if metaOf("k2")["leadStatusCascade"] != nil {
		t.Fatalf("manual edit left stale leadStatusCascade: %v", metaOf("k2"))
	}

	// 3. Unrelated metadata edit on already-done parent (e.g. adding labelIds) does NOT re-cascade to k2.
	routetest.Obj(t, reg, "PUT", "/api/threads/lead", `{"metadata":{"gtdStatus":"done","labelIds":["l1"]},"skipUpdatedAt":true}`, 200)
	if got := metaOf("k2")["gtdStatus"]; got != "in_progress" {
		t.Fatalf("label edit on already-done parent clobbered k2: %v", got)
	}

	// 4. Undo parent Done -> inbox restores k1 (inbox), gk1 (in_progress), legacy (inbox), leaves k2 (in_progress) and k3 (archived).
	routetest.Obj(t, reg, "PUT", "/api/threads/lead", `{"metadata":{"gtdStatus":"inbox"},"skipUpdatedAt":true}`, 200)
	if got := metaOf("k1")["gtdStatus"]; got != "inbox" {
		t.Fatalf("k1 restore = %v, want inbox", got)
	}
	if got := metaOf("gk1")["gtdStatus"]; got != "in_progress" {
		t.Fatalf("gk1 restore = %v, want in_progress", got)
	}
	if got := metaOf("legacy")["gtdStatus"]; got != "inbox" {
		t.Fatalf("legacy restore = %v, want inbox", got)
	}
	if got := metaOf("k2")["gtdStatus"]; got != "in_progress" {
		t.Fatalf("k2 should remain in_progress, got %v", got)
	}
	if got := metaOf("k3")["gtdStatus"]; got != "archived" {
		t.Fatalf("k3 should remain archived, got %v", got)
	}

	// 5. Archive parent skips generating child k1, archives k2, then Unarchive restores k2 to in_progress.
	svc.Busy = func(id string) bool { return id == "k1" }
	routetest.Obj(t, reg, "PUT", "/api/threads/lead", `{"metadata":{"gtdStatus":"archived","archivedFrom":"inbox"},"skipUpdatedAt":true}`, 200)
	if got := metaOf("k1")["gtdStatus"]; got != "inbox" {
		t.Fatalf("generating child k1 was archived: %v", got)
	}
	if got := metaOf("k2")["gtdStatus"]; got != "archived" {
		t.Fatalf("k2 not archived: %v", got)
	}
	if got := metaOf("k2")["archivedFrom"]; got != "in_progress" {
		t.Fatalf("k2 archivedFrom = %v, want in_progress", got)
	}
	routetest.Obj(t, reg, "PUT", "/api/threads/lead", `{"metadata":{"gtdStatus":"inbox","archivedFrom":null},"skipUpdatedAt":true}`, 200)
	if got := metaOf("k2")["gtdStatus"]; got != "in_progress" {
		t.Fatalf("k2 unarchive restore = %v, want in_progress", got)
	}
	if metaOf("k2")["archivedFrom"] != nil {
		t.Fatalf("k2 archivedFrom not cleared: %v", metaOf("k2"))
	}
}

func TestCreateThreadFromActiveLeadLinksParent(t *testing.T) {
	db := routetest.DB(t, schema)
	now := "2026-12-15T10:00:00.000Z"
	if _, err := db.Exec(`INSERT INTO "chat_threads" ("id","title","is_generating","is_favorited","is_favorite_pinned","is_incognito","enable_artifacts","reasoning_effort","metadata","created_at","updated_at")
		VALUES ('lead1','Lead',0,0,0,0,0,'medium','{}',?,?),('plain1','Plain',0,0,0,0,0,'medium','{}',?,?)`, now, now, now, now); err != nil {
		t.Fatal(err)
	}
	var attached [][2]string
	svc := &Service{
		DB:           func() *sql.DB { return db },
		ThreadSync:   func(context.Context, string, any) error { return nil },
		IsLeadThread: func(id string) bool { return id == "lead1" },
		AttachLeadChild: func(_ context.Context, leadID, childID string) {
			attached = append(attached, [2]string{leadID, childID})
		},
	}
	reg := router.New("")
	Register(reg, svc)

	// Created from active Lead -> stamps metadata.leadParentId and attaches.
	o := routetest.Obj(t, reg, "POST", "/api/threads", `{"title":"Sub task","fromThreadId":"lead1"}`, 201)
	meta, _ := jsonx.AsObject(o.Val("metadata"))
	if meta == nil || meta.Val("leadParentId") != "lead1" {
		t.Fatalf("expected leadParentId=lead1 on created thread, got %v", o)
	}
	if len(attached) != 1 || attached[0][0] != "lead1" || attached[0][1] != o.Val("id") {
		t.Fatalf("expected AttachLeadChild(lead1, %v), got %v", o.Val("id"), attached)
	}

	// Created from non-Lead thread -> does NOT stamp leadParentId or attach.
	o2 := routetest.Obj(t, reg, "POST", "/api/threads", `{"title":"Regular","fromThreadId":"plain1"}`, 201)
	meta2, _ := jsonx.AsObject(o2.Val("metadata"))
	if meta2 != nil && meta2.Val("leadParentId") != nil {
		t.Fatalf("non-lead caller should not stamp leadParentId: %v", o2)
	}
	if len(attached) != 1 {
		t.Fatalf("non-lead caller triggered attach: %v", attached)
	}
}

func TestAutoArchiveCascadesLeadChildren(t *testing.T) {
	db := routetest.DB(t, schema)
	old := "2026-12-01T00:00:00.000Z"
	fresh := "2026-12-15T11:00:00.000Z"
	if _, err := db.Exec(`INSERT INTO "chat_threads" ("id","title","is_generating","is_favorited","is_favorite_pinned","is_incognito","enable_artifacts","reasoning_effort","metadata","created_at","updated_at")
		VALUES ('lead','Lead',0,0,0,0,0,'medium','{"gtdStatus":"inbox"}',?,?),
		       ('child','Child',0,0,0,0,0,'medium','{"gtdStatus":"inbox","leadParentId":"lead"}',?,?),
		       ('busy','Busy Child',1,0,0,0,0,'medium','{"gtdStatus":"inbox","leadParentId":"lead"}',?,?)`,
		old, old, fresh, fresh, fresh, fresh); err != nil {
		t.Fatal(err)
	}
	var synced []string
	svc := &Service{
		DB: func() *sql.DB { return db },
		ThreadSync: func(_ context.Context, _ string, data any) error {
			if o, ok := jsonx.AsObject(data); ok {
				if id, ok := o.Val("id").(string); ok {
					synced = append(synced, id)
				}
			}
			return nil
		},
	}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	ids, err := svc.SweepInactive(context.Background(), 7, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != "lead" {
		t.Fatalf("SweepInactive ids = %v", ids)
	}
	var childStatus, busyStatus string
	_ = db.QueryRow(`SELECT json_extract(metadata, '$.gtdStatus') FROM chat_threads WHERE id = 'child'`).Scan(&childStatus)
	_ = db.QueryRow(`SELECT json_extract(metadata, '$.gtdStatus') FROM chat_threads WHERE id = 'busy'`).Scan(&busyStatus)
	if childStatus != "archived" {
		t.Fatalf("child status = %q, want archived", childStatus)
	}
	if busyStatus != "inbox" {
		t.Fatalf("generating child status = %q, want inbox", busyStatus)
	}
	if len(synced) != 2 || synced[0] != "lead" || synced[1] != "child" {
		t.Fatalf("expected broadcasts for [lead child], got %v", synced)
	}
}
