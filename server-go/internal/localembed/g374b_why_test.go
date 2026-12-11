package localembed

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/embedrun"
	"github.com/yetone/alma/server-go/internal/httpx"
)

// TestG374bNodeWhys: each model Embed leaves to Node says why with a fixed
// phrase, and is still ErrNode.
func TestG374bNodeWhys(t *testing.T) {
	t.Setenv("ALMA_NODE_LOCAL_EMBED", "")
	cache := t.TempDir()
	c := &clock{now: time.Unix(1e9, 0)}
	r := c.runner(cache)
	ctx := context.Background()
	check := func(model, want string) {
		t.Helper()
		_, err := r.Embed(ctx, model, "hello")
		if !errors.Is(err, ErrNode) || httpx.DeferWhy(err) != want {
			t.Errorf("%q: %v (why %q), want %q", model, err, httpx.DeferWhy(err), want)
		}
	}
	check("multilingual-e5-small", "local model not downloaded")
	check("Xenova/bge-small-en-v1.5", "local model not run in Go")
	place(t, cache, e5)
	r.Load = func(string) (*embedrun.Model, error) { return nil, errors.New("bad file") }
	check(e5, "local model failed to load")
	check(e5, "local model failed to load") // the same file is not read again
}
