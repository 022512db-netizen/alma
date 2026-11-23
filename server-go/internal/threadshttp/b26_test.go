package threadshttp

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func setupB26(t *testing.T) (*sql.DB, *router.Registry, *Service) {
	t.Helper()
	db := routetest.DB(t, schema)
	reg := router.New("")
	svc := &Service{DB: func() *sql.DB { return db }, ThreadSync: func(context.Context, string, any) error { return nil }}
	Register(reg, svc)
	return db, reg, svc
}

// syncBuf is a log sink safe for the shadow goroutine.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func captureLog(t *testing.T) *syncBuf {
	t.Helper()
	buf := &syncBuf{}
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return buf
}

// TestB26GetWhileGenerating: a generating thread a Go turn owns is read
// here, the settled-prefix audit skipped as Node skips it; any other
// generating thread, and every read that would write, stays Node's.
func TestB26GetWhileGenerating(t *testing.T) {
	db, reg, svc := setupB26(t)
	settled(t, db)
	exec(t, db, `UPDATE chat_threads SET is_generating = 1`)
	isDefer(t, reg, "GET", "/api/threads/t", "") // no registry: Node's

	owned := map[string]bool{}
	var mu sync.Mutex
	svc.GoOwned = func(id string) bool { mu.Lock(); defer mu.Unlock(); return owned[id] }
	isDefer(t, reg, "GET", "/api/threads/t", "") // Node's turn
	mu.Lock()
	owned["t"] = true
	mu.Unlock()

	buf := captureLog(t)
	got := routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	if got.Val("isGenerating") != true || len(got.Val("messages").([]any)) != 2 {
		t.Fatalf("got isGenerating %v, %d messages", got.Val("isGenerating"), len(got.Val("messages").([]any)))
	}
	if !strings.Contains(buf.String(), "thread t: GET while generating served in Go") {
		t.Fatalf("log = %q", buf.String())
	}
	// The audit would extend the path: skipped while generating (Node's
	// read leaves the path alone then too).
	exec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, message, timestamp, created_at, updated_at) VALUES ('f', 't', 'a', 'f', '{"role":"user","parts":[]}', ?, ?, ?)`, t2, t2, t2)
	got = routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	if len(got.Val("messages").([]any)) != 2 {
		t.Fatal("the audit ran on a generating thread")
	}
	// A read that would write is still Node's (the dangling-entry drop),
	// but the chronology refresh is Go's since G7 part 5.
	exec(t, db, `UPDATE chat_threads SET metadata = '{"activePath":["u","a","gone"],"_activePathRebuilt":true,"chronology":`+chron0+`}'`)
	isDefer(t, reg, "GET", "/api/threads/t", "")
	exec(t, db, `UPDATE chat_threads SET metadata = '{"activePath":["u","a"],"_activePathRebuilt":true}'`)
	routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	// Settled again: the audit is back.
	exec(t, db, `UPDATE chat_threads SET is_generating = 0, metadata = '{"activePath":["u","a"],"_activePathRebuilt":true,"chronology":`+chron0+`}'`)
	isDefer(t, reg, "GET", "/api/threads/t", "")
}

// TestB26ShadowGet: the contract runs' shadow compare logs identical, or
// differs only when Go's read is the same around Node's, else retries and
// logs inconclusive.
func TestB26ShadowGet(t *testing.T) {
	db, reg, svc := setupB26(t)
	settled(t, db)
	exec(t, db, `UPDATE chat_threads SET is_generating = 1`)
	svc.GoOwned = func(string) bool { return true }
	buf := captureLog(t)
	body := jsonx.Marshal(routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200))
	var calls sync.WaitGroup
	calls.Add(1)
	svc.ShadowGet = func(_ context.Context, path string) (int, []byte, error) {
		defer calls.Done()
		if path != "/api/threads/t" {
			t.Errorf("path = %s", path)
		}
		return 200, body, nil
	}
	routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	calls.Wait()
	waitLog(t, buf, "GET while generating identical to Node")

	// The thread is the same before and after Node's read: a real difference.
	calls.Add(1)
	svc.ShadowGet = func(context.Context, string) (int, []byte, error) {
		defer calls.Done()
		return 200, []byte(`{}`), nil
	}
	routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	calls.Wait()
	waitLog(t, buf, "GET while generating differs from Node (")

	// The thread changes around every Node read: never counted as a
	// difference, retried, then inconclusive.
	n := 0
	calls.Add(3)
	svc.ShadowGet = func(context.Context, string) (int, []byte, error) {
		defer calls.Done()
		n++
		exec(t, db, `UPDATE chat_threads SET title = 'changed `+strconv.Itoa(n)+`'`)
		return 200, []byte(`{}`), nil
	}
	routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	calls.Wait()
	waitLog(t, buf, "GET while generating compare inconclusive (thread changed during the compare)")

	// Node cannot answer (shutting down): inconclusive, not differs.
	calls.Add(3)
	svc.ShadowGet = func(context.Context, string) (int, []byte, error) {
		defer calls.Done()
		return 0, nil, errors.New("connection reset by peer")
	}
	routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	calls.Wait()
	waitLog(t, buf, "GET while generating compare inconclusive (node: connection reset by peer)")
	if c := strings.Count(buf.String(), "GET while generating differs"); c != 1 {
		t.Fatalf("differs logged %d times, want 1:\n%s", c, buf.String())
	}
}

func waitLog(t *testing.T, buf *syncBuf, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(buf.String(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("no %q in %q", want, buf.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestB26SwitchVersionDefersWhileBusy: with a generation running or a send
// being prepared (Busy), a version switch is Node's, as on a busy thread.
func TestB26SwitchVersionDefersWhileBusy(t *testing.T) {
	db, reg, svc := setupB26(t)
	settled(t, db)
	busy := true
	svc.Busy = func(id string) bool { return busy && id == "t" }
	buf := captureLog(t)
	isDefer(t, reg, "POST", "/api/messages/a/switch-version", `{"direction":"next"}`)
	if !strings.Contains(buf.String(), "thread t: switch-version deferred to Node (generation running)") {
		t.Fatalf("log = %q", buf.String())
	}
	busy = false
	routetest.Obj(t, reg, "POST", "/api/messages/a/switch-version", `{"direction":"next"}`, 200)
}
