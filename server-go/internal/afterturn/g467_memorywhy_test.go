package afterturn

import (
	"context"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

type fixedWhyErr struct{ why string }

func (e *fixedWhyErr) Error() string   { return "memories: Node runs the memory step: " + e.why }
func (e *fixedWhyErr) WakeWhy() string { return e.why }

// TestG467MemoryWakeWhy: a memory step handed back to Node names the
// memory check in the wake; an error without one says "error".
func TestG467MemoryWakeWhy(t *testing.T) {
	var got []string
	var memErr error
	s := &Service{
		Node: func(ctx context.Context, _ *jsonx.Object) (*jsonx.Object, error) {
			got = append(got, httpx.DeferWhyOf(ctx))
			return jsonx.NewObject(), nil
		},
		Memory: func(context.Context, string, *nodebridge.TurnAfterTurn) (*jsonx.Object, error) { return nil, memErr },
	}
	for _, e := range []error{&fixedWhyErr{"thread"}, &fixedWhyErr{""}, errors.New("secret text")} {
		memErr = e
		s.memory("t", &nodebridge.TurnAfterTurn{MessageID: "m"})
	}
	want := []string{"after-turn memory: thread", "after-turn memory: error", "after-turn memory: error"}
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%d: %q, want %q", i, got[i], want[i])
		}
	}
}
