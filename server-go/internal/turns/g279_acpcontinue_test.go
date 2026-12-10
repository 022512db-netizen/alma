package turns

import (
	"context"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG279ACPContinueLocal: a Node-less ACP turn's continuation after a
// denial is Go's — the 'continue' row written, the next bubble's ids and
// its place after it — and Node's bridge is never asked.
func TestG279ACPContinueLocal(t *testing.T) {
	db := routetest.DB(t, `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, metadata TEXT);`)
	tr := nodeLessTurn(t, db, t.TempDir())
	if _, _, err := tr.acpContinue(); err != ErrNodeLess {
		t.Fatalf("no row writer: %v", err)
	}
	var threads []string
	tr.r.ACPContinueRow = func(_ context.Context, threadID string) bool {
		threads = append(threads, threadID)
		_, err := db.Exec(`INSERT INTO chat_threads (id, metadata) VALUES ('th', '{"activePath":["a1","th--user-acp-continue-1"]}')`)
		return err == nil
	}
	cr, ins, err := tr.acpContinue()
	if err != nil || cr.Aborted || len(threads) != 1 || threads[0] != "th" {
		t.Fatal(cr, err, threads)
	}
	if cr.MessageStorageID != "th--"+cr.UIMessageID || cr.UIMessageID == "" {
		t.Fatalf("%+v", cr)
	}
	if want := `{"parentId":"th--user-acp-continue-1","slotId":null,"depth":2,"appendToActivePath":true}`; string(ins) != want {
		t.Fatalf("insert %s", ins)
	}
	// Not written: an error, the turn ends as before.
	tr.r.ACPContinueRow = func(context.Context, string) bool { return false }
	if _, _, err := tr.acpContinue(); err == nil || !strings.Contains(err.Error(), "not written") {
		t.Fatal(err)
	}
	tr.abort()
	if cr, _, err := tr.acpContinue(); err != nil || !cr.Aborted {
		t.Fatal(cr, err)
	}
}
