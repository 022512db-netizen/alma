// Package todos is the Go port of GET and POST /api/todos (getTodosApi,
// writeTodosApi in electron/server.ts; electron/tools/todoState.ts).
//
// Without a thread, Node's getTodos() reads the thread from the tool-call
// AsyncLocalStorage context, which an HTTP request never has, so a plain
// GET /api/todos is always an empty list.
//
// The per-thread lists live here (Store). A POST stores Go's list and
// broadcasts todo_update through Node's broadcastThreadSync, which also
// keeps Node's mirror for the turns Node runs; ?threadId= reads the store.
//
// Left to Node: a body express reads differently (no body or not JSON, an
// array, lone surrogates, compressed, over the limit), an item Node would
// throw on (null), a threadId that is neither a string nor null, and a
// query Go's parser and querystring could disagree on. A list Node stores
// there comes back to the store through its todo_update (Store.Observe).
package todos

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "todos"

// Broadcast sends todo_update {todos, threadId} through Node's
// broadcastThreadSync and returns once Node has handled it.
type Broadcast func(ctx context.Context, todos []any, threadID any) error

// Register adds the group's routes. With a nil broadcast only the GETs are
// Go's.
func Register(r *router.Registry, store *Store, b Broadcast) {
	s := &service{store: store, broadcast: b}
	r.Handle(http.MethodGet, "/api/todos", Group, false, s.get)
	if b != nil {
		r.Handle(http.MethodPost, "/api/todos", Group, true, s.post)
	}
}

type service struct {
	store     *Store
	broadcast Broadcast
}

// now is the clock writeTodos stamps with (tests pin it).
var now = time.Now

func send(w http.ResponseWriter, r *http.Request, o *jsonx.Object) {
	httpx.JSON(w, r, http.StatusOK, o)
}

func (s *service) get(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	tid := ""
	if r.URL.RawQuery != "" {
		q, ok := query(r.URL.RawQuery)
		if !ok {
			return httpx.ErrDefer
		}
		// typeof req.query.threadId === 'string' && req.query.threadId
		if vs := q["threadId"]; len(vs) == 1 {
			tid = vs[0]
		}
	}
	list := []any{}
	if tid != "" {
		list = s.store.Get(tid)
	}
	o := jsonx.NewObject()
	o.Set("todos", list)
	send(w, r, o)
	return nil
}

// post is writeTodosApi: writeTodos(todos, threadId).
func (s *service) post(w http.ResponseWriter, r *http.Request, raw []byte, over bool) error {
	if len(raw) == 0 || hasSurrogateEscape(raw) || !utf8.Valid(raw) {
		return httpx.ErrDefer // no body: req.body is undefined, Node throws
	}
	b, ok := httpx.JSONBody(r, raw, over)
	if !ok {
		return httpx.ErrDefer
	}
	items, ok := b.Val("todos").([]any)
	if !ok {
		o := jsonx.NewObject()
		o.Set("error", `Missing "todos" array`)
		httpx.JSON(w, r, http.StatusBadRequest, o)
		return nil
	}
	// threadId ?? toolHooksContext (none over HTTP) ?? null
	tid, _ := b.Get("threadId")
	if _, isStr := tid.(string); tid != nil && !isStr {
		return httpx.ErrDefer // a non-string key Node's Map would keep apart
	}
	stamp := now().UTC().Format("2006-01-02T15:04:05.000Z")
	todos := make([]any, len(items))
	for i, it := range items {
		if it == nil {
			return httpx.ErrDefer // item.content throws: Node's 500
		}
		t := jsonx.NewObject()
		// A primitive or an array has none of the fields; JSON.stringify
		// drops the undefined ones.
		if src, isObj := jsonx.AsObject(it); isObj {
			for _, k := range []string{"content", "activeForm", "status"} {
				if v, has := src.Get(k); has {
					t.Set(k, v)
				}
			}
		}
		t.Set("updatedAt", stamp)
		todos[i] = t
	}
	if err := s.broadcast(r.Context(), todos, tid); err != nil {
		if r.Context().Err() != nil {
			return nil
		}
		return httpx.ErrDefer
	}
	if id, _ := tid.(string); id != "" {
		s.store.Save(id, todos)
	}
	o := jsonx.NewObject()
	o.Set("count", float64(len(todos)))
	o.Set("todos", todos)
	o.Set("savedAt", stamp)
	send(w, r, o)
	return nil
}

// query is req.query under Express 5's "simple" parser (querystring).
// Inputs where Go's parser and querystring could disagree are left to Node.
func query(raw string) (url.Values, bool) {
	if strings.Count(raw, "&") >= 999 || strings.Contains(raw, ";") {
		return nil, false
	}
	v, err := url.ParseQuery(raw)
	if err != nil {
		return nil, false
	}
	for k, vs := range v {
		if !utf8.ValidString(k) {
			return nil, false
		}
		for _, s := range vs {
			if !utf8.ValidString(s) {
				return nil, false
			}
		}
	}
	return v, true
}

func hasSurrogateEscape(b []byte) bool {
	for i := 0; i+3 < len(b); i++ {
		if b[i] == '\\' && b[i+1] == 'u' && (b[i+2] == 'd' || b[i+2] == 'D') {
			switch b[i+3] {
			case '8', '9', 'a', 'b', 'c', 'd', 'e', 'f', 'A', 'B', 'C', 'D', 'E', 'F':
				return true
			}
		}
	}
	return false
}
