package threadshttp

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func msgSearchDB(t *testing.T) (*sql.DB, func(id, threadID, role, text, stamp, md string)) {
	t.Helper()
	db, _, _ := setup(t)
	exec(t, db, `CREATE VIRTUAL TABLE messages_fts USING fts5(message_id UNINDEXED, thread_id UNINDEXED, content)`)
	add := func(id, threadID, role, text, stamp, md string) {
		t.Helper()
		msg := string(jsonx.Marshal(map[string]any{"id": "ui-" + id, "role": role, "parts": []any{map[string]any{"type": "text", "text": text}}}))
		if md == "" {
			md = "{}"
		}
		exec(t, db, `INSERT INTO chat_messages (id, thread_id, message, metadata, timestamp, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, threadID, msg, md, stamp, stamp, stamp)
		exec(t, db, `INSERT INTO messages_fts (message_id, thread_id, content) VALUES (?, ?, ?)`, id, threadID, text)
	}
	return db, add
}

func numbered(p string, i int) string { return p + strconv.Itoa(i) }

func hitIDs(r *MessageSearchResult) string {
	var ids []string
	for _, h := range r.Results {
		ids = append(ids, h.MessageID)
	}
	return strings.Join(ids, ",")
}

func TestSearchMessagesSortAndRange(t *testing.T) {
	db, add := msgSearchDB(t)
	thread(t, db, "t1", "Relay deploy", "{}")
	thread(t, db, "t2", "Groceries", "{}")
	add("a", "t1", "user", "we agreed the deploy key rotates every month, deploy key owner is Ann", "2026-12-01T10:00:00.000Z", "")
	add("b", "t1", "assistant", "noted: "+strings.Repeat("filler words here ", 40)+"deploy key", "2026-12-10T10:00:00.000Z", "")
	add("c", "t2", "user", "buy milk", "2026-12-11T10:00:00.000Z", "")
	add("d", "t2", "user", "the deploy key? ask Ann", "2026-12-05T10:00:00.000Z", "")
	for i := 0; i < 12; i++ { // a corpus big enough for bm25's idf
		add(numbered("f", i), "t2", "user", "nothing to see here", "2026-11-01T10:00:00.000Z", "")
	}
	ctx := context.Background()

	rel, err := SearchMessages(ctx, db, "deploy key", MessageSearchOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if rel.Sort != "relevance" || rel.Matched != "all" || hitIDs(rel) != "ui-a,ui-d,ui-b" {
		t.Fatalf("relevance: %s %s %s", rel.Sort, rel.Matched, hitIDs(rel))
	}
	if !(rel.Results[0].Score > rel.Results[2].Score && rel.Results[2].Score > 0) {
		t.Fatalf("scores %v", rel.Results)
	}
	h := rel.Results[0]
	if h.ThreadID != "t1" || h.ThreadTitle != "Relay deploy" || h.Role != "user" || h.Author != "user" || h.Timestamp != "2026-12-01T10:00:00.000Z" || !strings.Contains(h.Snippet, "deploy key") {
		t.Fatalf("hit %+v", h)
	}
	if b := rel.Results[2]; !strings.HasPrefix(b.Snippet, "…") || !strings.Contains(b.Snippet, "deploy key") {
		t.Fatalf("snippet around the hit: %q", b.Snippet)
	}

	byTime, _ := SearchMessages(ctx, db, "deploy key", MessageSearchOpts{Sort: "time"})
	if hitIDs(byTime) != "ui-b,ui-d,ui-a" {
		t.Fatalf("time: %s", hitIDs(byTime))
	}
	ranged, _ := SearchMessages(ctx, db, "deploy key", MessageSearchOpts{Sort: "time", Since: "2026-12-02T00:00:00.000Z", Until: "2026-12-10T00:00:00.000Z"})
	if hitIDs(ranged) != "ui-d" {
		t.Fatalf("range: %s", hitIDs(ranged))
	}
	limited, _ := SearchMessages(ctx, db, "deploy key", MessageSearchOpts{Limit: 1})
	if hitIDs(limited) != "ui-a" {
		t.Fatalf("limit: %s", hitIDs(limited))
	}
	roles, _ := SearchMessages(ctx, db, "deploy key", MessageSearchOpts{Role: "assistant"})
	if hitIDs(roles) != "ui-b" {
		t.Fatalf("role: %s", hitIDs(roles))
	}
	one, _ := SearchMessages(ctx, db, "deploy key", MessageSearchOpts{ThreadID: "t2"})
	if hitIDs(one) != "ui-d" {
		t.Fatalf("thread: %s", hitIDs(one))
	}
	exec(t, db, `INSERT INTO workspaces (id, name) VALUES ('w1', 'Ops')`)
	exec(t, db, `UPDATE chat_threads SET workspace_id = 'w1' WHERE id = 't1'`)
	ws, _ := SearchMessages(ctx, db, "deploy key", MessageSearchOpts{WorkspaceID: "w1"})
	if hitIDs(ws) != "ui-a,ui-b" || ws.Results[0].WorkspaceName != "Ops" {
		t.Fatalf("project: %s %+v", hitIDs(ws), ws.Results)
	}

	// No message has every word: any of them, said so.
	anyw, _ := SearchMessages(ctx, db, "milk rotates", MessageSearchOpts{})
	if anyw.Matched != "any" || len(anyw.Results) != 2 {
		t.Fatalf("any: %s %s", anyw.Matched, hitIDs(anyw))
	}
	none, _ := SearchMessages(ctx, db, "zebra", MessageSearchOpts{})
	if none.Matched != "none" || len(none.Results) != 0 || none.Results == nil {
		t.Fatalf("none: %+v", none)
	}
	if _, err := SearchMessages(ctx, db, "x", MessageSearchOpts{Sort: "loud"}); err == nil {
		t.Fatal("bad sort accepted")
	}
}

// TestSearchMessagesSkips: what is not part of the chat is not found —
// incognito threads, recovery injections, room passes, hidden duplicates.
func TestSearchMessagesSkips(t *testing.T) {
	db, add := msgSearchDB(t)
	thread(t, db, "t1", "Room", "{}")
	thread(t, db, "t2", "Secret", "{}")
	exec(t, db, `UPDATE chat_threads SET is_incognito = 1 WHERE id = 't2'`)
	add("keep", "t1", "assistant", "the budget is 40 dollars", ts, `{"botAuthor":{"slug":"fin","name":"Finn"}}`)
	add("dup", "t1", "assistant", "the budget is 40 dollars", ts, `{"personalDuplicateOf":"keep"}`)
	add("sys", "t1", "assistant", "budget room notice", ts, `{"source":"room-system"}`)
	add("pass", "t1", "assistant", "(no output)", ts, "")
	add("hidden", "t2", "user", "my budget secret", ts, "")
	exec(t, db, `INSERT INTO messages_fts (message_id, thread_id, content) VALUES ('pass', 't1', 'budget')`)
	r, err := SearchMessages(context.Background(), db, "budget", MessageSearchOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if hitIDs(r) != "ui-keep,ui-sys" && hitIDs(r) != "ui-sys,ui-keep" {
		t.Fatalf("got %s", hitIDs(r))
	}
	for _, h := range r.Results {
		want := map[string]string{"ui-keep": "Finn (@fin)", "ui-sys": "System"}[h.MessageID]
		if h.Author != want {
			t.Fatalf("%s author %q", h.MessageID, h.Author)
		}
	}
}

// TestSearchMessagesBot: --bot is the bot's own chats: its DM, its
// routine/background runs, its rooms and the chats branched from them — not
// the rest.
func TestSearchMessagesBot(t *testing.T) {
	db, add := msgSearchDB(t)
	exec(t, db, `CREATE TABLE bots (id TEXT PRIMARY KEY, slug TEXT NOT NULL UNIQUE, dm_thread_id TEXT)`)
	exec(t, db, `CREATE TABLE bot_room_members (room_thread_id TEXT NOT NULL, bot_id TEXT NOT NULL)`)
	exec(t, db, `INSERT INTO bots (id, slug, dm_thread_id) VALUES ('b1', 'scout', 'dm'), ('b2', 'other', 'dm2')`)
	exec(t, db, `INSERT INTO bot_room_members VALUES ('room', 'b1'), ('room2', 'b2')`)
	thread(t, db, "dm", "Scout", "{}")
	thread(t, db, "dm2", "Other", "{}")
	thread(t, db, "room", "Room", "{}")
	thread(t, db, "room2", "Room 2", "{}")
	thread(t, db, "run", "Run", `{"botRoutine":{"botId":"b1"}}`)
	thread(t, db, "branch", "Branch", `{"branchOf":"dm","botChat":{"botId":"b1"}}`)
	thread(t, db, "main", "Main", "{}")
	for _, id := range []string{"dm", "dm2", "room", "room2", "run", "branch", "main"} {
		add(id, id, "user", "the launch plan", ts, "")
	}
	ctx := context.Background()
	for _, who := range []string{"b1", "scout", "@scout"} {
		r, err := SearchMessages(ctx, db, "launch plan", MessageSearchOpts{BotID: who})
		if err != nil {
			t.Fatal(err)
		}
		var threads []string
		for _, h := range r.Results {
			threads = append(threads, h.ThreadID)
		}
		got := strings.Join(threads, ",")
		for _, want := range []string{"dm", "room", "run", "branch"} {
			if !strings.Contains(","+got+",", ","+want+",") {
				t.Fatalf("%s: %s lacks %s", who, got, want)
			}
		}
		if len(threads) != 4 {
			t.Fatalf("%s: %s", who, got)
		}
	}
	if _, err := SearchMessages(ctx, db, "x", MessageSearchOpts{BotID: "nobody"}); err != ErrNoSuchBot {
		t.Fatalf("unknown bot: %v", err)
	}
}

func TestSearchMessagesCJK(t *testing.T) {
	db, _ := msgSearchDB(t)
	thread(t, db, "t1", "Notes", "{}")
	exec(t, db, `INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES ('m1', 't1', ?, ?, ?, ?)`,
		`{"id":"m1","role":"user","parts":[{"type":"text","text":"我们讨论了自然语言处理的分词问题"}]}`, ts, ts, ts)
	exec(t, db, `INSERT INTO messages_fts (message_id, thread_id, content) VALUES ('m1', 't1', '我们 讨论 了 自然语言 处理 的 分词 问题')`)
	r, err := SearchMessages(context.Background(), db, "自然语言处理", MessageSearchOpts{})
	if err != nil || len(r.Results) != 1 || !strings.Contains(r.Results[0].Snippet, "自然语言处理") {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestSearchMessagesRoute(t *testing.T) {
	db, reg, _ := setup(t)
	exec(t, db, `CREATE VIRTUAL TABLE messages_fts USING fts5(message_id UNINDEXED, thread_id UNINDEXED, content)`)
	thread(t, db, "t1", "Alpha", "{}")
	exec(t, db, `INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES ('m1', 't1', ?, ?, ?, ?)`,
		`{"id":"u1","role":"user","parts":[{"type":"text","text":"needle in here"}]}`, "2026-12-02T12:00:00.000Z", ts, ts)
	exec(t, db, `INSERT INTO messages_fts (message_id, thread_id, content) VALUES ('m1', 't1', 'needle in here')`)
	o := routetest.Obj(t, reg, "GET", "/api/search/messages?q=needle&sort=time&since=2026-11-30", "", 200)
	res := o.Val("results").([]any)
	if len(res) != 1 || o.Val("sort") != "time" || o.Val("matched") != "all" {
		t.Fatalf("%s", jsonx.Marshal(o))
	}
	r0 := res[0].(*jsonx.Object)
	if r0.Val("messageId") != "u1" || r0.Val("threadTitle") != "Alpha" || r0.Val("snippet") != "needle in here" {
		t.Fatalf("%s", jsonx.Marshal(r0))
	}
	if o := routetest.Obj(t, reg, "GET", "/api/search/messages?q=needle&until=2026-11-30", "", 200); len(o.Val("results").([]any)) != 0 {
		t.Fatalf("until: %s", jsonx.Marshal(o))
	}
	for target, status := range map[string]int{
		"/api/search/messages?q=%20":             400,
		"/api/search/messages?q=x&sort=loud":     400,
		"/api/search/messages?q=x&since=someday": 400,
		"/api/search/messages?q=x&limit=0":       400,
		"/api/search/messages?q=x&role=tool":     400,
		"/api/search/messages?q=x&botId=nobody":  404,
	} {
		routetest.Obj(t, reg, "GET", target, "", status)
	}
}

func TestParseTimeBound(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*3600)
	now := time.Date(2026, 12, 20, 16, 30, 0, 0, loc)
	for _, c := range []struct {
		in   string
		end  bool
		want string
	}{
		{"7d", false, "2026-12-13T08:30:00.000Z"},
		{"24h", false, "2026-12-19T08:30:00.000Z"},
		{"2w", false, "2026-12-06T08:30:00.000Z"},
		{"today", false, "2026-12-19T16:00:00.000Z"},
		{"today", true, "2026-12-20T16:00:00.000Z"},
		{"yesterday", false, "2026-12-18T16:00:00.000Z"},
		{"2026-12-01", false, "2026-11-30T16:00:00.000Z"},
		{"2026-12-01", true, "2026-12-01T16:00:00.000Z"},
		{"2026-12-01T09:15", false, "2026-12-01T01:15:00.000Z"},
		{"2026-12-01T09:15:00Z", false, "2026-12-01T09:15:00.000Z"},
		{"2026-12-01T09:15:00+08:00", false, "2026-12-01T01:15:00.000Z"},
	} {
		got, err := ParseTimeBound(c.in, now, c.end)
		if err != nil || got != c.want {
			t.Errorf("%s end=%v: %q %v, want %q", c.in, c.end, got, err, c.want)
		}
	}
	if _, err := ParseTimeBound("someday", now, false); err == nil {
		t.Error("someday accepted")
	}
}
