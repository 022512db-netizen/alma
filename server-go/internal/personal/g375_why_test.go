package personal

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestG375NodeWhys: a startTurn, ackMessage or recentThreads op Go leaves
// to Node says why in the wake reason (a fixed phrase).
func TestG375NodeWhys(t *testing.T) {
	var whys []string
	h := &NodeHost{Call: func(ctx context.Context, _ any, _ bool) (any, error) {
		whys = append(whys, httpx.DeferWhyOf(ctx))
		return nil, nil
	}}
	ctx := context.Background()
	_ = h.StartTurn(ctx, "t", "m", "x", "dispatch", nil, "")
	h.GoStartTurn = func(context.Context, string, string, string, string, *jsonx.Object, string) (bool, error) {
		return false, httpx.DeferBecause("model pick")
	}
	_ = h.StartTurn(ctx, "t", "m", "x", "dispatch", nil, "")
	h.GoStartTurn = func(context.Context, string, string, string, string, *jsonx.Object, string) (bool, error) {
		return false, errors.New("dial tcp 10.0.0.1")
	}
	_ = h.StartTurn(ctx, "t", "m", "x", "dispatch", nil, "")
	h.AckMessage(ctx, "m1", "x")
	h.GoAckMessage = func(context.Context, string, string) (bool, string) { return false, "message not JSON" }
	h.AckMessage(ctx, "m1", "x")
	h.GoAckMessage = func(context.Context, string, string) (bool, string) { return true, "" }
	if !h.AckMessage(ctx, "m1", "x") {
		t.Error("Go ack not taken")
	}
	h.RecentThreads(ctx)
	h.DB = func() *sql.DB { return nil }
	h.RecentThreads(ctx)
	t.Setenv(ThreadReadsEnv, "1")
	h.RecentThreads(ctx)
	want := []string{"Go start off", "model pick", "start not taken in Go", "Go ack off", "message not JSON",
		"no database", "no database", "Go thread reads off"}
	if len(whys) != len(want) {
		t.Fatalf("whys %q, want %q", whys, want)
	}
	for i := range want {
		if whys[i] != want[i] {
			t.Errorf("op %d: why %q, want %q", i, whys[i], want[i])
		}
	}
}
