package threadshttp

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestG279ACPContinueRow: the 'continue' user message of a Node-less ACP
// turn is written at the active path's end, indexed and broadcast, and its
// time clues asked for.
func TestG279ACPContinueRow(t *testing.T) {
	db, _, svc := setupB26(t)
	thread(t, db, "t", "T", `{"activePath":["a1","a2"]}`)
	message(t, db, "a1", "t", "", "2026-01-01T00:00:01.000Z", "2026-01-01T00:00:01.000Z")
	message(t, db, "a2", "t", "a1", "2026-01-01T00:00:02.000Z", "2026-01-01T00:00:02.000Z")
	var reindexed []string
	svc.Reindex = func(_ context.Context, _ *sql.DB, id string) (bool, error) {
		reindexed = append(reindexed, id)
		return true, nil
	}
	svc.NodeIdle = func() bool { return true }
	var mu sync.Mutex
	clues := make(chan string, 1)
	svc.IdleTimeClues = func(_ context.Context, id string) bool { clues <- id; return true }
	var sent []string
	push := func(_ context.Context, typ string, data any) error {
		mu.Lock()
		sent = append(sent, typ+" "+string(jsonx.Marshal(data)))
		mu.Unlock()
		return nil
	}
	if !svc.ACPContinueRow(context.Background(), "t", push) {
		t.Fatal("not written")
	}
	var id, msg, md, slot, parent string
	var depth float64
	if err := db.QueryRow(`SELECT id, message, metadata, slot_id, parent_id, depth FROM chat_messages WHERE id LIKE 't--user-acp-continue-%'`).Scan(&id, &msg, &md, &slot, &parent, &depth); err != nil {
		t.Fatal(err)
	}
	ui := strings.TrimPrefix(id, "t--")
	if want := `{"id":"` + ui + `","role":"user","parts":[{"type":"text","text":"continue"}]}`; msg != want || md != "{}" {
		t.Fatalf("row %s %s", msg, md)
	}
	if slot != id || parent != "a2" || depth != 2 {
		t.Fatalf("slot %s parent %s depth %v", slot, parent, depth)
	}
	var tmeta string
	db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = 't'`).Scan(&tmeta)
	if !strings.Contains(tmeta, `"activePath":["a1","a2","`+id+`"]`) {
		t.Fatalf("thread metadata %s", tmeta)
	}
	if len(reindexed) != 1 || reindexed[0] != id || len(sent) != 1 || !strings.HasPrefix(sent[0], "message_added ") {
		t.Fatal(reindexed, sent)
	}
	if got := <-clues; got != id {
		t.Fatal(got)
	}
}
