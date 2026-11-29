package app

import (
	"testing"
	"time"
)

// TestBpSleepers: of the tabs off screen, the three seen last keep their
// page for bpHiddenTTL; the rest, and any older, let it go (X:
// @PZzJMtKm1y73207: seven unseen pages held 5 GB after days).
func TestBpSleepers(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration) *bpTab { return &bpTab{seenAt: now.Add(-d)} }
	a, b, c, d, e := ago(time.Minute), ago(2*time.Minute), ago(3*time.Minute), ago(4*time.Minute), ago(25*time.Minute)
	out, next := bpSleepers([]*bpTab{e, d, c, b, a}, now)
	if len(out) != 2 || !(out[0] == d && out[1] == e) {
		t.Fatalf("slept %d tabs, want the 4th most recent and the stale one", len(out))
	}
	if want := c.seenAt.Add(bpHiddenTTL); !next.Equal(want) {
		t.Fatalf("next = %v, want %v (the oldest kept tab's expiry)", next, want)
	}
	old := ago(bpHiddenTTL + time.Second)
	if out, next := bpSleepers([]*bpTab{old}, now); len(out) != 1 || !next.IsZero() {
		t.Fatalf("a lone tab unseen past the TTL must sleep, got %d, next %v", len(out), next)
	}
}

// TestBpSleptTabKeepsURL: a tab whose page went keeps its URL and title,
// so showing it again loads the page anew.
func TestBpSleptTabKeepsURL(t *testing.T) {
	a := &App{}
	tb := a.bpBlank("")
	tb.url, tb.title, tb.loaded, tb.audible = "https://example.com/a", "Example", "https://example.com/a", true
	a.bpDropView(tb)
	if tb.url != "https://example.com/a" || tb.title != "Example" {
		t.Fatalf("slept tab = %q %q, want its URL and title kept", tb.url, tb.title)
	}
	if tb.loaded != "" || tb.audible {
		t.Fatal("a slept tab still claims a loaded, audible page")
	}
}

// TestC4AgentIdle: a background agent page the agent left alone for the
// TTL falls off the parking list; a busy one stays.
func TestC4AgentIdle(t *testing.T) {
	a := &App{}
	s := a.c4S()
	now := time.Now()
	s.agentWs = []string{"old", "busy"}
	s.agentAt = map[string]time.Time{"old": now.Add(-bpHiddenTTL - time.Minute), "busy": now.Add(-time.Minute)}
	next := a.c4AgentIdle(now)
	if len(s.agentWs) != 1 || s.agentWs[0] != "busy" {
		t.Fatalf("agentWs = %v, want [busy]", s.agentWs)
	}
	if want := s.agentAt["busy"].Add(bpHiddenTTL); !next.Equal(want) {
		t.Fatalf("next = %v, want %v", next, want)
	}
}
