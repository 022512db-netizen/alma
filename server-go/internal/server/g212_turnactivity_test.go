package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const g212Schema = `CREATE TABLE activity_sessions (id TEXT PRIMARY KEY, started_at INTEGER NOT NULL, ended_at INTEGER, duration_ms INTEGER,
 trigger_kind TEXT NOT NULL DEFAULT 'idle', app_names TEXT NOT NULL DEFAULT '[]', event_count INTEGER NOT NULL DEFAULT 0,
 snapshot_count INTEGER NOT NULL DEFAULT 0, total_bytes INTEGER NOT NULL DEFAULT 0, analysis_status TEXT NOT NULL DEFAULT 'pending',
 analysis_title TEXT, analysis_description TEXT, analysis_model TEXT, analysis_error TEXT, analyzed_at INTEGER,
 worth_memory INTEGER NOT NULL DEFAULT 0, worth_knowledge INTEGER NOT NULL DEFAULT 0, is_meeting INTEGER NOT NULL DEFAULT 0,
 storage_tier TEXT NOT NULL DEFAULT 'hot', entities TEXT NOT NULL DEFAULT '{}', topics TEXT NOT NULL DEFAULT '[]', project TEXT,
 highlights TEXT NOT NULL DEFAULT '[]', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
CREATE TABLE activity_events (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, timestamp INTEGER NOT NULL, kind TEXT NOT NULL,
 app_name TEXT, data TEXT NOT NULL DEFAULT '{}', created_at INTEGER NOT NULL);`

func g212Msgs(t *testing.T, js string) []any {
	t.Helper()
	var raws []json.RawMessage
	if err := json.Unmarshal([]byte(js), &raws); err != nil {
		t.Fatal(err)
	}
	out := make([]any, len(raws))
	for i, r := range raws {
		v, err := jsonx.Parse(r)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = v
	}
	return out
}

// The last user message is read from Go's conversion, as buildTurnActivity
// reads Node's model messages.
func TestG212LastUser(t *testing.T) {
	got, why := activityLastUser(g212Msgs(t, `[
		{"id":"u1","role":"user","parts":[{"type":"text","text":"old"}]},
		{"id":"a1","role":"assistant","parts":[{"type":"text","text":"ok"}]},
		{"id":"u2","role":"user","parts":[{"type":"text","text":"memories"},{"type":"text","text":"hi"}]},
		{"id":"a2","role":"assistant"}]`))
	if why != "" || string(got) != `[{"type":"text","text":"memories"},{"type":"text","text":"hi"}]` {
		t.Fatalf("last user: %s %q", got, why)
	}
	if got, why := activityLastUser(g212Msgs(t, `[{"id":"a1","role":"assistant","parts":[]}]`)); why != "" || string(got) != "null" {
		t.Fatalf("no user: %s %q", got, why)
	}
	if _, why := activityLastUser([]any{"x"}); why == "" {
		t.Fatal("not an object: read")
	}
}

func TestG212Part(t *testing.T) {
	db := routetest.DB(t, g212Schema)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.Local)
	ms := float64(now.UnixMilli())
	if _, err := db.Exec(`INSERT INTO activity_sessions (id, started_at, app_names, event_count, snapshot_count, created_at, updated_at) VALUES ('open', ?, '["Xcode"]', 3, 1, 0, 0)`, ms-5*60000); err != nil {
		t.Fatal(err)
	}
	var asked []string
	answer := `{"relevant":"## Relevant past activity\n- x"}`
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		asked = append(asked, r.URL.Path+" "+string(b))
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, answer)
	}))
	t.Cleanup(node.Close)
	s := &Server{
		Child:       nodechild.New(nodechild.Config{}), // Node up
		Bridge:      nodebridge.New(func() string { return strings.TrimPrefix(node.URL, "http://") }, "s"),
		activityNow: func() time.Time { return now },
	}
	ctx := context.Background()
	user := func(text string) []any {
		return g212Msgs(t, `[{"id":"u","role":"user","parts":[{"type":"text","text":`+string(jsonx.Marshal(text))+`}]}]`)
	}

	// A greeting: the digest and its hint, no search.
	part, why := s.turnActivityPart(ctx, db, user("hi"))
	if why != "" || !strings.HasPrefix(part, "\n\n## Recent activity context\n- Currently active: Xcode") || !strings.Contains(part, `The user just said "hi"`) || len(asked) != 0 {
		t.Fatalf("greeting: %q %q %v", part, why, asked)
	}

	// Short: nothing.
	if part, why := s.turnActivityPart(ctx, db, user("ok?")); part != "" || why != "" || len(asked) != 0 {
		t.Fatalf("short: %q %q", part, why)
	}

	// Substantive: Node's embedder answers.
	part, why = s.turnActivityPart(ctx, db, user("fix the build\n\n## Guidelines\nx"))
	if why != "" || part != "\n\n## Relevant past activity\n- x" || len(asked) != 1 || asked[0] != `/__alma_go/activity/control {"op":"relevant","userInput":"fix the build"}` {
		t.Fatalf("relevant: %q %q %v", part, why, asked)
	}
	answer = `{"relevant":null}`
	if part, why := s.turnActivityPart(ctx, db, user("fix the build")); part != "" || why != "" {
		t.Fatalf("none: %q %q", part, why)
	}
	// An old Node without the op: left to Node.
	answer = `{"error":"unknown op relevant"}`
	if part, why := s.turnActivityPart(ctx, db, user("fix the build")); part != "" || !strings.Contains(why, "unknown op") {
		t.Fatalf("old Node: %q %q", part, why)
	}

	// Node not up: no model loaded, no search.
	idle := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), Bridge: s.Bridge, activityNow: s.activityNow}
	n := len(asked)
	if part, why := idle.turnActivityPart(ctx, db, user("fix the build")); part != "" || why != "" || len(asked) != n {
		t.Fatalf("idle: %q %q", part, why)
	}

	// No activity tables: the greeting's digest is Node's.
	if _, why := s.turnActivityPart(ctx, routetest.DB(t, `CREATE TABLE x (id TEXT)`), user("hello")); why == "" {
		t.Fatal("no tables: built in Go")
	}

	t.Setenv("ALMA_NODE_TURN_ACTIVITY_PART", "1")
	if _, why := s.turnActivityPart(ctx, db, user("hi")); !strings.Contains(why, "kill switch") {
		t.Fatalf("kill switch: %q", why)
	}
}
