package mobilerelay

import (
	"strings"
	"testing"
	"time"
)

func TestRepeatGuardRefusesAChatReadInALoop(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var lines []string
	g := newRepeatGuard(func(level string, parts ...string) { lines = append(lines, level+" "+strings.Join(parts, " ")) })
	g.now = func() time.Time { return now }

	for i := 0; i < repeatLimit; i++ {
		if !g.allow("GET", "/api/threads/t1", "phone-a") {
			t.Fatalf("read %d refused", i+1)
		}
	}
	if g.allow("GET", "/api/threads/t1", "phone-a") {
		t.Fatal("read past the limit answered")
	}
	// Another chat, another phone, a sub-resource, a write: not held to it.
	for _, c := range [][3]string{
		{"GET", "/api/threads/t2", "phone-a"},
		{"GET", "/api/threads/t1", "phone-b"},
		{"GET", "/api/threads/t1/subagents/live", "phone-a"},
		{"POST", "/api/threads/t1", "phone-a"},
		{"GET", "/api/threads", "phone-a"},
	} {
		if !g.allow(c[0], c[1], c[2]) {
			t.Errorf("%v refused", c)
		}
	}
	for i := 0; i < 10; i++ {
		g.allow("GET", "/api/threads/t1", "phone-a")
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "GET /api/threads/t1 by phone phone-a") {
		t.Fatalf("log = %q, want one line naming the read", lines)
	}

	now = now.Add(repeatWindow)
	if !g.allow("GET", "/api/threads/t1", "phone-a") {
		t.Fatal("still refused in the next minute")
	}
	if len(lines) != 2 || !strings.Contains(lines[1], "refused 11 of 41 reads") {
		t.Fatalf("summary = %q", lines)
	}
}

func TestRepeatGuardNil(t *testing.T) {
	var g *repeatGuard
	if !g.allow("GET", "/api/threads/t1", "") {
		t.Fatal("a nil guard refused")
	}
}
