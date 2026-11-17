package todos

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

type call struct {
	todos string
	tid   any
}

// reg registers the routes on a fresh store; calls are the broadcasts.
func reg(t *testing.T, fail bool) (*router.Registry, *[]call, *Store) {
	t.Helper()
	var calls []call
	store := &Store{}
	r := router.New("")
	Register(r, store, func(_ context.Context, todos []any, tid any) error {
		calls = append(calls, call{jsonx.MarshalString(todos), tid})
		if fail {
			return errors.New("node down")
		}
		return nil
	})
	return r, &calls, store
}

// fixedNow pins the clock.
func fixedNow(t *testing.T) {
	t.Helper()
	at := time.Date(2026, 11, 12, 8, 9, 10, 123_456_789, time.FixedZone("x", 3600))
	now = func() time.Time { return at }
	t.Cleanup(func() { now = time.Now })
}

func TestPostBuildsTheList(t *testing.T) {
	r, calls, store := reg(t, false)
	fixedNow(t)
	got := jsonx.MarshalString(routetest.Obj(t, r, "POST", "/api/todos",
		`{"threadId":"t1","todos":[{"status":"pending","extra":1,"content":"a","activeForm":null},5,"s",[],{"content":{"x":1}}]}`, 200))
	const stamp = "2026-11-12T07:09:10.123Z"
	want := `{"count":5,"todos":[{"content":"a","activeForm":null,"status":"pending","updatedAt":"` + stamp + `"},{"updatedAt":"` + stamp + `"},{"updatedAt":"` + stamp + `"},{"updatedAt":"` + stamp + `"},{"content":{"x":1},"updatedAt":"` + stamp + `"}],"savedAt":"` + stamp + `"}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if len(*calls) != 1 || (*calls)[0].tid != "t1" {
		t.Fatalf("calls %+v", *calls)
	}
	if got := jsonx.MarshalString(store.Get("t1")); got != (*calls)[0].todos {
		t.Fatalf("stored %s", got)
	}
	// An empty list: savedAt is still now; no thread is null.
	got = jsonx.MarshalString(routetest.Obj(t, r, "POST", "/api/todos", `{"todos":[]}`, 200))
	if got != `{"count":0,"todos":[],"savedAt":"`+stamp+`"}` {
		t.Fatal(got)
	}
	if c := (*calls)[1]; c.tid != nil || c.todos != "[]" {
		t.Fatalf("call %+v", c)
	}
	routetest.Obj(t, r, "POST", "/api/todos", `{"todos":[],"threadId":""}`, 200)
	if c := (*calls)[2]; c.tid != "" {
		t.Fatalf("call %+v", c)
	}
}

func TestPostRefusals(t *testing.T) {
	r, calls, _ := reg(t, false)
	for _, b := range []string{`{}`, `{"todos":"nope"}`, `{"todos":{}}`, `{"todos":null}`} {
		if got := jsonx.MarshalString(routetest.Obj(t, r, "POST", "/api/todos", b, 400)); got != `{"error":"Missing \"todos\" array"}` {
			t.Fatalf("%s: %s", b, got)
		}
	}
	for _, b := range []string{"", `[]`, `{"todos":[null]}`, `{"todos":[],"threadId":5}`, `{"todos":[],"threadId":{}}`, `{"todos":["\ud800"]}`, `{"todos":`} {
		if _, err := routetest.Do(t, r, "POST", "/api/todos", b); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%q: %v, want defer", b, err)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("calls %+v", *calls)
	}
	r, _, store := reg(t, true)
	if _, err := routetest.Do(t, r, "POST", "/api/todos", `{"threadId":"t","todos":[{}]}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("broadcast down: %v", err)
	}
	if l := store.Get("t"); len(l) != 0 {
		t.Fatal("a list Node never broadcast was stored")
	}
}

func TestGet(t *testing.T) {
	r, _, _ := reg(t, false)
	routetest.Obj(t, r, "POST", "/api/todos", `{"threadId":"t 1","todos":[{"content":"x"}]}`, 200)
	for q, n := range map[string]int{"": 0, "?threadId=t+1": 1, "?threadId=t%201": 1, "?threadId=": 0, "?threadId=t+1&threadId=t+1": 0, "?other=1": 0, "?threadId=nope": 0} {
		o := routetest.Obj(t, r, "GET", "/api/todos"+q, "", 200)
		if l := o.Val("todos").([]any); len(l) != n {
			t.Fatalf("%s: %d todos", q, len(l))
		}
	}
	for _, q := range []string{"?threadId=%zz", "?a;b", "?threadId=%ff"} {
		if _, err := routetest.Do(t, r, "GET", "/api/todos"+q, ""); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: %v, want defer", q, err)
		}
	}
}

// A list Node broadcast (a POST Go left to it) reaches the store; other
// frames and a todo_update without a thread leave it alone.
func TestObserve(t *testing.T) {
	s := &Store{}
	s.Observe([]byte(`{"type":"todo_update","data":{"todos":[{"content":"a"}],"threadId":"t"},"timestamp":"x"}`))
	if got := jsonx.MarshalString(s.Get("t")); got != `[{"content":"a"}]` {
		t.Fatal(got)
	}
	for _, f := range []string{
		`{"type":"todo_update","data":{"todos":[],"threadId":null}}`,
		`{"type":"todo_update","data":{"todos":[],"threadId":""}}`,
		`{"type":"todo_update","data":{"todos":{},"threadId":"t"}}`,
		`{"type":"thread_updated","data":{"todos":[],"threadId":"t"}}`,
		`{"type":"todo_update",`,
	} {
		s.Observe([]byte(f))
	}
	if got := jsonx.MarshalString(s.Get("t")); got != `[{"content":"a"}]` {
		t.Fatal(got)
	}
}
