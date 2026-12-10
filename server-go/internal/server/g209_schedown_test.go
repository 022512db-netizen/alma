package server

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/proxy"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// The first to decide owns the sends; Node started after Go took them is told.
func TestG209Owner(t *testing.T) {
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true})}
	if !s.schedTake() || !s.schedOwned() {
		t.Fatal("idle launch: not taken")
	}
	if s.schedTake() {
		t.Fatal("taken twice")
	}
	if env := s.schedGoNodeEnv(); len(env) != 1 || env[0] != "ALMA_GO_SCHEDSENDS=1" {
		t.Fatalf("env: %v", env)
	}

	n := &Server{Child: nodechild.New(nodechild.Config{Lazy: true})}
	if env := n.schedGoNodeEnv(); env != nil {
		t.Fatalf("Node first: %v", env)
	}
	if n.schedTake() || n.schedOwned() {
		t.Fatal("Node first: Go took them")
	}

	t.Setenv("ALMA_NODE_SCHEDSENDS_WOKEN", "1")
	if k := (&Server{}); k.schedTake() {
		t.Fatal("kill switch: taken")
	}
	t.Setenv("ALMA_NODE_SCHEDSENDS_WOKEN", "")
	t.Setenv("ALMA_NODE_GEN_LAZY_SCHEDULEDSEND", "1")
	if k := (&Server{}); k.schedTake() {
		t.Fatal("routes Node's: taken")
	}
}

// Owned, a tick never stops: what fails is looked at again.
func TestG209OwnedTick(t *testing.T) {
	_, db, _, sent := g49Server(t)
	now := 1_800_000_000_000.0
	var needs, turns []string
	startFail := false
	var useDB *sql.DB = db
	d := schedDeps{
		db:   func() *sql.DB { return useDB },
		busy: func(string) bool { return false },
		startTurn: func(id string, frame []byte) (string, bool, bool) {
			if startFail {
				return "", false, false
			}
			turns = append(turns, id)
			return "c1", true, false
		},
		broadcast: func(_ context.Context, row *jsonx.Object) { *sent = append(*sent, row.Val("id").(string)) },
		need:      func(r string) { needs = append(needs, r) },
		now:       func() float64 { return now },
		owned:     true,
	}
	set := func(id, meta string) {
		t.Helper()
		if _, err := db.Exec(`UPDATE chat_threads SET metadata = ? WHERE id = ?`, meta, id); err != nil {
			t.Fatal(err)
		}
	}

	if wait, armed, stop := schedTick(context.Background(), d); !armed || stop || wait != time.Minute {
		t.Fatalf("nothing scheduled: %v %v %v", wait, armed, stop)
	}

	// Not sent (Node still starting): put back, Node asked for, looked at in 3 s.
	set("t1", `{"scheduledSend":{"text":"继续","at":`+jsonx.FormatNumber(now-1)+`,"createdAt":1}}`)
	startFail = true
	if wait, armed, stop := schedTick(context.Background(), d); !armed || stop || wait != 3*time.Second || len(needs) != 1 {
		t.Fatalf("not sent: %v %v %v %v", wait, armed, stop, needs)
	}
	if meta, _, _ := g49Meta(t, db, "t1"); !strings.Contains(meta, `"text":"继续"`) {
		t.Fatalf("not put back: %s", meta)
	}

	// A row Go cannot read is skipped; the rest still go out.
	set("t2", `{"scheduledSend":`)
	startFail, needs = false, nil
	if wait, armed, stop := schedTick(context.Background(), d); !armed || stop || wait != time.Minute || len(turns) != 1 || len(needs) != 0 {
		t.Fatalf("unreadable row: %v %v %v %v %v", wait, armed, stop, turns, needs)
	}

	// No database: looked at again.
	useDB = nil
	if wait, armed, stop := schedTick(context.Background(), d); !armed || stop || wait != time.Minute {
		t.Fatalf("no db: %v %v %v", wait, armed, stop)
	}

	// A query that fails: looked at again, Node not asked for.
	closed := routetest.DB(t, g49Schema)
	closed.Close()
	useDB = closed
	if wait, armed, stop := schedTick(context.Background(), d); !armed || stop || wait != time.Minute || len(needs) != 0 {
		t.Fatalf("query failed: %v %v %v %v", wait, armed, stop, needs)
	}
}

// Owned, the routes are Go's with Node up; a write Go gives to Node is
// proxied and pokes Go's timer after Node answered.
func TestG209Routes(t *testing.T) {
	s, _, reg, _ := g49Server(t)
	const path = "/api/threads/t1/scheduled-send"
	s.Child = nodechild.New(nodechild.Config{}) // Node up

	if _, err := routetest.Do(t, reg, "GET", path, ""); err == nil {
		t.Fatal("Node up, not owned: answered in Go")
	}
	s.schedOwner.Store(loopOwnerGo)
	if o := routetest.Obj(t, reg, "GET", path, "", 200); string(jsonx.Marshal(o)) != `{"scheduledSend":null}` {
		t.Fatalf("owned get: %s", jsonx.Marshal(o))
	}

	var got []string
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(b))
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"scheduledSend":{"text":"x","at":1,"createdAt":1}}`)
	}))
	t.Cleanup(node.Close)
	s.Proxy = proxy.New(func() string { return strings.TrimPrefix(node.URL, "http://") }, nil)

	w, err := routetest.Do(t, reg, "PUT", path, `{"text":"x","at":1,"model":7}`)
	if err != nil || w.Code != 200 || len(got) != 1 || got[0] != `PUT /api/threads/t1/scheduled-send {"text":"x","at":1,"model":7}` {
		t.Fatalf("deferred put: %v %d %v", err, w.Code, got)
	}
	select {
	case <-s.sched.kick:
	default:
		t.Fatal("timer not poked after Node's write")
	}

	// A refused write answers in Go, nothing proxied.
	if o := routetest.Obj(t, reg, "PUT", path, `{"at":1}`, 400); string(jsonx.Marshal(o)) != `{"error":"text is required"}` || len(got) != 1 {
		t.Fatalf("400: %s %v", jsonx.Marshal(o), got)
	}

	// Not owned: the deferral is the caller's proxy, as before.
	s.schedOwner.Store(loopOwnerNode)
	if _, err := routetest.Do(t, reg, "DELETE", path, ""); err == nil || len(got) != 1 {
		t.Fatalf("not owned: %v %v", err, got)
	}
}
