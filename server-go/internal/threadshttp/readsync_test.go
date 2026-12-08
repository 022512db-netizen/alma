package threadshttp

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestReadSync(t *testing.T) {
	node := &fakeNode{}
	db, reg, log := setupB22(t, node)
	thread(t, db, "t", "T", `{"a":1}`)
	db.Exec(`UPDATE chat_threads SET updated_at = 'u0' WHERE id = 't'`)

	if got := js(routetest.Obj(t, reg, "POST", "/api/threads/t/read", `{"at":100000}`, 200)); got != `{"readAt":100000}` {
		t.Fatalf("first: %s", got)
	}
	// A read from a device whose clock is behind never moves it back.
	if got := js(routetest.Obj(t, reg, "POST", "/api/threads/t/read", `{"at":90000}`, 200)); got != `{"readAt":100000}` {
		t.Fatalf("older: %s", got)
	}
	if got := js(routetest.Obj(t, reg, "POST", "/api/threads/t/read", `{"at":200000.5}`, 200)); got != `{"readAt":200000}` {
		t.Fatalf("newer: %s", got)
	}
	if m := meta(t, db, "t"); m != `{"a":1,"readAt":200000}` {
		t.Fatalf("metadata %s", m)
	}
	var updated string
	db.QueryRow(`SELECT updated_at FROM chat_threads WHERE id = 't'`).Scan(&updated)
	if updated != "u0" {
		t.Fatalf("a read moved the thread: updated_at %q", updated)
	}
	routetest.Obj(t, reg, "POST", "/api/threads/none/read", `{}`, 404)

	var sent []string
	for _, s := range *log {
		sent = append(sent, s.typ+" "+s.data)
	}
	if want := `thread_read {"threadId":"t","at":100000}|thread_read {"threadId":"t","at":200000}`; strings.Join(sent, "|") != want {
		t.Fatalf("broadcasts %s", strings.Join(sent, "|"))
	}
}
