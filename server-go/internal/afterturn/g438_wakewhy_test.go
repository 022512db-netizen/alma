package afterturn

import (
	"context"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestG438AfterTurnWakeWhy: a step or write handed to Node carries a fixed
// why for the wake; an error's text stays out of it.
func TestG438AfterTurnWakeWhy(t *testing.T) {
	var got []string
	s := &Service{
		Node: func(ctx context.Context, _ *jsonx.Object) (*jsonx.Object, error) {
			got = append(got, httpx.DeferWhyOf(ctx))
			return jsonx.NewObject(), nil
		},
		Write: func(context.Context, string, *jsonx.Object) (bool, error) { return false, errors.New("x") },
	}
	ctx := context.Background()
	s.toNode(ctx, StepSuggestions, "t", "m", "settings")
	s.toNode(ctx, StepMemory, "t", "m", "secret text from an error")
	s.write(ctx, "t", "m", jsonx.NewObject())
	want := []string{"after-turn suggestions: settings", "after-turn memory", "after-turn write"}
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%d: %q, want %q", i, got[i], want[i])
		}
	}
}
