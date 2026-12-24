package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestParseThreadSend(t *testing.T) {
	obj := func(s string) *jsonx.Object {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		return o
	}
	for _, c := range []struct {
		body, want string
		status     int
	}{
		{`{}`, "", 400},
		{`{"text":"  \n "}`, "", 400},
		{`{"text":7}`, "", 400},
		{`{"text":" hi ","model":" p:m ","fromThreadId":" f "}`, "hi|p:m|f", 0},
		{`{"text":"hi","model":"  ","fromThreadId":3}`, "hi||", 0},
		{`{"text":"hi","fromThreadId":"t1"}`, "", 400},
		{`{"text":"hi","fromThreadId":" t1 "}`, "", 400},
	} {
		in, status, msg := parseThreadSend(obj(c.body), "t1")
		if status != c.status {
			t.Errorf("%s: status %d (%s), want %d", c.body, status, msg, c.status)
			continue
		}
		if status == 0 {
			if got := in.text + "|" + in.model + "|" + in.fromThreadID; got != c.want {
				t.Errorf("%s: %q, want %q", c.body, got, c.want)
			}
		}
	}
	long := jsonx.NewObject()
	long.Set("text", strings.Repeat("é", threadSendMaxLength))
	if _, status, _ := parseThreadSend(long, "t"); status != 0 {
		t.Fatalf("100000 UTF-16 units refused")
	}
	long.Set("text", strings.Repeat("😀", threadSendMaxLength/2)+"x")
	if _, status, msg := parseThreadSend(long, "t"); status != http.StatusBadRequest || msg != "text must be at most 100000 characters" {
		t.Fatalf("100001 UTF-16 units: %d %q", status, msg)
	}
}

func TestThreadSendContext(t *testing.T) {
	got, ok := threadSendContext("f1", "")
	if !ok || !strings.HasPrefix(got, "<system-notice>This message was sent by another Alma thread, f1, with `alma thread send`: that session") ||
		!strings.HasSuffix(got, "and anything left open.</system-notice>") {
		t.Fatalf("no title: %q", got)
	}
	got, _ = threadSendContext("f1", strings.Repeat("a", 130))
	if !strings.Contains(got, `f1 ("`+strings.Repeat("a", 120)+`"), with`) {
		t.Fatalf("title cut: %q", got)
	}
	if _, ok := threadSendContext("f1", strings.Repeat("a", 119)+"😀"); ok {
		t.Fatal("a cut inside a surrogate pair is Node's")
	}
}

func TestPickAutoModel(t *testing.T) {
	base := func() autoModelInputs {
		return autoModelInputs{
			enabled:           []string{"p:a", "p:dall-e-3", "q:b"},
			recent:            func() ([]string, error) { return nil, nil },
			resolveUnprefixed: func(id string) (string, error) { return "", nil },
		}
	}
	type tc struct {
		name          string
		mod           func(*autoModelInputs)
		model, source string
	}
	for _, c := range []tc{
		{"thread", func(in *autoModelInputs) { in.threadModel = " q:b " }, "q:b", "thread"},
		{"default", func(in *autoModelInputs) { in.threadModel = "x:gone"; in.defaultModel = "p:a" }, "p:a", "default"},
		{"unprefixed", func(in *autoModelInputs) {
			in.threadModel = "b"
			in.resolveUnprefixed = func(id string) (string, error) { return "q:" + id, nil }
		}, "q:b", "thread"},
		{"recent skips image-only", func(in *autoModelInputs) {
			in.recent = func() ([]string, error) { return []string{"p:dall-e-3", "q:b"}, nil }
		}, "q:b", "recent-thread"},
		{"first enabled", func(in *autoModelInputs) {}, "p:a", "first-enabled"},
		{"boundary", func(in *autoModelInputs) { in.threadModel = "p:a"; in.allowed = []string{"q:b"} }, "q:b", "first-enabled"},
		{"unverified", func(in *autoModelInputs) { in.enabled = nil; in.threadModel = "z:z" }, "z:z", "unverified"},
		{"unverified raw trim", func(in *autoModelInputs) { in.enabled = nil; in.threadModel = " "; in.defaultModel = "d:d" }, "d:d", "unverified"},
		{"null", func(in *autoModelInputs) { in.enabled = nil }, "", ""},
		{"outside boundary", func(in *autoModelInputs) { in.enabled = nil; in.threadModel = "z:z"; in.allowed = []string{"q:b"} }, "", ""},
	} {
		in := base()
		c.mod(&in)
		m, src, why := pickAutoModel(in)
		if why != "" || m != c.model || src != c.source {
			t.Errorf("%s: %q %q %q, want %q %q", c.name, m, src, why, c.model, c.source)
		}
	}
	in := base()
	in.recent = func() ([]string, error) { return nil, errors.New("x") }
	if _, _, why := pickAutoModel(in); why == "" {
		t.Fatal("a failed recent read is Node's")
	}
}

func TestAutoModelReads(t *testing.T) {
	ctx := context.Background()
	db := routetest.DB(t, `
CREATE TABLE providers (id TEXT PRIMARY KEY, enabled INTEGER, api_key TEXT, models TEXT, available_models TEXT, created_at INTEGER);
INSERT INTO providers VALUES ('old', 1, 'k', '["m1",{"id":"m2"},{"id":""},5]', '[]', 1);
INSERT INTO providers VALUES ('new', 1, 'dummy', '["n1"]', '[]', 2);
INSERT INTO providers VALUES ('off', 0, 'k', '["o1"]', '[]', 3);
CREATE TABLE chat_threads (id TEXT PRIMARY KEY, model TEXT, updated_at TEXT, prompt_app_id TEXT, metadata TEXT);
INSERT INTO chat_threads VALUES ('a', 'old:m1', '2026-01-01', NULL, NULL);
INSERT INTO chat_threads VALUES ('b', 'new:n1', '2026-01-03', NULL, '{"teamChannel":true}');
INSERT INTO chat_threads VALUES ('c', 'old:m2', '2026-01-02', NULL, '{}');
INSERT INTO chat_threads VALUES ('d', 'x:y', '2026-01-04', 'app', NULL);
INSERT INTO chat_threads VALUES ('e', 'z:z', '2026-01-05', NULL, NULL);
INSERT INTO chat_threads VALUES ('f', 'lane:m', '2026-01-06', NULL, '{"botLane":{"botId":"alma","roomThreadId":"a"}}');
`)
	got, why := enabledModelStrings(ctx, db)
	if why != "" || strings.Join(got, ",") != "new:n1,old:m1,old:m2" {
		t.Fatalf("enabled %q %q", got, why)
	}
	if r, err := resolveUnprefixedModel(ctx, db, "m2"); err != nil || r != "old:m2" {
		t.Fatalf("unprefixed m2: %q %v", r, err)
	}
	if r, _ := resolveUnprefixedModel(ctx, db, "n1"); r != "" {
		t.Fatalf("a dummy key's provider resolved: %q", r)
	}
	rec, err := recentThreadModels(ctx, db, "e", 5)
	if err != nil || strings.Join(rec, ",") != "old:m2,old:m1" {
		t.Fatalf("recent %q %v", rec, err)
	}
}

func TestLeadThread(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ALMA_USER_DATA_DIR", dir)
	if leadThread("t1") {
		t.Fatal("no leads file")
	}
	if err := os.MkdirAll(filepath.Join(dir, "leads"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "leads", "leads.json"), []byte(`{"leads":{"alma:t1":{"active":true},"alma:t2":{"active":false}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if !leadThread("t1") || leadThread("t2") || leadThread("t3") {
		t.Fatal("lead reads")
	}
}

func TestSendsInFlight(t *testing.T) {
	var c sendsInFlight
	c.add("t", 1)
	c.add("t", 1)
	c.add("t", -1)
	if c.get("t") != 1 {
		t.Fatal(c.get("t"))
	}
	c.add("t", -1)
	if c.get("t") != 0 || len(c.m) != 0 {
		t.Fatal("not removed")
	}
}

func TestThreadSendSteeredBodyAndEffortIsolation(t *testing.T) {
	// Plain steer without model/effort omits ignored & warning.
	plain := threadSendSteeredBody("t1", "", "")
	if plain.Val("steered") != true || plain.Has("ignored") || plain.Has("warning") {
		t.Fatalf("plain steered body = %s", jsonx.Marshal(plain))
	}

	// Steer with reasoningEffort reports ignored + warning.
	withEffort := threadSendSteeredBody("t1", "", "high")
	if got := string(jsonx.Marshal(withEffort.Val("ignored"))); got != `["reasoningEffort"]` {
		t.Fatalf("ignored = %s", got)
	}
	if w, _ := withEffort.Val("warning").(string); !strings.Contains(w, "reasoningEffort ignored") {
		t.Fatalf("warning = %q", w)
	}

	// Steer with both model and reasoningEffort names both.
	withBoth := threadSendSteeredBody("t1", "p:m", "max")
	if got := string(jsonx.Marshal(withBoth.Val("ignored"))); got != `["model","reasoningEffort"]` {
		t.Fatalf("ignored = %s", got)
	}
	if w, _ := withBoth.Val("warning").(string); !strings.Contains(w, "model and reasoningEffort ignored") {
		t.Fatalf("warning = %q", w)
	}

	// Borrowed interactive settings carry tools/MCP only — never cached effort/fastMode.
	borrowed := turnSettings{
		toolKeys: []any{"Read", "Glob"},
		mcp:      []any{"m1"},
		effort:   "xhigh",
		fast:     true,
	}
	userTurn := jsonx.NewObject()
	meta := jsonx.NewObject()
	noExplicit := threadSendFrameData("target", "p:m", userTurn, meta, borrowed, "", "")
	if noExplicit.Has("reasoningEffort") || noExplicit.Has("fastMode") {
		t.Fatalf("borrowed effort/fastMode leaked into frame: %s", jsonx.Marshal(noExplicit))
	}
	if got := string(jsonx.Marshal(noExplicit.Val("tools"))); got != `["Read","Glob"]` {
		t.Fatalf("tools = %s", got)
	}
	if got := string(jsonx.Marshal(noExplicit.Val("enabledMCPServerIds"))); got != `["m1"]` {
		t.Fatalf("mcp = %s", got)
	}

	// Explicit --effort IS forwarded.
	withExplicit := threadSendFrameData("target", "p:m", userTurn, meta, borrowed, "low", "")
	if withExplicit.Val("reasoningEffort") != "low" {
		t.Fatalf("explicit effort missing: %s", jsonx.Marshal(withExplicit))
	}
}
