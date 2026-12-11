package threads

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// g330Followup is discord-bridge.ts's commitment follow-up: no model.
const g330Followup = `{"type":"generate_response","data":{"threadId":"th5","userMessage":{"role":"user","parts":[{"type":"text","text":"[System: do it now]"}]},"source":"discord"}}`

func g330Fill(calls *atomic.Int32, model string, ok bool) func(context.Context, string, any) (string, bool) {
	return func(_ context.Context, threadID string, _ any) (string, bool) {
		calls.Add(1)
		if threadID != "th5" {
			return "", false
		}
		return model, ok
	}
}

// TestG330AwakeModelFill: with Node up, a bot's follow-up with no model (a
// Discord one, and Telegram's system-commitment-followup) is given the
// model Node's handler would use and run as a Node-less turn.
func TestG330AwakeModelFill(t *testing.T) {
	for _, src := range []string{"discord", "system-commitment-followup"} {
		t.Run(src, func(t *testing.T) {
			frame := strings.Replace(g330Followup, `"source":"discord"`, `"source":"`+src+`"`, 1)
			calls := make(chan IdleSend, 2)
			ran := make(chan struct{}, 2)
			h := awakeHarness(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
				calls <- in
				return "turn-" + in.ThreadID, func() { ran <- struct{}{} }, nil, ""
			})
			var fills atomic.Int32
			h.svc.ModelFill = g330Fill(&fills, "p1:m1", true)
			h.write(t, frame)
			var in IdleSend
			select {
			case in = <-calls:
			case <-time.After(5 * time.Second):
				t.Fatal("the builder was never called")
			}
			want := strings.Replace(frame, `"source":"`+src+`"}}`, `"source":"`+src+`","model":"p1:m1"}}`, 1)
			if in.RowID != "th5--user-1" || string(in.Frame) != want {
				t.Fatalf("build input %+v\nframe %s", in, in.Frame)
			}
			select {
			case <-ran:
			case <-time.After(5 * time.Second):
				t.Fatal("the turn never started")
			}
			h.waitGoTurn(t, "th5", "turn-th5")
			h.noNodeMessage(t)
		})
	}
}

// TestG330ModelFillNotTaken: the kill switch and a fill that leaves the
// model to Node forward the send as it came, unbuilt; a provider:model is
// not looked up.
func TestG330ModelFillNotTaken(t *testing.T) {
	for _, c := range []struct {
		name, env string
		ok        bool
	}{
		{"kill switch", "1", true},
		{"Node resolves", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("ALMA_NODE_MODEL_FILL", c.env)
			builds := make(chan struct{}, 1)
			h := awakeHarness(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
				builds <- struct{}{}
				return "", nil, nil, "unexpected"
			})
			var fills atomic.Int32
			h.svc.ModelFill = g330Fill(&fills, "p1:m1", c.ok)
			h.write(t, g330Followup)
			env := h.nextMessage(t)
			if env.ClaimID == "" || env.Payload != g330Followup {
				t.Fatalf("envelope %+v", env)
			}
			select {
			case <-builds:
				t.Fatal("the builder was called")
			default:
			}
		})
	}
	var fills atomic.Int32
	s := &Service{ModelFill: g330Fill(&fills, "p9:x", true)}
	prefixed := strings.Replace(g330Followup, `"source"`, `"model":"p1:m1","source"`, 1)
	if got := string(s.withModel([]byte(prefixed))); got != prefixed || fills.Load() != 0 {
		t.Fatalf("a provider:model was looked up (%d): %s", fills.Load(), got)
	}
	bare := strings.Replace(g330Followup, `"source"`, `"model":"m1","source"`, 1)
	if got := string(s.withModel([]byte(bare))); got != strings.Replace(bare, `"m1"`, `"p9:x"`, 1) {
		t.Fatalf("an unprefixed model: %s", got)
	}
}
