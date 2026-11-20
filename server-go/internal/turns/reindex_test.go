package turns

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestTurnReindex: the settle-time reindex goes to Runner.RowReindex (Go);
// Node's row op "reindex" runs only when it hands the row back (ErrNode),
// under ALMA_NODE_ROW_REINDEX=1, or without an id, a DB or RowReindex. An
// error Go owns is logged, not retried in Node (Node logs and skips its own).
func TestTurnReindex(t *testing.T) {
	b := newFakeBridge()
	db := &sql.DB{}
	var goCalls []string
	r := &Runner{Bridge: b, DB: func() *sql.DB { return db }, RowReindex: func(_ context.Context, got *sql.DB, id string) (bool, error) {
		if got != db {
			t.Fatal("not the runner's DB")
		}
		goCalls = append(goCalls, id)
		switch id {
		case "node":
			return false, errors.New("msgindex: needs Node")
		case "fail":
			return true, errors.New("disk I/O")
		}
		return true, nil
	}}
	tt := &turn{r: r, p: &nodebridge.TurnPrepareResponse{TurnID: "x"}}
	nodeReindexes := func() int {
		n := 0
		for _, op := range b.ops() {
			if op == nodebridge.RowReindex {
				n++
			}
		}
		return n
	}
	check := func(what string, wantGo, wantNode int) {
		t.Helper()
		if len(goCalls) != wantGo || nodeReindexes() != wantNode {
			t.Fatalf("%s: Go %v, Node %d (want %d, %d)", what, goCalls, nodeReindexes(), wantGo, wantNode)
		}
	}
	tt.reindex("settle", "a")
	check("in Go", 1, 0)
	tt.reindex("settle", "fail")
	check("Go's error", 2, 0)
	tt.reindex("finalize", "node")
	check("ErrNode", 3, 1)
	tt.reindex("settle", "")
	check("no id", 3, 2)
	t.Setenv("ALMA_NODE_ROW_REINDEX", "1")
	tt.reindex("settle", "a")
	check("kill switch", 3, 3)
	t.Setenv("ALMA_NODE_ROW_REINDEX", "")
	r.RowReindex = nil
	tt.reindex("settle", "a")
	check("no RowReindex", 3, 4)
	sub := &turn{r: &Runner{Bridge: &subagentBridge{}, DB: r.DB, RowReindex: func(context.Context, *sql.DB, string) (bool, error) {
		t.Fatal("a subagent run's row is not a chat row")
		return true, nil
	}}, p: &nodebridge.TurnPrepareResponse{TurnID: "s"}}
	sub.reindex("settle", "a")
}
