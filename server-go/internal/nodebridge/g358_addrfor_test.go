package nodebridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

type g358Key struct{}

// TestG358AddrForGetsTheContext: a bridge call's address lookup gets the
// call's context (the server reads a deferral's why from it), on the HTTP
// path and on a threads-rt call pushed while Node is idle; without
// AddrFor, Addr answers as before.
func TestG358AddrForGetsTheContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	var plain int
	c := New(func() string { plain++; return host }, "s")
	var seen []any
	c.AddrFor = func(ctx context.Context) string { seen = append(seen, ctx.Value(g358Key{})); return host }
	ctx := context.WithValue(context.Background(), g358Key{}, "why")
	if _, err := c.ThreadsRT(ctx, jsonx.NewObject()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Get(ctx, "/x"); err != nil {
		t.Fatal(err)
	}
	c.Idle = func() bool { return true }
	c.RTPush = func(context.Context, *jsonx.Object) (*jsonx.Object, error) { return jsonx.NewObject(), nil }
	if _, err := c.ThreadsRT(ctx, jsonx.NewObject()); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 3 || seen[0] != "why" || seen[1] != "why" || seen[2] != "why" || plain != 0 {
		t.Fatalf("%v plain %d", seen, plain)
	}
	c.AddrFor = nil
	if _, _, err := c.Get(ctx, "/x"); err != nil || plain != 1 {
		t.Fatalf("plain %d %v", plain, err)
	}
}
