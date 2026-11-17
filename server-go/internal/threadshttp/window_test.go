package threadshttp

import (
	"fmt"
	"net/url"
	"slices"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestThreadWindow(t *testing.T) {
	path := make([]string, 10000)
	for i := range path {
		path[i] = fmt.Sprintf("m%d", i)
	}
	ids, off, ok := (&threadWindowReq{tail: 200}).slice(path)
	if !ok || len(ids) != 200 || ids[0] != "m9800" || off != 9800 {
		t.Fatalf("tail: %v %d %v", ids[:1], off, ok)
	}
	ids, off, _ = (&threadWindowReq{before: "m50", limit: 200}).slice(path)
	if len(ids) != 50 || off != 0 {
		t.Fatalf("start: %d %d", len(ids), off)
	}
	if _, _, ok := (&threadWindowReq{before: "gone", limit: 200}).slice(path); ok {
		t.Fatal("gone anchor")
	}
	// Paging through the whole path misses and repeats nothing.
	ids, off, _ = (&threadWindowReq{tail: 333}).slice(path)
	seen := slices.Clone(ids)
	for off > 0 {
		ids, off, _ = (&threadWindowReq{before: ids[0], limit: 333}).slice(path)
		seen = append(slices.Clone(ids), seen...)
	}
	if !slices.Equal(seen, path) {
		t.Fatal("paging lost messages")
	}
}

func TestParseThreadWindow(t *testing.T) {
	q := func(s string) url.Values { v, _ := url.ParseQuery(s); return v }
	for _, s := range []string{"", "tail=0", "tail=x"} {
		if w := parseThreadWindow(q(s)); w != nil {
			t.Fatalf("%q: %+v", s, w)
		}
	}
	if w := parseThreadWindow(q("tail=999999")); w.tail != threadWindowMax {
		t.Fatal(w)
	}
	if w := parseThreadWindow(q("before=m1")); w.before != "m1" || w.limit != 200 {
		t.Fatal(w)
	}
	if w := parseThreadWindow(q("before=m1&limit=50")); w.limit != 50 {
		t.Fatal(w)
	}
}

func TestB22GetThreadWindow(t *testing.T) {
	db, reg, _ := setupB22(t, nil)
	settled(t, db) // path [u, a]
	got := routetest.Obj(t, reg, "GET", "/api/threads/t?tail=1", "", 200)
	msgs := got.Val("messages").([]any)
	if len(msgs) != 1 || msgs[0].(*jsonx.Object).Val("id") != "a" {
		t.Fatalf("tail = %v", msgs)
	}
	if got.Val("messagesOffset") != float64(1) || got.Val("messagesTotal") != float64(2) {
		t.Fatalf("offset/total = %v %v", got.Val("messagesOffset"), got.Val("messagesTotal"))
	}
	got = routetest.Obj(t, reg, "GET", "/api/threads/t?before=a&limit=5", "", 200)
	if msgs := got.Val("messages").([]any); len(msgs) != 1 || msgs[0].(*jsonx.Object).Val("id") != "u" || got.Val("messagesOffset") != float64(0) {
		t.Fatalf("before = %v", msgs)
	}
	routetest.Obj(t, reg, "GET", "/api/threads/t?before=gone", "", 409)
	// The whole read is unchanged: no window fields.
	if _, has := routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200).Get("messagesTotal"); has {
		t.Fatal("full read carries messagesTotal")
	}
}
