package threads

import (
	"context"
	"strings"
	"testing"
	"time"
)

const (
	g326Retry = `{"type":"generate_response","data":{"threadId":"th5","model":"p1:m1","retryOfMessageId":"m1"}}`
	g326Regen = `{"type":"generate_response","data":{"threadId":"th5","model":"p1:m1","regenerate":true}}`
	g326Edit  = `{"type":"generate_response","data":{"threadId":"th5","model":"p1:m1","replaceMessageId":"u0","userMessage":{"role":"user","parts":[{"type":"text","text":"hi"}]}}}`
)

// TestG326AwakeBranches: with Node up, a bridged client's retry, regenerate
// and edit are entered in Go (a retry or a regenerate with no user row, an
// edit with its row) and run as Node-less turns; Node's handler never sees
// them.
func TestG326AwakeBranches(t *testing.T) {
	for _, c := range []struct {
		name, frame, row string
	}{
		{"retry", g326Retry, ""},
		{"regenerate", g326Regen, ""},
		{"edit", g326Edit, "th5--user-1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			calls := make(chan IdleSend, 2)
			ran := make(chan struct{}, 2)
			h := awakeHarness(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
				calls <- in
				return "turn-" + in.ThreadID, func() { ran <- struct{}{} }, nil, ""
			})
			h.write(t, c.frame)
			var in IdleSend
			select {
			case in = <-calls:
			case <-time.After(5 * time.Second):
				t.Fatal("the builder was never called")
			}
			if in.ThreadID != "th5" || in.RowID != c.row || in.ClaimID == "" || string(in.Frame) != c.frame {
				t.Fatalf("build input %+v", in)
			}
			select {
			case <-ran:
			case <-time.After(5 * time.Second):
				t.Fatal("the turn never started")
			}
			h.waitGoTurn(t, "th5", "turn-th5")
			if !h.gen.Local("th5") {
				t.Fatal("the generation is not marked Node-less")
			}
			h.noNodeMessage(t)
		})
	}
}

// TestG326AwakeBranchFallback: a retry the builder gives back reaches Node
// once with the claim and the generation, and no entered row (Go wrote
// none); an edit's carries the row Go wrote.
func TestG326AwakeBranchFallback(t *testing.T) {
	for _, c := range []struct {
		name, frame, row string
	}{
		{"retry", g326Retry, ""},
		{"edit", g326Edit, "th5--user-1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dropped := make(chan struct{})
			h := awakeHarness(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
				return "", nil, func() { close(dropped) }, "test fallback"
			})
			h.write(t, c.frame)
			env := h.nextMessage(t)
			select {
			case <-dropped:
			case <-time.After(5 * time.Second):
				t.Fatal("drop was not called")
			}
			if env.ClaimID == "" || env.Gid == 0 || env.Plugins == nil || *env.Plugins || env.Payload != c.frame {
				t.Fatalf("envelope %+v", env)
			}
			switch {
			case c.row == "" && env.Entered != nil:
				t.Fatalf("a retry forwarded with an entered row %+v", env.Entered)
			case c.row != "" && (env.Entered == nil || env.Entered.ID != c.row):
				t.Fatalf("an edit forwarded with entered %+v", env.Entered)
			}
			if _, ok := h.gen.GoTurn("th5"); ok {
				t.Fatal("a Go turn was registered")
			}
		})
	}
}

// TestG326AwakeBranchNotTaken: with ALMA_NODE_AWAKE_BRANCH=1, plugins that
// may take part, or a source, a retry goes to Node's handler unbuilt.
func TestG326AwakeBranchNotTaken(t *testing.T) {
	for _, c := range []struct {
		name, env string
		gate      bool
		frame     string
	}{
		{"kill switch", "1", false, g326Retry},
		{"kill switch edit", "1", false, g326Edit},
		{"plugins", "", true, g326Regen},
		{"source", "", false, strings.Replace(g326Retry, `"model"`, `"source":"telegram","model"`, 1)},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("ALMA_NODE_AWAKE_BRANCH", c.env)
			builds := make(chan struct{}, 1)
			h := awakeHarness(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
				builds <- struct{}{}
				return "", nil, nil, "unexpected"
			})
			gate := c.gate
			h.svc.ctl.PluginGate = func(context.Context, string) bool { return gate }
			h.write(t, c.frame)
			env := h.nextMessage(t)
			if env.ClaimID == "" || env.Payload != c.frame {
				t.Fatalf("envelope %+v", env)
			}
			select {
			case <-builds:
				t.Fatal("the builder was called")
			default:
			}
		})
	}
}
