package acphost

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestG279c2cSummarySessions: each summariser call on an ACP summary model
// runs in an agent session of its own, keyed off the thread, stopped when
// the call ends (answered, read to the end, or given up), and the thread's
// own session is left alone.
func TestG279c2cSummarySessions(t *testing.T) {
	old := runSummaryStop
	stopped := make(chan struct{}, 16)
	runSummaryStop = func(f func()) {
		f()
		stopped <- struct{}{}
	}
	t.Cleanup(func() { runSummaryStop = old })
	a := &fakeAgent{}
	h, _ := newHost(t, a, nil)
	ctx := context.Background()
	if _, err := h.Model(ctx, &nodebridge.TurnPrepareResponse{ThreadID: "th", ProviderID: "claude", ModelID: "opus",
		ACP: &nodebridge.TurnACP{Config: cfg, AcpCommand: "claude-code-acp"}}, nil); err != nil {
		t.Fatal(err)
	}
	effort, fast := "high", true
	m := h.SummaryModel("th", "claude", "opus", &nodebridge.TurnACP{Config: cfg, AcpCommand: "claude-code-acp", ReasoningEffort: effort, FastMode: &fast})
	if m.Provider() != "acp" || m.ModelID() != "opus" {
		t.Fatalf("model %s %s", m.Provider(), m.ModelID())
	}
	lastKey := func() string { return "th" + SummarySessionMark + strconv.FormatInt(summarySeq.Load(), 10) }
	prompt := provider.CallOptions{Prompt: provider.Prompt{{Role: "user", Content: []provider.Part{{Type: provider.PartText, Text: "sum"}}}}}
	news := func() int {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.news
	}

	if _, err := m.DoGenerate(ctx, prompt); err != nil {
		t.Fatal(err)
	}
	k1 := lastKey()
	if h.mgr.Has(k1, "claude") {
		t.Fatalf("generate left %s running", k1)
	}
	res, err := m.DoStream(ctx, prompt)
	if err != nil {
		t.Fatal(err)
	}
	k2 := lastKey()
	if k2 == k1 || !strings.HasPrefix(k2, "th#alma-summary-") || !h.mgr.Has(k2, "claude") {
		t.Fatalf("stream key %q after %q", k2, k1)
	}
	for range res.Stream {
	}
	if h.mgr.Has(k2, "claude") {
		t.Fatal("a read stream left its session")
	}
	// Given up after the first part (or with none).
	res, err = m.DoStream(ctx, prompt)
	if err != nil {
		t.Fatal(err)
	}
	k3 := lastKey()
	for range res.Stream {
		break
	}
	if h.mgr.Has(k3, "claude") {
		t.Fatal("a stream given up left its session")
	}
	// A stream never read ends with its context.
	cctx, cancel := context.WithCancel(ctx)
	if _, err = m.DoStream(cctx, prompt); err != nil {
		t.Fatal(err)
	}
	k4 := lastKey()
	for len(stopped) > 0 {
		<-stopped
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("no stop after the context ended")
	}
	if h.mgr.Has(k4, "claude") {
		t.Fatal("an unread stream outlived its context")
	}
	if got := news(); got != 5 {
		t.Fatalf("sessions opened %d, want the thread's and one per call", got)
	}
	if !h.mgr.Has("th", "claude") {
		t.Fatal("the thread's own session was stopped")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, k := range []string{k1, k2, k3, k4} {
		if _, ok := h.sources[k]; ok {
			t.Fatalf("host kept %s", k)
		}
	}
	if len(h.pins) != 1 || len(h.targets) != 1 {
		t.Fatalf("pins %d targets %d, want the thread's only", len(h.pins), len(h.targets))
	}
}
