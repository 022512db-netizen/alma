package refs

import (
	"context"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G447: a resolve handed to Node says which kind, or that links are busy.
func TestG447ResolveWhy(t *testing.T) {
	s, g, _ := testService(t)
	for _, c := range [][4]string{
		{"GET", "/api/refs/resolve?uri=alma%3A%2F%2Fproject%2Fp", "", "links not idle"},
		{"POST", "/api/refs/resolve", `{"uris":[]}`, "links not idle"},
	} {
		if _, _, err := call(t, g, c[0], c[1], c[2]); httpx.DeferWhy(err) != c[3] || !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s %s: %v", c[0], c[1], err)
		}
	}
	s.LinksIdle = func() bool { return true }
	s.Resolve = func(_ context.Context, uri string, _ bool) (*jsonx.Object, bool, error) {
		if uri == "alma://thread/t" {
			return jsonx.NewObject(), true, nil
		}
		return nil, false, errors.New("node")
	}
	for _, c := range [][4]string{
		{"GET", "/api/refs/resolve?uri=alma%3A%2F%2Fproject%2Fp", "", "kind project"},
		{"POST", "/api/refs/resolve", `{"uris":["alma://thread/t","alma://date/2026-01-01"]}`, "kind date"},
	} {
		if _, _, err := call(t, g, c[0], c[1], c[2]); httpx.DeferWhy(err) != c[3] {
			t.Errorf("%s %s: %v", c[0], c[1], err)
		}
	}
}
