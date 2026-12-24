package refs

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestFuzzyScore(t *testing.T) {
	for _, c := range []struct {
		q      string
		fields []any
		want   float64
	}{
		{"", []any{"x"}, 1},
		{"abc", []any{"ABC"}, 100},
		{"ab", []any{"abc"}, 80},
		{"bc", []any{"abc"}, 59},
		{"ac", []any{"abc"}, 20},
		{"ab", []any{nil, "abc"}, 72},
		{"ab", []any{"x", "y", "abc"}, 48},
		{"budget review", []any{"the review of budget"}, 40},
		{"预算评审", []any{"年度预算和评审"}, 20},
		{"评审预算", []any{"年度预算和评审"}, 30},
		{"zz", []any{"abc"}, 0},
	} {
		got, ok := fuzzyScore(c.q, c.fields...)
		if !ok || got != c.want {
			t.Errorf("fuzzyScore(%q, %v) = %v, %v; want %v", c.q, c.fields, got, ok, c.want)
		}
	}
	if _, ok := fuzzyScore("İ", "x"); ok {
		t.Error("İ lowers differently in JS; want ok=false")
	}
	if _, ok := fuzzyScore("a", int64(3)); ok {
		t.Error("a number field would throw in Node; want ok=false")
	}
}

func TestClip(t *testing.T) {
	for _, c := range []struct {
		in   any
		max  int
		want string
	}{
		{nil, 5, ""},
		{"  a \n b  ", 9, "a b"},
		{"hello world", 7, "hello…"},
		{"abcdefgh", 5, "abcd…"},
	} {
		if got, ok := clip(c.in, c.max); !ok || got != c.want {
			t.Errorf("clip(%q, %d) = %q, %v; want %q", c.in, c.max, got, ok, c.want)
		}
	}
	if _, ok := clip("ab😀cd", 4); ok {
		t.Error("a cut through a surrogate pair: want ok=false")
	}
}

func TestNaturalRange(t *testing.T) {
	now := time.Date(2026, 11, 12, 20, 0, 0, 0, time.UTC) // a Thursday; Friday in Shanghai
	for _, c := range []struct{ label, tz, want string }{
		{"今天", "UTC", "2026-11-12..2026-11-13"},
		{"今天", "Asia/Shanghai", "2026-11-13..2026-11-14"},
		{"@Tomorrow", "UTC", "2026-11-13..2026-11-14"},
		{"本周", "UTC", "2026-11-09..2026-11-16"},
		{"last week", "UTC", "2026-11-02..2026-11-09"},
		{"下周一", "UTC", "2026-11-16..2026-11-17"},
		{"上星期天", "UTC", "2026-11-08..2026-11-09"},
		{"这礼拜日", "UTC", "2026-11-15..2026-11-16"},
		{"next month", "UTC", "2026-12-01..2027-01-01"},
		{"本月", "UTC", "2026-11-01..2026-12-01"},
		{"明年", "UTC", "2027-01-01..2028-01-01"},
		{"2030-02-03", "UTC", "2030-02-03..2030-02-04"},
		{"2030-02-30", "UTC", ""},
		{"nope", "UTC", ""},
	} {
		rng, err := naturalRange(c.label, now, c.tz)
		got := ""
		if rng != nil {
			got = rng.startDate + ".." + rng.endDate
		}
		if err != nil || got != c.want {
			t.Errorf("naturalRange(%q, %s) = %q, %v; want %q", c.label, c.tz, got, err, c.want)
		}
	}
}

func searchService(t *testing.T) (*Service, func(path string) (int, string, error)) {
	t.Helper()
	s, g, db := testService(t)
	for _, q := range []string{
		`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT NOT NULL, model TEXT, prompt_app_id TEXT, is_incognito INTEGER DEFAULT 0, is_favorited INTEGER DEFAULT 0, is_favorite_pinned INTEGER DEFAULT 0, favorite_pinned_order INTEGER, workspace_id TEXT, artifact_workspace_id TEXT, metadata TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`INSERT INTO chat_threads (id, title, model, is_favorited, created_at, updated_at) VALUES ('t1','Budget review','m1',0,'a','2026-01-03'),('t2','Budget notes',NULL,1,'a','2026-01-02'),('t3','Other',NULL,0,'a','2026-01-04')`,
		`INSERT INTO chat_threads (id, title, is_incognito, created_at, updated_at) VALUES ('t4','Budget secret',1,'a','2026-01-05')`,
		// A bot room member's hidden lane: no result of any search below.
		`INSERT INTO chat_threads (id, title, metadata, is_favorited, created_at, updated_at) VALUES ('t5','Budget lane','{"botLane":{"botId":"alma","roomThreadId":"t1"}}',1,'a','2026-01-06')`,
		`CREATE TABLE prompts (id TEXT PRIMARY KEY, name TEXT NOT NULL, content TEXT NOT NULL, sort_order INTEGER DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`INSERT INTO prompts VALUES ('p1','Budget prompt','Write the budget',0,'a','a')`,
		`CREATE TABLE providers (id TEXT PRIMARY KEY, name TEXT NOT NULL, type TEXT NOT NULL, models TEXT NOT NULL, enabled INTEGER NOT NULL DEFAULT 1, created_at TEXT NOT NULL)`,
		`INSERT INTO providers VALUES ('pa','Prov A','openai','["gpt-x",{"id":"org/m"},""]',1,'2'),('pb','Prov B','anthropic','["c"]',0,'1')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return s, func(path string) (int, string, error) { return call(t, g, "GET", path, "") }
}

func TestSearch(t *testing.T) {
	s, get := searchService(t)
	s.Now = func() time.Time { return time.Date(2026, 11, 12, 8, 0, 0, 0, time.UTC) }
	for _, c := range []struct{ path, want string }{
		{"/api/refs/search?kinds=thread", `{"query":"","results":[{"uri":"alma://thread/t2","kind":"thread","id":"t2","title":"Budget notes","score":1,"meta":{"updatedAt":"2026-01-02"}},{"uri":"alma://thread/t3","kind":"thread","id":"t3","title":"Other","score":1,"meta":{"updatedAt":"2026-01-04"}},{"uri":"alma://thread/t1","kind":"thread","id":"t1","title":"Budget review","subtitle":"m1","score":1,"meta":{"updatedAt":"2026-01-03"}}]}`},
		{"/api/refs/search?favoritesOnly=true&threadId=t1", `{"query":"","results":[{"uri":"alma://thread/t2","kind":"thread","id":"t2","title":"Budget notes","score":1,"meta":{"updatedAt":"2026-01-02"}}]}`},
		{"/api/refs/search?q=%20budget%20&kinds=thread,prompt&limit=2&limitPerKind=2", `{"query":" budget ","results":[{"uri":"alma://prompt/p1","kind":"prompt","id":"p1","title":"Budget prompt","subtitle":"Write the budget","score":80},{"uri":"alma://thread/t2","kind":"thread","id":"t2","title":"Budget notes","score":80,"meta":{"updatedAt":"2026-01-02"}}]}`},
		{"/api/refs/search?q=bu&kinds=thread", `{"query":"bu","results":[{"uri":"alma://thread/t2","kind":"thread","id":"t2","title":"Budget notes","score":80,"meta":{"updatedAt":"2026-01-02"}},{"uri":"alma://thread/t1","kind":"thread","id":"t1","title":"Budget review","subtitle":"m1","score":80,"meta":{"updatedAt":"2026-01-03"}}]}`},
		{"/api/refs/search?kinds=model,provider&limitPerKind=5", `{"query":"","results":[{"uri":"alma://model/pa/gpt-x","kind":"model","id":"pa:gpt-x","title":"gpt-x","subtitle":"Prov A","score":1,"meta":{"providerId":"pa","providerType":"openai"}},{"uri":"alma://model/pa/org/m","kind":"model","id":"pa:org/m","title":"org/m","subtitle":"Prov A","score":1,"meta":{"providerId":"pa","providerType":"openai"}},{"uri":"alma://provider/pa","kind":"provider","id":"pa","title":"Prov A","subtitle":"openai","score":1},{"uri":"alma://provider/pb","kind":"provider","id":"pb","title":"Prov B","subtitle":"anthropic (disabled)","score":0.6}]}`},
		{"/api/refs/search?kinds=date&timeZone=UTC&q=明天", `{"query":"明天","results":[{"uri":"alma://date/2026-11-13..2026-11-14~UTC","kind":"date","id":"2026-11-13..2026-11-14~UTC","title":"明天 · 2026-11-13 → 2026-11-14 (exclusive)","subtitle":"UTC","score":100,"meta":{"startDate":"2026-11-13","endDate":"2026-11-14","timeZone":"UTC","startAt":"2026-11-13T00:00:00.000Z","endAt":"2026-11-14T00:00:00.000Z"}}]}`},
		{"/api/refs/search?kinds=message,artifact,tool,file", `{"query":"","results":[]}`},
		{"/api/refs/search?kinds=bogus", ``}, // every kind unknown → all kinds, which need Node here
	} {
		code, body, err := get(c.path)
		if c.want == "" {
			if !errors.Is(err, httpx.ErrDefer) {
				t.Errorf("%s: %d %s, %v; want a defer", c.path, code, body, err)
			}
			continue
		}
		if err != nil || code != 200 || body != c.want {
			t.Errorf("%s:\n got %d %s %v\nwant %s", c.path, code, body, err, c.want)
		}
	}
}

func TestSearchDefers(t *testing.T) {
	s, get := searchService(t)
	for _, p := range []string{
		"/api/refs/search?q=zzz-no-match&kinds=thread", // the FTS top-up: no messages_fts here
		"/api/refs/search?kinds=message&threadId=t1",   // no chat_messages table
		"/api/refs/search?kinds=skill",                 // no SearchRuntime
		"/api/refs/search?kinds=agent",                 // no Agents
		"/api/refs/search?kinds=date",                  // Intl's default zone comes from Node
		"/api/refs/search?kinds=prompt&limit=1.5",
		"/api/refs/search?kinds=mission", // no agent_missions table
	} {
		if _, body, err := get(p); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s = %s, %v; want a defer", p, body, err)
		}
	}
	s.SearchRuntime = func(_ context.Context, want []string) (*jsonx.Object, error) {
		if strings.Join(want, ",") != "skills,mcp,memory" {
			t.Errorf("want = %v", want)
		}
		rt, _ := jsonx.Parse([]byte(`{"skills":[{"name":"web","description":"Browse the web","source":"bundled"}],"mcp":[{"id":"m1","name":"Files","status":"connected","enabled":false,"description":null,"tools":[{"name":"read","description":"Read a file"}]}],"memory":false}`))
		return rt.(*jsonx.Object), nil
	}
	code, body, err := get("/api/refs/search?kinds=skill,mcp,memory&q=read")
	want := `{"query":"read","results":[{"uri":"alma://mcp/m1/read","kind":"mcp","id":"m1/read","title":"read","subtitle":"tool on Files","score":100}]}`
	if err != nil || code != 200 || body != want {
		t.Errorf("runtime kinds:\n got %d %s %v\nwant %s", code, body, err, want)
	}
	s.DB = func() *sql.DB { return nil }
	if _, _, err := get("/api/refs/search?kinds=module"); !errors.Is(err, httpx.ErrDefer) {
		t.Errorf("no database: %v; want a defer", err)
	}
}

func TestModuleCatalog(t *testing.T) {
	if len(moduleCatalog) == 0 {
		t.Fatal("modules.json is empty")
	}
	for _, m := range moduleCatalog {
		if m.ID == "" || m.Title == "" || m.Subtitle == "" {
			t.Errorf("module %+v lacks a field", m)
		}
	}
}

func TestSearchMessageExcerpt(t *testing.T) {
	for _, c := range []struct {
		msg  string
		want string
		ok   bool
	}{
		{`null`, "", true},
		{`{"role":"user"}`, "", true},
		{`{"parts":"x"}`, "", true},
		{`{"parts":[]}`, "", true},
		{`{"parts":[{"type":"reasoning","text":"hm"},{"type":"text","text":"  "}]}`, "", true},
		{`{"parts":[{"type":"text","text":"a"},{"type":"text","text":"  see @[Notes](alma://thread/x)\n  b  "},{"type":"text","text":" "}]}`, "see @Notes b", true},
		{`{"parts":[{"type":"tool-x","input":{}},{"type":"text","text":"reply"}]}`, "reply", true},
		{`{"parts":[{"type":"text","text":"0123456789"}]}`, "012345…", true},
		{`{"parts":[{"type":"tool-x","input":{}}]}`, "", false},
		{`{"parts":[{"type":"file","url":"u"}]}`, "", false},
		{`{"parts":[{"type":"text","text":5}]}`, "", false},
		{`{"parts":[{"type":7}]}`, "", false},
	} {
		v, err := jsonx.Parse([]byte(c.msg))
		if err != nil {
			t.Fatal(err)
		}
		max := 80
		if strings.Contains(c.msg, "0123456789") {
			max = 7
		}
		got, ok := messageExcerpt(v, max)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: %q %v, want %q %v", c.msg, got, ok, c.want, c.ok)
		}
	}
}
