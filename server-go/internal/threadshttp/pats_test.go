package threadshttp

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestPatSync(t *testing.T) {
	node := &fakeNode{}
	db, reg, log := setupB22(t, node)
	thread(t, db, "t", "T", `{"a":1}`)
	db.Exec(`UPDATE chat_threads SET updated_at = 'u0' WHERE id = 't'`)

	if got := js(routetest.Obj(t, reg, "POST", "/api/threads/t/pat", `{"at":100000}`, 200)); got != `{"pats":[100000]}` {
		t.Fatalf("first: %s", got)
	}
	// A tap a moment later is the same pat: nothing written, nothing sent.
	if got := js(routetest.Obj(t, reg, "POST", "/api/threads/t/pat", `{"at":101500}`, 200)); got != `{"pats":[100000]}` {
		t.Fatalf("double tap: %s", got)
	}
	// An earlier pat from another phone lands in order.
	if got := js(routetest.Obj(t, reg, "POST", "/api/threads/t/pat", `{"at":50000.7}`, 200)); got != `{"pats":[50000,100000]}` {
		t.Fatalf("earlier: %s", got)
	}
	if m := meta(t, db, "t"); m != `{"a":1,"pats":[50000,100000]}` {
		t.Fatalf("metadata %s", m)
	}
	var updated string
	db.QueryRow(`SELECT updated_at FROM chat_threads WHERE id = 't'`).Scan(&updated)
	if updated != "u0" {
		t.Fatalf("a pat moved the thread: updated_at %q", updated)
	}
	routetest.Obj(t, reg, "POST", "/api/threads/none/pat", `{}`, 404)

	var sent []string
	for _, s := range *log {
		sent = append(sent, s.typ+" "+s.data)
	}
	if want := `pats_updated {"threadId":"t","pats":[100000]}|pats_updated {"threadId":"t","pats":[50000,100000]}`; strings.Join(sent, "|") != want {
		t.Fatalf("broadcasts %s", strings.Join(sent, "|"))
	}
}

func TestAddPatCap(t *testing.T) {
	var pats []float64
	for i := 0; i < patsCap+5; i++ {
		pats, _ = addPat(pats, float64(i*10_000))
	}
	if len(pats) != patsCap || pats[0] != 50_000 {
		t.Fatalf("kept %d from %v", len(pats), pats[0])
	}
}
