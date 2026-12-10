package app

import (
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUx33Parse(t *testing.T) {
	cases := []struct {
		in    string
		limit bool
		reset string
	}{
		{`{"error":"x","details":{"statusCode":429,"resetAt":"2026-11-15T07:40:00.000Z"}}`, true, "2026-11-15T07:40:00Z"},
		{`{"error":"x","details":{"type":"rate_limit_error"}}`, true, ""},
		{`{"error":"x","details":{"code":"insufficient_quota"}}`, true, ""},
		{`{"error":"x","code":"RESOURCE_EXHAUSTED"}`, true, ""},
		{`{"error":"x","details":{"statusCode":500,"type":"server_error"}}`, false, ""},
		{`{"error":"bad key","details":{"statusCode":401}}`, false, ""},
		{`not json`, false, ""},
	}
	for _, c := range cases {
		ok, at := ux33Parse([]byte(c.in))
		if ok != c.limit {
			t.Errorf("%s: limit %v, want %v", c.in, ok, c.limit)
		}
		got := ""
		if !at.IsZero() {
			got = at.UTC().Format(time.RFC3339)
		}
		if got != c.reset {
			t.Errorf("%s: reset %q, want %q", c.in, got, c.reset)
		}
	}
}

func TestUx33State(t *testing.T) {
	now := time.Date(2026, 11, 15, 7, 0, 0, 0, time.UTC)
	ux33Now = func() time.Time { return now }
	defer func() { ux33Now = time.Now }()
	a := &App{states: map[string]*threadState{}, generating: map[string]bool{}}
	ts := &threadState{id: "t1", lastError: "429 Too Many Requests"}
	a.states["t1"] = ts
	a.ux33OnError(ts, []byte(`{"details":{"statusCode":429,"resetAt":"2026-11-15T07:40:00Z"}}`))
	if a.ux33Title(ts) != "Usage limit reached" {
		t.Fatalf("title %q", a.ux33Title(ts))
	}
	if l := a.ux33Line(ts); l == "" || l[:6] != "Resets" {
		t.Fatalf("line %q", l)
	}
	// The server scheduled the resume: the line says when it goes out.
	a.threads = []api.Thread{{ID: "t1", Metadata: []byte(`{"scheduledSend":{"text":"Continue","at":1763190030000,"createdAt":1763190000000}}`)}}
	if line := a.ux33Line(ts); len(line) < 7 || line[:7] != "Resumes" {
		t.Fatalf("scheduled line %q", line)
	}
	// Superseded by another error: no longer a limit.
	ts.lastError = "another error"
	if a.ux33Of(ts) != nil || a.ux33Line(ts) != "" {
		t.Fatal("stale limit still shown")
	}
	if a.ux33Title(ts) != "Generation error" {
		t.Fatal("stale limit still titles the card")
	}
	// A new error that is not a limit drops it.
	a.ux33OnError(ts, []byte(`{"details":{"statusCode":500}}`))
	if a.ux33[ts.id] != nil {
		t.Fatal("non-limit error kept the limit")
	}
	// Past the reset, with no send set, nothing is offered.
	a.threads[0].Metadata = nil
	ts.lastError = "429"
	a.ux33OnError(ts, []byte(`{"details":{"statusCode":429,"resetAt":"2026-11-15T06:00:00Z"}}`))
	if a.ux33Line(ts) != "" {
		t.Fatal("line after the reset passed")
	}
}
