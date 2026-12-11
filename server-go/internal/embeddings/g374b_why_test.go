package embeddings

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/routetest"
)

type whyErr string

func (w whyErr) Error() string    { return string(w) }
func (w whyErr) DeferWhy() string { return string(w) }

// TestG374bWakeWhys: a memory embedding handed to Node says why in the
// wake reason (the bridge call's context carries it).
func TestG374bWakeWhys(t *testing.T) {
	db := routetest.DB(t, schema)
	var whys []string
	node := func(ctx context.Context, _ *string) (*nodebridge.MemoryEmbedding, error) {
		whys = append(whys, httpx.DeferWhyOf(ctx))
		return &nodebridge.MemoryEmbedding{JSON: "[9]", Dims: 1}, nil
	}
	text := "hi"
	ctx := context.Background()
	notDownloaded := func(context.Context, string, string) ([]float32, error) {
		return nil, whyErr("local model not downloaded")
	}
	plain := func(context.Context, string, string) ([]float32, error) { return nil, errors.New("x") }
	empty := func(context.Context, string, string) ([]float32, error) { return nil, nil }

	_, _ = MemoryEmbedder(func() *sql.DB { return nil }, node, nil)(ctx, &text)
	setModel(t, db, `{"memory":{"embeddingModel":"__local__:multilingual-e5-small"}}`)
	dbf := func() *sql.DB { return db }
	_, _ = MemoryEmbedder(dbf, node, nil)(ctx, &text)
	_, _ = MemoryEmbedder(dbf, node, notDownloaded)(ctx, &text)
	_, _ = MemoryEmbedder(dbf, node, plain)(ctx, &text)
	_, _ = EmbedVia(dbf, node, empty)(ctx, &Provider{Type: "local"}, "x")
	// A remote call cut short (a canceled context, never a real host).
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	_, _ = EmbedVia(dbf, node, nil)(cctx, &Provider{Type: "openai", BaseURL: "https://example.invalid/v1"}, "x")
	want := []string{"no database", "no local runner", "local model not downloaded", "local model error", "local model empty vector", "remote embedding"}
	if len(whys) != len(want) {
		t.Fatalf("whys %q, want %q", whys, want)
	}
	for i := range want {
		if whys[i] != want[i] {
			t.Errorf("call %d: why %q, want %q", i, whys[i], want[i])
		}
	}
}
