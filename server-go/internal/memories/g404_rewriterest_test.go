package memories

import (
	"context"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/routetest"
)

func g404Reset(t *testing.T) *time.Time {
	t.Helper()
	oldNow, oldBudget := rewriteNow, rewriteBudget
	clock := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	rewriteNow = func() time.Time { return clock }
	rewriteBudget = 30 * time.Millisecond
	rewriteRests.mu.Lock()
	rewriteRests.m = map[string]*rewriteStreak{}
	rewriteRests.mu.Unlock()
	t.Cleanup(func() {
		rewriteNow, rewriteBudget = oldNow, oldBudget
		rewriteRests.mu.Lock()
		rewriteRests.m = map[string]*rewriteStreak{}
		rewriteRests.mu.Unlock()
	})
	return &clock
}

func TestG404SlowRewriteRests(t *testing.T) {
	t.Setenv("ALMA_NODE_MEMORY_REWRITE_ALWAYS", "")
	clock := g404Reset(t)
	e := rsetup(t)
	e.settings(t, `{"memory":{"maxRetrievedMemories":3,"similarityThreshold":0}}`)
	routetest.Obj(t, e.reg, "POST", "/api/memories", `{"content":"aaaa"}`, 201)
	asked, slow := 0, true
	e.svc.Rewrite = func(ctx context.Context, q string) (string, error) {
		asked++
		if !slow {
			return "rewritten " + q, nil
		}
		<-ctx.Done()
		return "", ctx.Err()
	}
	run := func() string {
		e.run(t, `{"message":"aaaa","threadId":"t1","toolModel":"p:slow"}`)
		return e.f.calls[len(e.f.calls)-1]
	}
	for i := 0; i < rewriteRestAfter; i++ {
		if got := run(); got != "aaaa" {
			t.Fatalf("overrun %d searched %q", i, got)
		}
	}
	if asked != rewriteRestAfter {
		t.Fatalf("asked %d", asked)
	}
	// Resting: not asked, the user's words searched.
	start := time.Now()
	if got := run(); got != "aaaa" || asked != rewriteRestAfter {
		t.Fatalf("resting: searched %q, asked %d", got, asked)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("resting retrieval waited")
	}
	// Another tool model is asked.
	e.run(t, `{"message":"aaaa","threadId":"t1","toolModel":"p:other"}`)
	if asked != rewriteRestAfter+1 {
		t.Fatalf("other model asked %d", asked)
	}
	// The rest ends: one try; still slow, another rest.
	*clock = clock.Add(rewriteRestFor + time.Second)
	run()
	run()
	if asked != rewriteRestAfter+2 {
		t.Fatalf("after the rest asked %d, want one try", asked)
	}
	// It answers in time again: the rest is over for good.
	*clock = clock.Add(rewriteRestFor + time.Second)
	slow = false
	if got := run(); got != "rewritten aaaa" {
		t.Fatalf("searched %q", got)
	}
	if got := run(); got != "rewritten aaaa" || asked != rewriteRestAfter+4 {
		t.Fatalf("searched %q asked %d", got, asked)
	}
}

func TestG404KillSwitch(t *testing.T) {
	t.Setenv("ALMA_NODE_MEMORY_REWRITE_ALWAYS", "1")
	g404Reset(t)
	e := rsetup(t)
	e.settings(t, `{"memory":{"maxRetrievedMemories":3,"similarityThreshold":0}}`)
	routetest.Obj(t, e.reg, "POST", "/api/memories", `{"content":"aaaa"}`, 201)
	asked := 0
	e.svc.Rewrite = func(ctx context.Context, q string) (string, error) {
		asked++
		<-ctx.Done()
		return "", ctx.Err()
	}
	for i := 0; i < rewriteRestAfter+2; i++ {
		e.run(t, `{"message":"aaaa","threadId":"t1","toolModel":"p:slow"}`)
	}
	if asked != rewriteRestAfter+2 {
		t.Fatalf("asked %d", asked)
	}
}
