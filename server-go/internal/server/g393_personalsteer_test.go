package server

import (
	"context"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G393: a busy personal thread whose Node-less turn runs takes the text as
// a steer in Go and returns at once; one Go does not serve still goes to
// Node's op.
func TestG393PersonalSteer(t *testing.T) {
	ctx := context.Background()
	g := newG179Start(t)
	g.busyNow = true
	var steers []string
	g.p.steer = func(frame []byte) (bool, bool) {
		steers = append(steers, string(frame))
		return true, true
	}
	meta := jsonx.NewObject()
	meta.Set("personalRunId", "r1")
	ok, err := g.p.start(ctx, "t1", "openai:gpt", "more", "dispatch", meta, "")
	if !ok || err != nil {
		t.Fatalf("start: %v %v", ok, err)
	}
	want := `{"type":"steer_generation","data":{"threadId":"t1","userMessage":{"role":"user","parts":[{"type":"text","text":"more"}]},"source":"dispatch","userMessageMetadata":{"personalRunId":"r1"}}}`
	if len(steers) != 1 || steers[0] != want {
		t.Fatalf("steers %v", steers)
	}
	if len(g.frames) != 0 || g.sleeps != 0 {
		t.Errorf("started %d turns, waited %d polls", len(g.frames), g.sleeps)
	}

	// No source: still one, so the main conversation does not fork.
	steers = nil
	if ok, _ := g.p.start(ctx, "t1", "m", "x", "", nil, ""); !ok {
		t.Fatal("not steered")
	}
	if want := `{"type":"steer_generation","data":{"threadId":"t1","userMessage":{"role":"user","parts":[{"type":"text","text":"x"}]},"source":"personal"}}`; steers[0] != want {
		t.Errorf("frame %s", steers[0])
	}

	// Not served (a Node turn, or none to take it): Node's op, as before.
	for _, live := range []bool{true, false} {
		g := newG179Start(t)
		g.busyNow = true
		g.p.steer = func([]byte) (bool, bool) { return false, live }
		ok, err := g.p.start(ctx, "t1", "m", "x", "dispatch", nil, "")
		if ok || !errors.Is(err, httpx.ErrDefer) || httpx.DeferWhy(err) != "thread busy, Node steers" || len(g.frames) != 0 {
			t.Errorf("live %v: %v %v", live, ok, err)
		}
	}
}
