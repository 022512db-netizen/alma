package threadshttp

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestG25FixStuckToolStates(t *testing.T) {
	db, _, svc := setupB26(t)
	thread(t, db, "t", "T", `{"activePath":["u1","t--a1"]}`)
	message(t, db, "u1", "t", "", "2026-01-01T00:00:01.000Z", "2026-01-01T00:00:01.000Z")
	message(t, db, "t--a1", "t", "", "2026-01-01T00:00:02.000Z", "2026-01-01T00:00:02.000Z")
	exec(t, db, `UPDATE chat_messages SET message = ?, metadata = '{"model":"p:m"}' WHERE id = 't--a1'`,
		`{"id":"a1","role":"assistant","parts":[{"type":"reasoning","text":"r","state":"streaming"},{"type":"tool-bash","toolCallId":"c1","state":"input-available","input":{}},{"type":"tool-bash","toolCallId":"c2","state":"output-available","output":"x"},{"type":"text","text":"hi"}]}`)
	var reindexed []string
	svc.Reindex = func(_ context.Context, _ *sql.DB, id string) (bool, error) {
		reindexed = append(reindexed, id)
		return true, nil
	}
	row := svc.FixStuckToolStates(context.Background(), "t--a1", "Generation failed")
	if row == nil {
		t.Fatal("nothing fixed")
	}
	var msg, md string
	db.QueryRow(`SELECT message, metadata FROM chat_messages WHERE id = 't--a1'`).Scan(&msg, &md)
	want := `{"id":"a1","role":"assistant","parts":[{"type":"reasoning","text":"r","state":"done"},{"type":"tool-bash","toolCallId":"c1","state":"output-error","input":{},"errorText":"Generation failed"},{"type":"tool-bash","toolCallId":"c2","state":"output-available","output":"x"},{"type":"text","text":"hi"}]}`
	if msg != want {
		t.Fatalf("message\n got %s\nwant %s", msg, want)
	}
	if !strings.HasPrefix(md, `{"model":"p:m","_stuckStateFixed":`) {
		t.Fatalf("metadata %s", md)
	}
	if len(reindexed) != 1 || reindexed[0] != "t--a1" {
		t.Fatalf("reindexed %v", reindexed)
	}
	if m, _ := jsonx.AsObject(row.Val("metadata")); m == nil || m.Val("_stuckStateFixed") == nil {
		t.Fatalf("broadcast row %s", jsonx.Marshal(row))
	}
	if svc.FixStuckToolStates(context.Background(), "t--a1", "Generation failed") != nil {
		t.Fatal("a settled row was rewritten")
	}
	if svc.FixStuckToolStates(context.Background(), "u1", "Generation failed") != nil {
		t.Fatal("a user row was rewritten")
	}
}

func TestG25DiscardFailedAssistant(t *testing.T) {
	db, _, svc := setupB26(t)
	thread(t, db, "t", "T", `{"activePath":["u1","t--a1"],"savedTails":{"t--a1":[],"x":["y"]},"k":1}`)
	message(t, db, "u1", "t", "", "2026-01-01T00:00:01.000Z", "2026-01-01T00:00:01.000Z")
	message(t, db, "t--a1", "t", "", "2026-01-01T00:00:02.000Z", "2026-01-01T00:00:02.000Z")
	message(t, db, "t--a0", "t", "", "2026-01-01T00:00:02.000Z", "2026-01-01T00:00:02.000Z")
	exec(t, db, `UPDATE chat_messages SET message = '{"id":"a","role":"assistant","parts":[]}' WHERE id IN ('t--a1','t--a0')`)
	ctx := context.Background()
	if svc.DiscardFailedAssistant(ctx, "t", "t--a0") != nil {
		t.Fatal("a row off the tail was discarded")
	}
	if svc.DiscardFailedAssistant(ctx, "t", "u1") != nil || svc.DiscardFailedAssistant(ctx, "other", "t--a1") != nil {
		t.Fatal("a user row or another thread's row was discarded")
	}
	row := svc.DiscardFailedAssistant(ctx, "t", "t--a1")
	if row == nil {
		t.Fatal("not discarded")
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM chat_messages WHERE id = 't--a1'`).Scan(&n)
	if n != 0 {
		t.Fatal("the row is still there")
	}
	var meta string
	db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = 't'`).Scan(&meta)
	if meta != `{"activePath":["u1"],"savedTails":{"x":["y"]},"k":1}` {
		t.Fatalf("metadata %s", meta)
	}
	if m, _ := jsonx.AsObject(row.Val("metadata")); m == nil || len(m.Val("activePath").([]any)) != 1 {
		t.Fatalf("thread row %s", jsonx.Marshal(row))
	}
}
