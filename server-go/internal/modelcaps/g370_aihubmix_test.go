package modelcaps

import (
	"context"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G370: AihubmixResponses is getAihubmixModelMetadata(id)?.endpoints
// .includes('responses'), from AIHubMix's catalog (a fake Fetch here).
func TestG370AihubmixResponses(t *testing.T) {
	payload, err := jsonx.Parse([]byte(`{"data":[
		{"model_id":" GPT-5-Codex ","endpoints":["Responses"]},
		{"model_id":"gpt-4o-mini","endpoints":["chat_completions"]},
		{"model_id":"o3-pro","endpoints":"responses"},
		{"model_id":"","endpoints":["responses"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	c := &Catalog{Fetch: func(ctx context.Context, url string, _ [][2]string) (any, error) {
		calls++
		return payload, nil
	}}
	for id, want := range map[string]bool{
		"gpt-5-codex": true, " gpt-5-CODEX": true, "gpt-4o-mini": false, "o3-pro": true, "unknown": false, "": false,
	} {
		if got := c.AihubmixResponses(context.Background(), id); got != want {
			t.Errorf("%q: %v, want %v", id, got, want)
		}
	}
	if calls != 1 {
		t.Errorf("fetched %d times", calls)
	}

	down := &Catalog{Fetch: func(context.Context, string, [][2]string) (any, error) { return nil, errors.New("down") }}
	if down.AihubmixResponses(context.Background(), "gpt-5-codex") {
		t.Error("no catalog: chat, as Node's undefined metadata")
	}
}
