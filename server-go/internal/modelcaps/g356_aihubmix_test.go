package modelcaps

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G356: the AIHubMix catalog keeps each model's name and description.
func TestG356AihubmixMeta(t *testing.T) {
	v, err := jsonx.Parse([]byte(`{"data":[` +
		`{"model_id":" GPT-X ","model_name":" GPT X ","desc":"  A model. "},` +
		`{"model_id":"bare","model_name":"  ","desc":5},` +
		`{"model_id":""},null]}`))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	calls := 0
	c := &Catalog{Now: func() time.Time { return now }, Fetch: func(_ context.Context, url string, _ [][2]string) (any, error) {
		calls++
		return v, nil
	}}
	ctx := context.Background()
	for _, tc := range []struct {
		id, name, desc string
		found          bool
	}{
		{"gpt-x", "GPT X", "A model.", true},
		{" GPT-x", "GPT X", "A model.", true},
		{"bare", "bare", "", true},
		{"nope", "", "", false},
		{"", "", "", false},
	} {
		n, d, f := c.AihubmixMeta(ctx, tc.id)
		if n != tc.name || d != tc.desc || f != tc.found {
			t.Errorf("%q: %q %q %v", tc.id, n, d, f)
		}
	}
	if calls != 1 {
		t.Fatalf("calls %d", calls)
	}
	// A cold catalog that fails finds nothing.
	c2 := &Catalog{Now: func() time.Time { return now }, Fetch: func(context.Context, string, [][2]string) (any, error) { return nil, errors.New("down") }}
	if _, _, f := c2.AihubmixMeta(ctx, "gpt-x"); f {
		t.Fatal("found without a catalog")
	}
}
