package refs_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/refs"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

// G396: snippets/from-turns builds the excerpt, asks the tool model and
// writes the snippet in Go.
func TestG396FromTurns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat_threads.db")
	if _, err := schema.Migrate(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES ('th', 'T', ?, '2031-03-01T10:00:00.000Z', '2031-03-01T10:00:00.000Z')`,
		`{"activePath":["u1","a1","u2","a2"],"_activePathRebuilt":true,"chronology":{"firstUserMessageAt":"2031-03-01T10:00:00.000Z","lastUserMessageAt":"2031-03-01T10:00:20.000Z","coverage":"active-path"}}`)
	var prev any
	row := func(id, msg, at string) {
		t.Helper()
		exec(`INSERT INTO chat_messages (id, thread_id, parent_id, message, timestamp, metadata, created_at, updated_at) VALUES (?, 'th', ?, ?, ?, '{}', ?, ?)`, id, prev, msg, at, at, at)
		prev = id
	}
	row("u1", `{"id":"u1","role":"user","parts":[{"type":"text","text":"Plan @[Notes](alma://thread/x) now<system-reminder>hidden</system-reminder>"}]}`, "2031-03-01T10:00:00.000Z")
	row("a1", `{"id":"a1","role":"assistant","parts":[{"type":"tool-bash","toolCallId":"c1","input":{"cmd":"ls"},"output":"a\n  b"},{"type":"text","text":"Done."}]}`, "2031-03-01T10:00:10.000Z")
	row("u2", `{"id":"u2","role":"user","parts":[{"type":"text","text":"Second ask"}]}`, "2031-03-01T10:00:20.000Z")
	row("a2", `{"id":"a2","role":"assistant","parts":[{"type":"dynamic-tool","toolName":"web","toolCallId":"c2","input":"q","errorText":"boom"}]}`, "2031-03-01T10:00:30.000Z")

	inGo := true
	var systems, prompts []string
	var effects []string
	s := &refs.Service{DB: func() *sql.DB { return db },
		Small: func(_ context.Context, system, p string) (string, bool, bool) {
			systems = append(systems, system)
			prompts = append(prompts, p)
			if strings.HasPrefix(system, "You name") {
				return "Saved bits\nmore", true, inGo
			}
			return "Short  sum", true, inGo
		},
		Effect: func(_ *string, typ string, _ any) error {
			effects = append(effects, typ)
			return nil
		}}
	g := router.New("")
	s.Register(g)
	post := func(body string) (int, string, error) {
		req := httptest.NewRequest("POST", "/api/refs/snippets/from-turns", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		err := g.Lookup(req).Handler(w, req, []byte(body), false)
		return w.Code, strings.TrimSpace(w.Body.String()), err
	}
	stored := func(id string) (text, title string) {
		t.Helper()
		if err := db.QueryRow(`SELECT text, title FROM reference_snippets WHERE id = ?`, id).Scan(&text, &title); err != nil {
			t.Fatal(err)
		}
		return
	}

	code, got, err := post(`{"threadId":"th","anchorMessageIds":["u2","u1","nope",7],"title":null,"aiSummary":true}`)
	if err != nil || code != 200 {
		t.Fatalf("from-turns: %d %s %v", code, got, err)
	}
	res, _ := jsonx.Parse([]byte(got))
	o, _ := jsonx.AsObject(res)
	id, _ := o.Val("id").(string)
	if !strings.HasPrefix(id, "snip-") || o.Val("uri") != "alma://snippet/"+id || o.Val("title") != "Saved bits" || o.Val("summaryIncluded") != true || jsonx.FormatNumber(o.Val("turnCount").(float64)) != "2" {
		t.Fatalf("result %s", got)
	}
	body := "## 回合 1\n\n### 用户\nPlan @[Notes](alma://thread/x) now\n\n### Alma\nDone.\n\n### 工具调用\n- bash({\"cmd\":\"ls\"}) → a b" +
		"\n\n## 回合 2\n\n### 用户\nSecond ask\n\n### 工具调用\n- web(q) → 错误"
	want := "> **摘要（AI 生成，原文在下方）**: Short sum\n\n" + body + "\n\n---\n来源 Sources（自动反向链接）:\n- 会话 @[T](alma://thread/th)\n" +
		"- @[Plan @Notes now](alma://thread/th/message/u1) — 用户\n" +
		"- @[Done.](alma://thread/th/message/a1) — 助手\n" +
		"- @[bash](alma://tool/th/c1) — 工具调用\n" +
		"- @[Second ask](alma://thread/th/message/u2) — 用户\n" +
		"- @[助手回复](alma://thread/th/message/a2) — 助手\n" +
		"- @[web](alma://tool/th/c2) — 工具调用"
	if text, title := stored(id); text != want || title != "Saved bits" {
		t.Errorf("stored %q %q\nwant %q", text, title, want)
	}
	if len(systems) != 2 || !strings.HasPrefix(systems[1], "Summarize") || !strings.HasPrefix(prompts[0], "## 回合 1 ### 用户 Plan @[Notes]") {
		t.Errorf("model calls %q %q", systems, prompts)
	}
	var links, notes int
	db.QueryRow(`SELECT count(*), sum(to_uri = 'alma://thread/x') FROM reference_links WHERE from_uri = ? AND source = 'body'`, "alma://snippet/"+id).Scan(&links, &notes)
	if links != 8 || notes != 1 {
		t.Errorf("body links %d (notes %d)", links, notes)
	}
	var msgID, slot string
	db.QueryRow(`SELECT message_id, slot_id FROM reference_snippets WHERE id = ?`, id).Scan(&msgID, &slot)
	if msgID != "u1" || slot != "u1" || len(effects) != 1 || effects[0] != "reference_snippet_created" {
		t.Errorf("row %s %s effects %v", msgID, slot, effects)
	}

	// An explicit title, no summary: no model call.
	systems = nil
	if code, got, _ := post(`{"threadId":"th","anchorMessageIds":["u2"],"title":"  Mine  "}`); code != 200 || !strings.Contains(got, `"title":"Mine","summaryIncluded":false,"turnCount":1}`) || len(systems) != 0 {
		t.Errorf("titled: %d %s %v", code, got, systems)
	}
	// aiTitle false: the first user line.
	if _, got, _ := post(`{"threadId":"th","anchorMessageIds":["u1"],"aiTitle":false}`); !strings.Contains(got, `"title":"Plan @Notes now"`) || len(systems) != 0 {
		t.Errorf("derived: %s", got)
	}
	// Errors Node throws.
	for body, msg := range map[string]string{
		`{"threadId":"th","anchorMessageIds":["a1"]}`:   `{"error":"No matching turns — pass the ids of user messages on the active path"}`,
		`{"threadId":"gone","anchorMessageIds":["u1"]}`: `{"error":"Thread not found"}`,
		`{"threadId":"th","anchorMessageIds":[]}`:       `{"error":"threadId and anchorMessageIds are required"}`,
	} {
		if code, got, err := post(body); code != 400 || got != msg || err != nil {
			t.Errorf("%s: %d %s %v", body, code, got, err)
		}
	}
	// A model call Go does not make: Node's, nothing written.
	var before int
	db.QueryRow(`SELECT count(*) FROM reference_snippets`).Scan(&before)
	inGo = false
	effects = nil
	if _, _, err := post(`{"threadId":"th","anchorMessageIds":["u1"]}`); httpx.DeferWhy(err) != "snippet model" {
		t.Errorf("model defer: %v", err)
	}
	// No tool model hook, and a title to generate: Node's.
	s.Small = nil
	if _, _, err := post(`{"threadId":"th","anchorMessageIds":["u1"]}`); !errors.Is(err, httpx.ErrDefer) {
		t.Errorf("no Small: %v", err)
	}
	t.Setenv("ALMA_NODE_REFS_FROM_TURNS", "1")
	if _, _, err := post(`{"threadId":"th","anchorMessageIds":["u1"],"title":"x"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Errorf("kill switch: %v", err)
	}
	var after int
	db.QueryRow(`SELECT count(*) FROM reference_snippets`).Scan(&after)
	if after != before || len(effects) != 0 {
		t.Errorf("deferred requests wrote: %d -> %d, %v", before, after, effects)
	}
}
