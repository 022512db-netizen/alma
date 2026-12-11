package plugins

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestG328CheckRoundMarked: the update checker's state read and
// set-updates carry ForCheck; its check-updates fallback does not.
func TestG328CheckRoundMarked(t *testing.T) {
	g := withGitHub(t)
	e := newEnv(t, "a")
	marked := map[string]bool{}
	host := e.svc.Host
	e.svc.Host = func(ctx context.Context, op string, args *jsonx.Object) (*jsonx.Object, error) {
		marked[op] = IsCheck(ctx)
		return host(ctx, op, args)
	}
	g.registry = `{"plugins":[{"id":"a","version":"3.0.0","repository":"https://github.com/o/p","path":"a"}]}`
	e.svc.checkRound(context.Background())
	if !marked["state"] || !marked["set-updates"] {
		t.Fatalf("round ops %v", marked)
	}
	g.registry = `{"plugins":[{"id":"a","version":{"x":1},"repository":"https://github.com/o/p","path":"a"}]}`
	e.svc.checkRound(context.Background())
	if v, ok := marked["check-updates"]; !ok || v {
		t.Fatalf("check-updates %v (%v)", v, ok)
	}
	// A route's read is not the checker's.
	marked = map[string]bool{}
	e.want("GET", "/api/plugins", "", 200)
	if v, ok := marked["state"]; !ok || v {
		t.Fatalf("route state %v (%v)", v, ok)
	}
}
