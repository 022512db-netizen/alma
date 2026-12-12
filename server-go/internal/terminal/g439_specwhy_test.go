package terminal

import (
	"context"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G439: a spec IdleSpec leaves to Node carries its why to the wake.
func TestG439SpecWhy(t *testing.T) {
	var got string
	m := NewManager(func(ctx context.Context, body any) (any, error) {
		got = httpx.DeferWhyOf(ctx)
		return nil, errors.New("stop")
	})
	m.IdleSpec = func(context.Context, string, any, any) (*jsonx.Object, string) { return nil, "remote workspace" }
	if _, err := m.spec(context.Background(), "create", "w", nil); err == nil || got != "terminal spec: remote workspace" {
		t.Fatalf("why %q, err %v", got, err)
	}
	answer := jsonx.NewObject()
	m.IdleSpec = func(context.Context, string, any, any) (*jsonx.Object, string) { return answer, "" }
	if o, err := m.spec(context.Background(), "create", "w", nil); err != nil || o != answer {
		t.Fatalf("Go's answer: %v %v", o, err)
	}
}
