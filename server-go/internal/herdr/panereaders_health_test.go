package herdr

import (
	"testing"
	"time"
)

func TestPaneHealthUnchangedScreenDoesNotDriftOrSpamRedecorate(t *testing.T) {
	now := float64(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC).UnixMilli())
	screen := "■ You've hit your usage limit. Resets in 2h 15m.\n❯ "
	calls := 0
	redecorates := 0

	r := &PaneReaders{
		EnableHealth: true,
		Now:          func() float64 { return now },
		Spawn:        func(f func()) { f() },
		Redecorate:   func() { redecorates++ },
		Call: func(method string, _ any, _ time.Duration) (any, error) {
			if method == "pane.read" {
				calls++
				return obj("read", obj("text", screen)), nil
			}
			return nil, nil
		},
	}

	pane := obj("agent", "codex", "agent_status", "idle")

	// First read parses the relative limit and triggers one redecorate.
	_, _ = r.PaneHealth("hc:p1", pane)
	lim1, _ := r.PaneHealth("hc:p1", pane)
	if lim1 == nil || lim1.ResetAt <= 0 {
		t.Fatalf("expected parsed usage limit with ResetAt > 0, got %+v", lim1)
	}
	if redecorates != 1 {
		t.Fatalf("redecorates after first read = %d, want 1", redecorates)
	}

	// Advancing past the 4s screen poll interval with identical screen text must
	// not drift ResetAt or trigger additional redecorate broadcasts.
	for _, step := range []float64{5_000, 5_000, 5_000} {
		now += step
		limNext, _ := r.PaneHealth("hc:p1", pane)
		if limNext == nil || limNext.ResetAt != lim1.ResetAt {
			t.Fatalf("ResetAt drifted on unchanged screen: got %+v, want %d", limNext, lim1.ResetAt)
		}
	}
	if calls < 4 {
		t.Fatalf("expected periodic pane.read calls, got %d", calls)
	}
	if redecorates != 1 {
		t.Fatalf("redecorates after unchanged polls = %d, want 1", redecorates)
	}

	// Changing the screen text clears the limit and triggers a redecorate.
	screen = "Done.\n❯ "
	now += 5_000
	_, _ = r.PaneHealth("hc:p1", pane)
	limCleared, _ := r.PaneHealth("hc:p1", pane)
	if limCleared != nil {
		t.Fatalf("expected usage limit to clear after screen changed, got %+v", limCleared)
	}
	if redecorates != 2 {
		t.Fatalf("redecorates after screen clear = %d, want 2", redecorates)
	}
}
