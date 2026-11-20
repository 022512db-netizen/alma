package threadshttp

import (
	"math"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/tokenizer"
)

func TestJSParseInt(t *testing.T) {
	for in, want := range map[string]float64{"12": 12, " 7x": 7, "-3": -3, "+4.9": 4, " 5": 5, "1e3": 1} {
		if got := jsParseInt(in); got != want {
			t.Errorf("%q: %v", in, got)
		}
	}
	for _, in := range []string{"", "x", "-", " "} {
		if !math.IsNaN(jsParseInt(in)) {
			t.Errorf("%q not NaN", in)
		}
	}
}

func TestHitSnippet(t *testing.T) {
	long := strings.Repeat("a", 100) + " Needle " + strings.Repeat("b", 200)
	got, ok := hitSnippet(long, "needle")
	want := "…" + strings.Repeat("a", 59) + " Needle " + strings.Repeat("b", 133) + "…"
	if !ok || got != want {
		t.Fatalf("got %q", got)
	}
	// The whole query misses; its second word hits.
	if got, _ := hitSnippet("x  \n y   zed", "nope zed"); got != "x y zed" {
		t.Fatalf("word hit %q", got)
	}
	// No hit: the first 200 UTF-16 units (an emoji counts two).
	got, _ = hitSnippet(strings.Repeat("😀", 101), "q")
	if got != strings.Repeat("😀", 100)+"…" {
		t.Fatalf("no hit %q", got)
	}
	// A cut through a pair leaves U+FFFD (Node's well-formed res.json).
	got, _ = hitSnippet("a"+strings.Repeat("😀", 100), "q")
	if got != "a"+strings.Repeat("😀", 99)+"�…" {
		t.Fatalf("split pair %q", got)
	}
	if _, ok := hitSnippet("İstanbul", "x"); ok {
		t.Fatal("İ not deferred")
	}
}

func TestSearchThreads(t *testing.T) {
	db, reg, _ := setup(t)
	exec(t, db, `CREATE VIRTUAL TABLE messages_fts USING fts5(message_id UNINDEXED, thread_id UNINDEXED, content)`)
	exec(t, db, `INSERT INTO workspaces (id, name) VALUES ('w1', 'Proj')`)
	thread(t, db, "t1", "Alpha", "{}")
	thread(t, db, "t2", "About the NEEDLE", "{}")
	thread(t, db, "t3", "Empty needle", "{}")
	exec(t, db, `UPDATE chat_threads SET workspace_id = 'w1', updated_at = '2026-02-01T00:00:00.000Z' WHERE id = 't1'`)
	for i := 0; i < 10; i++ {
		id := "t1--m" + string(rune('0'+i))
		msg := `{"id":"m` + string(rune('0'+i)) + `","role":"user","parts":[{"type":"text","text":"filler ` + string(rune('0'+i)) + `"}]}`
		if i == 5 {
			msg = `{"id":"ui5","role":"assistant","parts":[{"type":"reasoning","text":"x"},{"type":"text","text":"the needle is here"}]}`
		}
		exec(t, db, `INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES (?, 't1', ?, ?, ?, ?)`,
			id, msg, "2026-01-01T00:00:0"+string(rune('0'+i))+".000Z", ts, ts)
	}
	exec(t, db, `INSERT INTO messages_fts (message_id, thread_id, content) VALUES ('t1--m5', 't1', 'the needle is here')`)
	for i := 0; i < 4; i++ {
		exec(t, db, `INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES (?, 't2', '{"role":"user"}', ?, ?, ?)`,
			"t2-"+string(rune('a'+i)), "2026-01-01T00:00:0"+string(rune('0'+i))+".000Z", ts, ts)
	}

	ids := func(v any) []string {
		var out []string
		for _, x := range v.([]any) {
			out = append(out, x.(*jsonx.Object).Val("id").(string))
		}
		return out
	}
	got := routetest.Want(t, reg, "GET", "/api/search/threads?q=+needle+&hits=9", "", 200)
	if s := strings.Join(ids(got), ","); s != "t1,t2" {
		t.Fatalf("order %s", s)
	}
	r1 := got.([]any)[0].(*jsonx.Object)
	if r1.Val("workspaceName") != "Proj" || r1.Val("matchCount") != 1.0 || r1.Val("isGenerating") != false {
		t.Fatalf("t1 %s", jsonx.Marshal(r1))
	}
	var msgIDs []string
	for _, m := range r1.Val("messages").([]any) {
		msgIDs = append(msgIDs, m.(*jsonx.Object).Val("id").(string))
	}
	if s := strings.Join(msgIDs, ","); s != "t1--m2,t1--m3,t1--m4,t1--m5,t1--m6,t1--m7,t1--m8" {
		t.Fatalf("context %s", s)
	}
	if h := string(jsonx.Marshal(r1.Val("hits"))); h != `[{"messageId":"ui5","role":"assistant","snippet":"the needle is here"}]` {
		t.Fatalf("hits %s", h)
	}
	keys := strings.Join(r1.Keys(), ",")
	if keys != "id,title,workspaceId,workspaceName,model,isGenerating,createdAt,updatedAt,matchCount,messages,hits" {
		t.Fatalf("keys %s", keys)
	}
	r2 := got.([]any)[1].(*jsonx.Object)
	if len(r2.Val("messages").([]any)) != 3 || r2.Val("workspaceName") != nil {
		t.Fatalf("t2 %s", jsonx.Marshal(r2))
	}
	if s := strings.Join(ids(routetest.Want(t, reg, "GET", "/api/search/threads?q=needle&metadataOnly=1", "", 200)), ","); s != "t1,t2,t3" {
		t.Fatalf("metadataOnly %s", s)
	}
	if s := strings.Join(ids(routetest.Want(t, reg, "GET", "/api/search/threads?q=needle&workspaceId=w1", "", 200)), ","); s != "t1" {
		t.Fatalf("scoped %s", s)
	}
	if s := strings.Join(ids(routetest.Want(t, reg, "GET", "/api/search/threads?q=needle&limit=1x", "", 200)), ","); s != "t1" {
		t.Fatalf("limit %s", s)
	}
	if o := routetest.Obj(t, reg, "GET", "/api/search/threads?q=%20", "", 400); string(jsonx.Marshal(o)) != `{"error":"Query parameter \"q\" is required"}` {
		t.Fatalf("400 %s", jsonx.Marshal(o))
	}
	if r := routetest.Want(t, reg, "GET", "/api/search/threads?q=needle", "", 200); r.([]any)[0].(*jsonx.Object).Has("hits") {
		t.Fatal("hits without hits=")
	}
	isDefer(t, reg, "GET", "/api/search/threads?q=a&q=b", "")
	isDefer(t, reg, "GET", "/api/search/threads?q=%C4%B0", "")
}

// TestSearchCJK: a CJK query is segmented as tokenizeForSearch does (jieba
// words joined by spaces, each a quoted FTS term), so 自然语言处理 finds a row
// indexed as 自然语言 处理; the kill switches send it to Node.
func TestSearchCJK(t *testing.T) {
	db, reg, _ := setup(t)
	exec(t, db, `CREATE VIRTUAL TABLE messages_fts USING fts5(message_id UNINDEXED, thread_id UNINDEXED, content)`)
	thread(t, db, "t1", "Notes", "{}")
	exec(t, db, `INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES ('t1--m1', 't1', ?, ?, ?, ?)`,
		`{"id":"m1","role":"user","parts":[{"type":"text","text":"我们讨论了自然语言处理的分词问题"}]}`, ts, ts, ts)
	exec(t, db, `INSERT INTO messages_fts (message_id, thread_id, content) VALUES ('t1--m1', 't1', '我们 讨论 了 自然语言 处理 的 分词 问题')`)
	got := routetest.Want(t, reg, "GET", "/api/search/threads?q=%E8%87%AA%E7%84%B6%E8%AF%AD%E8%A8%80%E5%A4%84%E7%90%86&hits=1", "", 200).([]any)
	if len(got) != 1 {
		t.Fatalf("自然语言处理: %d results", len(got))
	}
	o := got[0].(*jsonx.Object)
	if o.Val("id") != "t1" || o.Val("matchCount") != float64(1) {
		t.Fatalf("自然语言处理: %s", jsonx.Marshal(o))
	}
	// 今天天气 is one jieba word, absent from the index.
	if r := routetest.Want(t, reg, "GET", "/api/search/threads?q=%E4%BB%8A%E5%A4%A9%E5%A4%A9%E6%B0%94", "", 200).([]any); len(r) != 0 {
		t.Fatalf("今天天气: %d results", len(r))
	}
	t.Setenv(SearchCJKEnv, "1")
	isDefer(t, reg, "GET", "/api/search/threads?q=%E4%BB%8A%E5%A4%A9", "")
	t.Setenv(SearchCJKEnv, "")
	t.Setenv(tokenizer.JiebaEnv, "1")
	isDefer(t, reg, "GET", "/api/search/threads?q=%E4%BB%8A%E5%A4%A9", "")
}
