package turns

import (
	"context"
	"database/sql"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// A turn stopped (or superseded by a resend with another model) during its
// pre-send compaction must not write its model back over the turn that
// replaced it (X: Xezn_w). Node's markGenerating has the same guard
// (turnMayMarkGenerating).
func TestPresendGeneratingSkipsAStoppedTurn(t *testing.T) {
	db := routetest.DB(t, `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, is_generating INTEGER NOT NULL DEFAULT 0, model TEXT, updated_at TEXT);`)
	if _, err := db.Exec(`INSERT INTO chat_threads (id, is_generating, model) VALUES ('th1', 1, 'p:new-model')`); err != nil {
		t.Fatal(err)
	}
	r := &Runner{DB: func() *sql.DB { return db }, Threads: &fakeThreads{}}
	read := func() string {
		var m string
		if err := db.QueryRow(`SELECT model FROM chat_threads WHERE id = 'th1'`).Scan(&m); err != nil {
			t.Fatal(err)
		}
		return m
	}

	old := &turn{r: r, p: &nodebridge.TurnPrepareResponse{TurnID: "old", ThreadID: "th1"}, cancel: func() {}}
	old.abort()
	if err := old.presendGenerating(context.Background(), "p:old-model"); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != "p:new-model" {
		t.Fatalf("a stopped turn wrote its model back: %q", got)
	}

	live := &turn{r: r, p: &nodebridge.TurnPrepareResponse{TurnID: "live", ThreadID: "th1"}, cancel: func() {}}
	if err := live.presendGenerating(context.Background(), "p:live-model"); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != "p:live-model" {
		t.Fatalf("a live turn's model = %q", got)
	}
}
