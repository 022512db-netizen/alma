package server

import (
	"context"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestSavedUsers(t *testing.T) {
	var s Server
	in := jsonx.NewObject()
	in.Set("threadId", "t")
	ok := jsonx.NewObject()
	ok.Set("ok", true)
	ok.Set("id", "row-1")
	s.savedUsers.put(in, ok)
	if su := s.turnSavedUser("t", true, "", "app"); su.ID != "row-1" || su.Why != "" {
		t.Fatalf("saved: %+v", su)
	}
	// A Go turn's error retry asks again for the same send: the same row.
	if su := s.turnSavedUser("t", true, "", "app"); su.ID != "row-1" || su.Why != "" {
		t.Fatalf("retry attempt: %+v", su)
	}
	if su := s.turnSavedUser("t", false, "", "app"); su.ID != "" || su.Why != "" {
		t.Fatalf("no user message: %+v", su)
	}
	// An older Node without the word: a retry has none.
	if su := s.turnSavedUser("t", nil, "m1", "app"); su.ID != "" || su.Why != "" {
		t.Fatalf("retry: %+v", su)
	}
	// No save reached Go for this thread: not Go's to say.
	if su := s.turnSavedUser("u", true, "", "app"); su.Why == "" {
		t.Fatalf("unknown: %+v", su)
	}
	// A save older than the TTL belonged to another send.
	r := s.savedUsers.m["t"]
	r.at = r.at.Add(-savedUserTTL - time.Second)
	s.savedUsers.m["t"] = r
	if su := s.turnSavedUser("t", true, "", "app"); su.Why == "" {
		t.Fatalf("stale: %+v", su)
	}
	// A retry attempt after a long first attempt: the row its
	// turn_prompt read is still the send's (Discord: watsonldac).
	s.savedUsers.put(in, ok)
	if su := s.turnSavedUser("t", true, "", "app"); su.ID != "row-1" {
		t.Fatalf("first attempt: %+v", su)
	}
	r = s.savedUsers.m["t"]
	r.at = r.at.Add(-savedUserTTL - time.Second)
	s.savedUsers.m["t"] = r
	s.savedUsers.retake("t")
	if su := s.turnSavedUser("t", true, "", "app"); su.ID != "row-1" || su.Why != "" {
		t.Fatalf("retry after the TTL: %+v", su)
	}
	// A save no turn_prompt read yet is not a retry's.
	s.savedUsers.put(in, ok)
	r = s.savedUsers.m["t"]
	r.at = r.at.Add(-savedUserTTL - time.Second)
	s.savedUsers.m["t"] = r
	s.savedUsers.retake("t")
	if su := s.turnSavedUser("t", true, "", "app"); su.Why == "" {
		t.Fatalf("unread stale: %+v", su)
	}
	fb := jsonx.NewObject()
	fb.Set("ok", false)
	fb.Set("fallback", "images")
	s.savedUsers.put(in, fb)
	if su := s.turnSavedUser("t", true, "", "app"); su.Why != "Node saved the user row (images)" {
		t.Fatalf("fallback: %+v", su)
	}
	s.savedUsers.put(in, nil)
	if su := s.turnSavedUser("t", true, "", "app"); su.Why == "" {
		t.Fatalf("no answer: %+v", su)
	}
}

func TestTurnWorkspace(t *testing.T) {
	db := routetest.DB(t, `
CREATE TABLE workspaces (id TEXT PRIMARY KEY, path TEXT, remote_host_id TEXT);
CREATE TABLE chat_threads (id TEXT PRIMARY KEY, workspace_id TEXT, enable_artifacts INTEGER DEFAULT 0, artifact_workspace_id TEXT);
INSERT INTO workspaces VALUES ('w', '/w', NULL), ('r', '/r', 'h1'), ('a', '/a', 'h2'), ('e', '', NULL);
INSERT INTO chat_threads VALUES ('plain', 'w', 0, NULL), ('remote', 'r', 0, 'a'), ('arts', 'r', 1, 'a'),
 ('arts-empty', 'w', 1, 'e'), ('none', NULL, 0, NULL), ('empty', 'e', 0, NULL);
`)
	str := func(p *string) string {
		if p == nil {
			return "null"
		}
		return *p
	}
	for _, c := range []struct{ thread, path, host, why string }{
		{"plain", "/w", "null", ""},
		{"remote", "/r", "h1", ""},
		{"arts", "/a", "null", ""},
		{"arts-empty", "/w", "null", ""},
		{"none", "null", "null", ""},
		{"empty", "null", "null", ""},
		{"missing", "null", "null", "no thread row"},
	} {
		w := turnWorkspace(context.Background(), db, c.thread)
		if str(w.Path) != c.path || str(w.HostID) != c.host || w.Why != c.why {
			t.Fatalf("%s: path %s host %s why %q", c.thread, str(w.Path), str(w.HostID), w.Why)
		}
	}
}

func TestStoredReasoningLevels(t *testing.T) {
	v, _ := jsonx.Parse([]byte(`{"availableModels":[{"id":"a","capabilityOverrides":{"reasoningLevels":null},"capabilities":{"reasoningLevels":["low","high"]}},{"id":"b","capabilities":{"reasoningLevels":[1]}},{"id":"c"}]}`))
	row, _ := jsonx.AsObject(v)
	if l, ok := storedReasoningLevels(row, "a"); !ok || len(l) != 2 {
		t.Fatalf("a: %v %v", l, ok)
	}
	if _, ok := storedReasoningLevels(row, "b"); ok {
		t.Fatal("b: a number level")
	}
	if l, ok := storedReasoningLevels(row, "c"); !ok || l != nil {
		t.Fatalf("c: %v", l)
	}
}

// G7 part 6: the turn clock Go's entry stamped is read by the send's first
// turn_prompt only (a retry attempt's prompt has Node's own stamp).
func TestSavedUsersTurnClock(t *testing.T) {
	var s Server
	in := jsonx.NewObject()
	in.Set("threadId", "t")
	in.Set("turnStartedAtMs", int64(1700000000123))
	ok := jsonx.NewObject()
	ok.Set("ok", true)
	ok.Set("id", "row-1")
	s.savedUsers.put(in, ok)
	if su := s.turnSavedUser("t", true, "", "app"); su.ID != "row-1" || su.TurnStartedAtMs != 1700000000123 {
		t.Fatalf("first prompt: %+v", su)
	}
	if su := s.turnSavedUser("t", true, "", "app"); su.ID != "row-1" || su.TurnStartedAtMs != 0 {
		t.Fatalf("retry attempt: %+v", su)
	}
}
