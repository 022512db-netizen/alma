package memories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/mockllm"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/toolgen"
)

type g374dWhy string

func (w g374dWhy) Error() string    { return string(w) }
func (w g374dWhy) DeferWhy() string { return string(w) }

// TestG374dActivityWhys: an activity memory push left to Node says why in
// the wake reason, a fixed phrase (the embedding case names the local
// model's own why).
func TestG374dActivityWhys(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	t.Setenv("ALMA_PLUGINS_DIR", t.TempDir())
	db := routetest.DB(t, g322Schema)
	llm := mockllm.New()
	t.Cleanup(llm.Close)
	dbf := func() *sql.DB { return db }
	if _, err := db.Exec(`INSERT INTO providers (id, name, type, api_key, base_url, created_at, updated_at) VALUES ('p1', 'P', 'custom', 'k', ?, 'c', 'u')`, llm.URL+"/v1"); err != nil {
		t.Fatal(err)
	}
	s := &Service{
		DB:    dbf,
		Ready: func(context.Context) (bool, error) { return true, nil },
		Gen: &toolgen.Service{DB: dbf, Net: &providers.Streamer{DB: dbf},
			Internal: ai.Internal{RetrySleep: func(context.Context, time.Duration) error { return nil }}},
	}
	notDownloaded := g374dWhy("local model not downloaded")
	embed := func(context.Context, string) ([]float32, error) { return nil, notDownloaded }
	var whys []string
	node := func(ctx context.Context, _ json.RawMessage) error {
		whys = append(whys, httpx.DeferWhyOf(ctx))
		return nil
	}
	push := s.ActivityMemoryPush(embed, func(err error) bool { return errors.Is(err, notDownloaded) }, node)
	ctx := context.Background()
	_ = push(ctx, json.RawMessage(`x`))
	_ = push(ctx, json.RawMessage(`[]`))
	_ = push(ctx, json.RawMessage(g322Push))
	t.Setenv("ALMA_NODE_ACTIVITY_MEMORY", "1")
	_ = push(ctx, json.RawMessage(g322Push))
	want := []string{"body is not JSON", "body is not an object", "the embedding model is Node's: local model not downloaded", "kill switch, or no embedder or tool model"}
	if len(whys) != len(want) {
		t.Fatalf("whys %q, want %q", whys, want)
	}
	for i := range want {
		if whys[i] != want[i] {
			t.Errorf("push %d: why %q, want %q", i, whys[i], want[i])
		}
	}
	if activityWhy("tool model: dial tcp example.invalid") != "tool model" || activityWhy("readiness: x") != "readiness" {
		t.Error("an error's text in the why")
	}
}
