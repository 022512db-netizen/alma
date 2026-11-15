package app

import (
	"testing"
	"time"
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
	l := a.ux33Of(ts)
	l.armed = true
	if line := a.ux33Line(ts); line[:7] != "Resumes" {
		t.Fatalf("armed line %q", line)
	}
	// Generating, cancelled or superseded: the armed retry does nothing.
	a.generating["t1"] = true
	a.ux33Fire("t1", l)
	if !l.armed || ts.lastError == "" {
		t.Fatal("fired while generating")
	}
	a.generating["t1"] = false
	ts.lastError = "another error"
	a.ux33Fire("t1", l)
	if !l.armed || a.ux33Of(ts) != nil {
		t.Fatal("fired for an error no longer shown")
	}
	if a.ux33Title(ts) != "Generation error" {
		t.Fatal("stale limit still titles the card")
	}
	// A new error that is not a limit drops it.
	a.ux33OnError(ts, []byte(`{"details":{"statusCode":500}}`))
	if a.ux33[ts.id] != nil {
		t.Fatal("non-limit error kept the limit")
	}
	// Past the reset, nothing is offered.
	ts.lastError = "429"
	a.ux33OnError(ts, []byte(`{"details":{"statusCode":429,"resetAt":"2026-11-15T06:00:00Z"}}`))
	if a.ux33Line(ts) != "" {
		t.Fatal("line after the reset passed")
	}
}
