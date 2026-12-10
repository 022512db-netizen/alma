package threadshttp

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG231BranchIndex: a branch's copies are indexed in Go while Node is
// idle; an assistant copy that mentions an image is still Node's.
func TestG231BranchIndex(t *testing.T) {
	run := func(t *testing.T, idle bool) (node *fakeNode, reindexed []string, clues chan string, db *sql.DB) {
		node = &fakeNode{}
		db = routetest.DB(t, schema)
		clues = make(chan string, 4)
		var mu sync.Mutex
		reg := router.New("")
		Register(reg, &Service{DB: func() *sql.DB { return db }, Node: node.call,
			ThreadSync: func(context.Context, string, any) error { return nil },
			NodeIdle:   func() bool { return idle },
			Reindex: func(_ context.Context, _ *sql.DB, id string) (bool, error) {
				mu.Lock()
				reindexed = append(reindexed, id)
				mu.Unlock()
				return true, nil
			},
			IdleTimeClues: func(_ context.Context, id string) bool { clues <- id; return true },
		})
		thread(t, db, "t", "T", `{"activePath":["u","a","g"],"_activePathRebuilt":true,"chronology":`+chron0+`}`)
		row(t, db, "u", "t", "", t0, userHello)
		row(t, db, "a", "t", "u", t1, `{"id":"a","role":"assistant","parts":[{"type":"text","text":"hi"}]}`)
		row(t, db, "g", "t", "a", t2, `{"id":"g","role":"assistant","parts":[{"type":"text","text":"an image of a cat"}]}`)
		routetest.Obj(t, reg, "POST", "/api/threads/t/branch", `{"targetMessageId":"g"}`, 201)
		return
	}
	copyOf := func(t *testing.T, db *sql.DB, role, text string) string {
		t.Helper()
		var id string
		if err := db.QueryRow(`SELECT id FROM chat_messages WHERE thread_id != 't' AND message LIKE ? AND message LIKE ?`, `%"role":"`+role+`"%`, "%"+text+"%").Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}

	t.Run("idle", func(t *testing.T) {
		node, reindexed, clues, db := run(t, true)
		user, text, img := copyOf(t, db, "user", "hello world"), copyOf(t, db, "assistant", `"hi"`), copyOf(t, db, "assistant", "image of a cat")
		if len(node.ops) != 1 || node.ops[0] != `{"op":"index-messages","messageIds":["`+img+`"]}` {
			t.Fatalf("node ops %v", node.ops)
		}
		if strings.Join(reindexed, ",") != user+","+text {
			t.Fatalf("reindexed %v", reindexed)
		}
		select {
		case id := <-clues:
			if id != user {
				t.Fatalf("clues for %s", id)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no time clues read")
		}
	})
	t.Run("node up", func(t *testing.T) {
		node, reindexed, _, _ := run(t, false)
		if len(node.ops) != 1 || strings.Count(node.ops[0], ",") != 3 || len(reindexed) != 0 {
			t.Fatalf("node ops %v, reindexed %v", node.ops, reindexed)
		}
	})
	t.Run("kill switch", func(t *testing.T) {
		t.Setenv("ALMA_NODE_BRANCH_INDEX", "1")
		node, reindexed, _, _ := run(t, true)
		if len(node.ops) != 1 || strings.Count(node.ops[0], ",") != 3 || len(reindexed) != 0 {
			t.Fatalf("node ops %v, reindexed %v", node.ops, reindexed)
		}
	})
}
