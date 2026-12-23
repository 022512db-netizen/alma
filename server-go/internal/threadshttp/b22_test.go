package threadshttp

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// fakeNode records the threads-rt ops and answers each with reply(op).
type fakeNode struct {
	mu    sync.Mutex
	ops   []string
	reply func(op *jsonx.Object) (*jsonx.Object, error)
}

func (f *fakeNode) call(_ context.Context, body *jsonx.Object) (*jsonx.Object, error) {
	f.mu.Lock()
	f.ops = append(f.ops, string(jsonx.Marshal(body)))
	f.mu.Unlock()
	if f.reply == nil {
		o := jsonx.NewObject()
		o.Set("ok", true)
		return o, nil
	}
	return f.reply(body)
}

func setupB22(t *testing.T, node *fakeNode) (*sql.DB, *router.Registry, *[]sent) {
	t.Helper()
	db := routetest.DB(t, schema)
	var log []sent
	reg := router.New("")
	svc := &Service{DB: func() *sql.DB { return db }, ThreadSync: func(_ context.Context, typ string, data any) error {
		log = append(log, sent{typ, string(jsonx.Marshal(data))})
		return nil
	}}
	if node != nil {
		svc.Node = node.call
	}
	Register(reg, svc)
	return db, reg, &log
}

// row inserts one chat_messages row with a parent and a message body.
func row(t *testing.T, db *sql.DB, id, threadID, parent, created, msg string) {
	t.Helper()
	var p any
	if parent != "" {
		p = parent
	}
	exec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, message, timestamp, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, threadID, p, id, msg, created, created, created)
}

const (
	userHello = `{"id":"u","role":"user","parts":[{"type":"text","text":"hello world"}]}`
	asstMsg   = `{"id":"a","role":"assistant","parts":[{"type":"reasoning","text":"hm","state":"streaming"},{"type":"text","text":"hi"}]}`
	t0        = "2026-01-01T00:00:00.000Z"
	t1        = "2026-01-01T00:00:01.000Z"
	t2        = "2026-01-01T00:00:02.000Z"
	chron0    = `{"firstUserMessageAt":"2026-01-01T00:00:00.000Z","lastUserMessageAt":"2026-01-01T00:00:00.000Z","coverage":"active-path"}`
)

// settled is a thread getThreadWithMessages reads without writing.
func settled(t *testing.T, db *sql.DB) {
	t.Helper()
	thread(t, db, "t", "T", `{"activePath":["u","a"],"_activePathRebuilt":true,"chronology":`+chron0+`}`)
	row(t, db, "u", "t", "", t0, userHello)
	row(t, db, "a", "t", "u", t1, asstMsg)
}

func TestB22GetThread(t *testing.T) {
	db, reg, log := setupB22(t, nil)
	settled(t, db)
	got := routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	if strings.Join(got.Keys(), ",") != threadKeys+",messages" {
		t.Fatalf("keys = %v", got.Keys())
	}
	msgs := got.Val("messages").([]any)
	if len(msgs) != 2 {
		t.Fatalf("messages = %d", len(msgs))
	}
	if m := js(msgs[1].(*jsonx.Object).Val("metadata")); m != `{"slotId":"a","depth":0,"versionIndex":0,"versionCount":1}` {
		t.Fatalf("metadata = %s", m)
	}
	routetest.Obj(t, reg, "GET", "/api/threads/none", "", 404)
	if len(*log) != 0 {
		t.Fatalf("a read broadcast: %v", *log)
	}

	// Every case where Node's read would write (or throw) is Node's.
	for name, mutate := range map[string]string{
		"generating":        `UPDATE chat_threads SET is_generating = 1`,
		"audit extends":     `INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, message, timestamp, created_at, updated_at) VALUES ('f', 't', 'a', 'f', '{"role":"user","parts":[]}', '` + t2 + `', '` + t2 + `', '` + t2 + `')`,
		"orphan":            `INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, message, timestamp, created_at, updated_at) VALUES ('o', 't', 'nope', 'o', '{"role":"user"}', '` + t2 + `', '` + t2 + `', '` + t2 + `')`,
		"image part":        `UPDATE chat_messages SET message = '{"role":"user","parts":[{"type":"file","mediaType":"image/png","url":"data:x"}]}' WHERE id = 'u'`,
		"loose created_at":  `UPDATE chat_messages SET created_at = 'yesterday' WHERE id = 'a'`,
		"lone surrogate":    `UPDATE chat_messages SET message = '{"role":"assistant","parts":[{"type":"text","text":"\ud800"}]}' WHERE id = 'a'`,
		"metadata not obj":  `UPDATE chat_threads SET metadata = '[]'`,
		"stale artifact ws": `UPDATE chat_threads SET enable_artifacts = 1, artifact_workspace_id = NULL`,
	} {
		t.Run(name, func(t *testing.T) {
			db, reg, _ := setupB22(t, nil)
			settled(t, db)
			if name == "lone surrogate" {
				t.Setenv("ALMA_NODE_GET_LONE_SURROGATE", "1") // G262 reads it in Go
			}
			if name == "stale artifact ws" {
				exec(t, db, `PRAGMA foreign_keys = OFF`)
				exec(t, db, `UPDATE chat_threads SET enable_artifacts = 1, artifact_workspace_id = 'gone'`)
			} else {
				exec(t, db, mutate)
			}
			isDefer(t, reg, "GET", "/api/threads/t", "")
		})
	}
}

func TestB22AuditPicksLatestSibling(t *testing.T) {
	// u has two answers in different slots; the path holds the older one:
	// the walk follows the path, so nothing is extended.
	all := []lightRow{
		{id: "u", createdAt: t0},
		{id: "a1", parent: "u", hasParent: true, createdAt: t1},
		{id: "a2", parent: "u", hasParent: true, createdAt: t2},
	}
	if ext, err := auditExtends(all, []string{"u", "a1"}); err != nil || ext {
		t.Fatalf("on-path = %v %v", ext, err)
	}
	// Path [u]: the walk adds the latest answer, a strict extension.
	if ext, err := auditExtends(all, []string{"u"}); err != nil || !ext {
		t.Fatalf("prefix = %v %v", ext, err)
	}
	// Two roots: the tree is not trusted, nothing to extend.
	two := append(all, lightRow{id: "r2", createdAt: t2})
	if ext, _ := auditExtends(two, []string{"u"}); ext {
		t.Fatal("two roots extended")
	}
}

func TestB22BranchKeyOrder(t *testing.T) {
	cases := []struct {
		name, first, order string
	}{
		{"user first", "user", "branchOf,chronology,activePath,_activePathRebuilt"},
		{"assistant first", "assistant", "branchOf,activePath,chronology,_activePathRebuilt"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			node := &fakeNode{}
			db, reg, log := setupB22(t, node)
			thread(t, db, "t", "T", `{"activePath":["x","u"],"_activePathRebuilt":true,"chronology":`+chron0+`}`)
			first := `{"id":"x","role":"` + c.first + `","parts":[{"type":"text","text":"zero"}]}`
			var chron string
			row(t, db, "x", "t", "", t0, first)
			row(t, db, "u", "t", "x", t1, userHello)
			if c.first == "user" {
				chron = `{"firstUserMessageAt":"2026-01-01T00:00:00.000Z","lastUserMessageAt":"2026-01-01T00:00:01.000Z","coverage":"active-path"}`
			} else {
				chron = `{"firstUserMessageAt":"2026-01-01T00:00:01.000Z","lastUserMessageAt":"2026-01-01T00:00:01.000Z","coverage":"active-path"}`
			}
			exec(t, db, `UPDATE chat_threads SET metadata = ? WHERE id = 't'`, `{"activePath":["x","u"],"_activePathRebuilt":true,"chronology":`+chron+`}`)
			b := routetest.Obj(t, reg, "POST", "/api/threads/t/branch", `{"targetMessageId":"u"}`, 201)
			meta := b.Val("metadata").(*jsonx.Object)
			if got := strings.Join(meta.Keys(), ","); got != c.order {
				t.Fatalf("metadata keys = %s, want %s", got, c.order)
			}
			if len(*log) != 1 || (*log)[0].typ != "thread_created" {
				t.Fatalf("log = %v", *log)
			}
			if len(node.ops) != 1 || !strings.HasPrefix(node.ops[0], `{"op":"index-messages","messageIds":[`) {
				t.Fatalf("node ops = %v", node.ops)
			}
		})
	}
}

func TestB22Branch(t *testing.T) {
	node := &fakeNode{}
	db, reg, log := setupB22(t, node)
	settled(t, db)

	// The branch is one transaction: another connection sees no part of it
	// until the commit (rule 9).
	var midThreads, midRows int
	branchTxHook = func() {
		db.QueryRow(`SELECT count(*) FROM chat_threads`).Scan(&midThreads)
		db.QueryRow(`SELECT count(*) FROM chat_messages`).Scan(&midRows)
	}
	defer func() { branchTxHook = nil }()

	b := routetest.Obj(t, reg, "POST", "/api/threads/t/branch", `{"targetMessageId":"a"}`, 201)
	if midThreads != 1 || midRows != 2 {
		t.Fatalf("mid-tx another connection saw %d threads, %d rows", midThreads, midRows)
	}
	if b.Val("title") != "Branch of T - hi" {
		t.Fatalf("title = %v", b.Val("title"))
	}
	msgs := b.Val("messages").([]any)
	if len(msgs) != 2 {
		t.Fatalf("copies = %d", len(msgs))
	}
	parts := msgs[1].(*jsonx.Object).Val("message").(*jsonx.Object).Val("parts").([]any)
	if js(parts[0]) != `{"type":"reasoning","text":"hm","state":"done"}` {
		t.Fatalf("reasoning = %s", js(parts[0]))
	}
	id := b.Val("id").(string)
	if m1 := msgs[1].(*jsonx.Object); m1.Val("parentId") != msgs[0].(*jsonx.Object).Val("id") || !strings.HasPrefix(m1.Val("id").(string), id+"--") {
		t.Fatalf("copy = %s", js(m1))
	}
	if len(*log) != 1 || (*log)[0].typ != "thread_created" || (*log)[0].data != js(b) {
		t.Fatalf("log = %v", *log)
	}

	// The branch reads back (GET) the same object it was answered with.
	if again := routetest.Obj(t, reg, "GET", "/api/threads/"+id, "", 200); js(again) != js(b) {
		t.Fatalf("GET after branch:\n%s\n%s", js(again), js(b))
	}

	routetest.Obj(t, reg, "POST", "/api/threads/t/branch", `{}`, 400)
	routetest.Obj(t, reg, "POST", "/api/threads/none/branch", `{"targetMessageId":"a"}`, 404)
	routetest.Obj(t, reg, "POST", "/api/threads/t/branch", `{"targetMessageId":"zz"}`, 404)
	isDefer(t, reg, "POST", "/api/threads/t/branch", `{"targetMessageId":5}`)
	// A title that cuts a surrogate pair at 30 UTF-16 units is Node's.
	exec(t, db, `UPDATE chat_messages SET message = ? WHERE id = 'a'`, `{"role":"assistant","parts":[{"type":"text","text":"`+strings.Repeat("a", 29)+`😀"}]}`)
	isDefer(t, reg, "POST", "/api/threads/t/branch", `{"targetMessageId":"a"}`)
}

// A branch asks as its source asked: the same reasoning level, Fast mode
// and skills, and each copy keeps the turn context its source was sent
// with, so the provider's prompt cache carries over (Discord: Kayphoon).
func TestB22BranchKeepsTheSourcesTurns(t *testing.T) {
	db, reg, _ := setupB22(t, &fakeNode{})
	settled(t, db)
	exec(t, db, `CREATE TABLE turn_contexts (message_id TEXT PRIMARY KEY, thread_id TEXT NOT NULL, memory TEXT NOT NULL, dynamic TEXT NOT NULL, created_at TEXT NOT NULL)`)
	exec(t, db, `INSERT INTO turn_contexts VALUES ('u', 't', 'mem', '[Context: then]', 'x')`)
	exec(t, db, `UPDATE chat_threads SET reasoning_effort = 'high', fast_mode = 1, skill_ids = '["s1"]' WHERE id = 't'`)

	b := routetest.Obj(t, reg, "POST", "/api/threads/t/branch", `{"targetMessageId":"a"}`, 201)
	id := b.Val("id").(string)
	var effort, skills string
	var fast int
	db.QueryRow(`SELECT reasoning_effort, fast_mode, skill_ids FROM chat_threads WHERE id = ?`, id).Scan(&effort, &fast, &skills) //nolint:errcheck
	if effort != "high" || fast != 1 || skills != `["s1"]` {
		t.Fatalf("branch settings = %q %d %q", effort, fast, skills)
	}
	userCopy := b.Val("messages").([]any)[0].(*jsonx.Object).Val("message").(*jsonx.Object).Val("id")
	var mem, dyn string
	if err := db.QueryRow(`SELECT memory, dynamic FROM turn_contexts WHERE thread_id = ? AND message_id = ?`, id, userCopy).Scan(&mem, &dyn); err != nil || mem != "mem" || dyn != "[Context: then]" {
		t.Fatalf("copied context = %q %q (%v)", mem, dyn, err)
	}
	var n int
	db.QueryRow(`SELECT count(*) FROM turn_contexts WHERE thread_id = ?`, id).Scan(&n) //nolint:errcheck
	if n != 1 {
		t.Fatalf("copied %d contexts, want the user message's one", n)
	}

	// A source left at the defaults leaves the branch at them.
	exec(t, db, `UPDATE chat_threads SET reasoning_effort = NULL, fast_mode = NULL, skill_ids = NULL WHERE id = 't'`)
	b = routetest.Obj(t, reg, "POST", "/api/threads/t/branch", `{"targetMessageId":"a"}`, 201)
	var e2 sql.NullString
	var f2, s2 any
	db.QueryRow(`SELECT reasoning_effort, fast_mode, skill_ids FROM chat_threads WHERE id = ?`, b.Val("id")).Scan(&e2, &f2, &s2) //nolint:errcheck
	if e2.String != "medium" || f2 != nil || s2 != nil {
		t.Fatalf("default branch settings = %v %v %v", e2, f2, s2)
	}
}

// TestB22BranchKeepsBot: a branch of a bot's DM, of its routine's run or of
// such a branch is a chat with that bot, in the ordinary chat view (Discord:
// Taichi94). Alma's own DM and a plain chat branch as before.
func TestB22BranchKeepsBot(t *testing.T) {
	for _, c := range []struct{ name, meta, row, want string }{
		{"dm", `,"botDm":{"botId":"b1","slug":"designer"}`, "", `{"botId":"b1"}`},
		{"routine run", `,"isCron":true,"botRoutine":{"botId":"b1"}`, "", `{"botId":"b1"}`},
		{"a branch", `,"branchOf":"dm","botChat":{"botId":"b1"}`, "", `{"botId":"b1"}`},
		{"dm without the mark", "", `('b2', 't', 0)`, `{"botId":"b2"}`},
		{"alma's dm", "", `('alma', 't', 1)`, ""},
		{"plain chat", "", `('b2', 'dm2', 0)`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			db, reg, _ := setupB22(t, &fakeNode{})
			settled(t, db)
			exec(t, db, `UPDATE chat_threads SET metadata = replace(metadata, '"_activePathRebuilt":true', '"_activePathRebuilt":true`+c.meta+`') WHERE id = 't'`)
			if c.row != "" {
				exec(t, db, `CREATE TABLE bots (id TEXT PRIMARY KEY, dm_thread_id TEXT, is_default INTEGER NOT NULL)`)
				exec(t, db, `INSERT INTO bots VALUES `+c.row)
			}
			b := routetest.Obj(t, reg, "POST", "/api/threads/t/branch", `{"targetMessageId":"a"}`, 201)
			meta := b.Val("metadata").(*jsonx.Object)
			got := ""
			if v := meta.Val("botChat"); v != nil {
				got = string(jsonx.Marshal(v))
			}
			if got != c.want {
				t.Errorf("botChat = %q, want %q", got, c.want)
			}
			// Its marks as a DM or a run stay behind: the branch is an
			// ordinary chat, which auto-archive may take.
			for _, k := range []string{"botDm", "botRoutine", "isCron"} {
				if meta.Val(k) != nil {
					t.Errorf("the branch carries %s", k)
				}
			}
		})
	}
}

func TestB22BranchDefersWithoutNode(t *testing.T) {
	db, reg, log := setupB22(t, nil)
	settled(t, db)
	isDefer(t, reg, "POST", "/api/threads/t/branch", `{"targetMessageId":"a"}`)
	var n int
	db.QueryRow(`SELECT count(*) FROM chat_threads`).Scan(&n)
	if n != 1 || len(*log) != 0 {
		t.Fatalf("threads = %d, log = %v", n, *log)
	}
}

func TestB22Activate(t *testing.T) {
	node := &fakeNode{reply: func(op *jsonx.Object) (*jsonx.Object, error) {
		o := jsonx.NewObject()
		o.Set("found", true)
		return o, nil
	}}
	db, reg, log := setupB22(t, node)
	settled(t, db)
	if r := routetest.Obj(t, reg, "POST", "/api/threads/t/activate", "", 200); js(r) != `{"success":true}` {
		t.Fatal(js(r))
	}
	routetest.Obj(t, reg, "POST", "/api/threads/none/activate", "", 404)
	if len(node.ops) != 1 || node.ops[0] != `{"op":"activate","threadId":"t"}` || len(*log) != 0 {
		t.Fatalf("ops = %v, log = %v", node.ops, *log)
	}
	node.reply = func(*jsonx.Object) (*jsonx.Object, error) { return nil, errors.New("down") }
	isDefer(t, reg, "POST", "/api/threads/t/activate", "")
}

// rollbackThread is a workspace thread whose message u carries a snapshot.
func rollbackThread(t *testing.T, db *sql.DB) {
	t.Helper()
	exec(t, db, `INSERT INTO workspaces (id, name, path) VALUES ('w', 'W', '/ws')`)
	settled(t, db)
	exec(t, db, `UPDATE chat_threads SET workspace_id = 'w'`)
	exec(t, db, `UPDATE chat_messages SET metadata = '{"snapshotId":"s1"}' WHERE id = 'u'`)
	row(t, db, "f", "t", "a", t2, `{"role":"user","parts":[]}`)
	exec(t, db, `INSERT INTO gallery_images VALUES ('g', 'f')`)
}

func filesOK(restored any) func(*jsonx.Object) (*jsonx.Object, error) {
	return func(*jsonx.Object) (*jsonx.Object, error) {
		r := jsonx.NewObject()
		r.Set("success", true)
		r.Set("restoredFiles", restored)
		r.Set("backupPath", "/b")
		o := jsonx.NewObject()
		o.Set("result", r)
		return o, nil
	}
}

func TestB22Rollback(t *testing.T) {
	node := &fakeNode{reply: filesOK([]any{"x.txt"})}
	db, reg, log := setupB22(t, node)
	rollbackThread(t, db)

	routetest.Obj(t, reg, "POST", "/api/messages/u/rollback", `{"mode":"all"}`, 400)
	routetest.Obj(t, reg, "POST", "/api/messages/none/rollback", `{"mode":"files-only"}`, 404)
	if e := routetest.Obj(t, reg, "POST", "/api/messages/a/rollback", `{"mode":"files-only"}`, 400); !strings.HasPrefix(e.Val("error").(string), "No snapshot") {
		t.Fatal(e.Val("error"))
	}
	if len(node.ops) != 0 {
		t.Fatalf("validation reached Node: %v", node.ops)
	}

	// The deletes are one transaction: another connection mid-way still
	// sees every row.
	var mid int
	rollbackTxHook = func() { db.QueryRow(`SELECT count(*) FROM chat_messages`).Scan(&mid) }
	defer func() { rollbackTxHook = nil }()
	r := routetest.Obj(t, reg, "POST", "/api/messages/u/rollback", `{"mode":"files-and-messages"}`, 200)
	if js(r) != `{"success":true,"mode":"files-and-messages","restoredFiles":["x.txt"],"deletedMessageIds":["a","f"],"backupPath":"/b"}` {
		t.Fatalf("response = %s", js(r))
	}
	if mid != 3 {
		t.Fatalf("mid-tx another connection saw %d rows", mid)
	}
	if node.ops[0] != `{"op":"rollback-files","threadId":"t","workspacePath":"/ws","snapshotId":"s1"}` {
		t.Fatalf("ops = %v", node.ops)
	}
	var rows, gal int
	db.QueryRow(`SELECT count(*) FROM chat_messages`).Scan(&rows)
	db.QueryRow(`SELECT count(*) FROM gallery_images`).Scan(&gal)
	if rows != 1 || gal != 0 {
		t.Fatalf("left %d rows, %d gallery", rows, gal)
	}
	if len(*log) != 1 || (*log)[0].typ != "message_rollback" || (*log)[0].data != `{"messageId":"u","threadId":"t","mode":"files-and-messages","restoredFiles":["x.txt"],"deletedMessageIds":["a","f"]}` {
		t.Fatalf("log = %v", *log)
	}
}

func TestB22RollbackDefersWhileGenerating(t *testing.T) {
	node := &fakeNode{reply: func(*jsonx.Object) (*jsonx.Object, error) {
		o := jsonx.NewObject()
		o.Set("busy", true)
		return o, nil
	}}
	db, reg, log := setupB22(t, node)
	rollbackThread(t, db)
	isDefer(t, reg, "POST", "/api/messages/u/rollback", `{"mode":"files-and-messages"}`)
	var rows int
	db.QueryRow(`SELECT count(*) FROM chat_messages`).Scan(&rows)
	if rows != 3 || len(*log) != 0 {
		t.Fatalf("busy rollback wrote: %d rows, log %v", rows, *log)
	}
}

func TestB22RollbackFailures(t *testing.T) {
	node := &fakeNode{reply: func(*jsonx.Object) (*jsonx.Object, error) {
		o := jsonx.NewObject()
		o.Set("thrown", "Snapshot s1 not found")
		return o, nil
	}}
	db, reg, log := setupB22(t, node)
	rollbackThread(t, db)
	if e := routetest.Obj(t, reg, "POST", "/api/messages/u/rollback", `{"mode":"files-only"}`, 500); e.Val("error") != "Failed to rollback to message: Snapshot s1 not found" {
		t.Fatal(e.Val("error"))
	}
	node.reply = func(*jsonx.Object) (*jsonx.Object, error) {
		r := jsonx.NewObject()
		r.Set("success", false)
		o := jsonx.NewObject()
		o.Set("result", r)
		return o, nil
	}
	if e := routetest.Obj(t, reg, "POST", "/api/messages/u/rollback", `{"mode":"files-only"}`, 500); e.Val("error") != "Failed to rollback files" {
		t.Fatal(e.Val("error"))
	}
	exec(t, db, `UPDATE chat_threads SET workspace_id = NULL`)
	routetest.Obj(t, reg, "POST", "/api/messages/u/rollback", `{"mode":"files-only"}`, 400)
	if len(*log) != 0 {
		t.Fatalf("log = %v", *log)
	}
	// Without the bridge every write is Node's.
	db2, reg2, _ := setupB22(t, nil)
	rollbackThread(t, db2)
	isDefer(t, reg2, "POST", "/api/messages/u/rollback", `{"mode":"files-only"}`)
}

// G19: a new thread's first read is Go's: the one-time activePath migration
// and the chronology refresh land as Node writes them (updatedAt kept), and
// the changed chronology is broadcast once.
func TestB22GetEmptyThreadMigrates(t *testing.T) {
	db, reg, log := setupB22(t, nil)
	thread(t, db, "t", "T", `{"x":1}`)
	got := routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	const want = `{"x":1,"activePath":[],"_activePathRebuilt":true,"chronology":{"firstUserMessageAt":null,"lastUserMessageAt":null,"coverage":"active-path"}}`
	if m := js(got.Val("metadata")); m != want {
		t.Fatalf("metadata = %s", m)
	}
	var stored, updated string
	if err := db.QueryRow(`SELECT metadata, updated_at FROM chat_threads WHERE id = 't'`).Scan(&stored, &updated); err != nil {
		t.Fatal(err)
	}
	if stored != want || updated != ts {
		t.Fatalf("stored %s at %s", stored, updated)
	}
	if len(*log) != 1 || (*log)[0].typ != "thread_updated" {
		t.Fatalf("broadcasts = %v", *log)
	}
	routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	if len(*log) != 1 {
		t.Fatalf("a settled read broadcast: %v", *log)
	}

	// A thread with rows, or one generating, is not this migration's.
	db, reg, _ = setupB22(t, nil)
	thread(t, db, "t", "T", `{}`)
	exec(t, db, `UPDATE chat_threads SET is_generating = 1`)
	isDefer(t, reg, "GET", "/api/threads/t", "")
	if err := db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = 't'`).Scan(&stored); err != nil || stored != `{}` {
		t.Fatalf("generating thread written: %s %v", stored, err)
	}
}

// G7 part 5: a read whose only write is the chronology refresh is Go's: the
// refresh is stored with updatedAt kept, the read answers it, and
// thread_updated goes out once. Any other write it would need, or the kill
// switch, leaves the read (and the refresh) to Node.
func TestG7p5GetThreadRefreshesChronology(t *testing.T) {
	stale := `{"activePath":["u","a"],"_activePathRebuilt":true,"chronology":{"firstUserMessageAt":null,"lastUserMessageAt":null,"coverage":"active-path"},"k":1}`
	const want = `{"activePath":["u","a"],"_activePathRebuilt":true,"chronology":` + chron0 + `,"k":1}`
	db, reg, log := setupB22(t, nil)
	settled(t, db)
	exec(t, db, `UPDATE chat_threads SET metadata = ?`, stale)
	got := routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	if m := js(got.Val("metadata")); m != want {
		t.Fatalf("metadata = %s", m)
	}
	var stored, updated string
	if err := db.QueryRow(`SELECT metadata, updated_at FROM chat_threads WHERE id = 't'`).Scan(&stored, &updated); err != nil {
		t.Fatal(err)
	}
	if stored != want || updated != ts {
		t.Fatalf("stored %s at %s", stored, updated)
	}
	if len(*log) != 1 || (*log)[0].typ != "thread_updated" || !strings.Contains((*log)[0].data, `"chronology":`+chron0) {
		t.Fatalf("broadcasts = %v", *log)
	}
	routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	if len(*log) != 1 {
		t.Fatalf("a settled read broadcast: %v", *log)
	}

	// A missing chronology is appended, as Node's spread appends it.
	db, reg, _ = setupB22(t, nil)
	settled(t, db)
	exec(t, db, `UPDATE chat_threads SET metadata = '{"activePath":["u","a"],"_activePathRebuilt":true}'`)
	got = routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	if m := js(got.Val("metadata")); m != `{"activePath":["u","a"],"_activePathRebuilt":true,"chronology":`+chron0+`}` {
		t.Fatalf("appended metadata = %s", m)
	}

	for name, mutate := range map[string]string{
		"image part": `UPDATE chat_messages SET message = '{"role":"user","parts":[{"type":"file","mediaType":"image/png","url":"data:x"}]}' WHERE id = 'u'`,
		"generating": `UPDATE chat_threads SET is_generating = 1`,
		"kill":       ``,
	} {
		t.Run(name, func(t *testing.T) {
			if name == "kill" {
				t.Setenv("ALMA_NODE_GEN_THREAD_REFRESH", "1")
			}
			db, reg, log := setupB22(t, nil)
			settled(t, db)
			exec(t, db, `UPDATE chat_threads SET metadata = ?`, stale)
			if mutate != "" {
				exec(t, db, mutate)
			}
			isDefer(t, reg, "GET", "/api/threads/t", "")
			var stored string
			if err := db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = 't'`).Scan(&stored); err != nil || stored != stale {
				t.Fatalf("written: %s %v", stored, err)
			}
			if len(*log) != 0 {
				t.Fatalf("broadcast: %v", *log)
			}
		})
	}
}

// TestB22RollbackWaitsForNode: rollback-files goes on NodeLong, the call
// without the bridge's 10s deadline. A real project's restore ran past it,
// and the route then went to Node, which ran the rollback a second time
// (X: @LinChristi58144).
func TestB22RollbackWaitsForNode(t *testing.T) {
	short := &fakeNode{reply: func(*jsonx.Object) (*jsonx.Object, error) { return nil, context.DeadlineExceeded }}
	long := &fakeNode{reply: filesOK([]any{"x.txt"})}
	db := routetest.DB(t, schema)
	reg := router.New("")
	Register(reg, &Service{DB: func() *sql.DB { return db }, Node: short.call, NodeLong: long.call,
		ThreadSync: func(context.Context, string, any) error { return nil }})
	rollbackThread(t, db)

	r := routetest.Obj(t, reg, "POST", "/api/messages/u/rollback", `{"mode":"files-only"}`, 200)
	if r.Val("success") != true {
		t.Fatalf("response = %s", js(r))
	}
	if len(short.ops) != 0 || len(long.ops) != 1 || long.ops[0] != `{"op":"rollback-files","threadId":"t","workspacePath":"/ws","snapshotId":"s1"}` {
		t.Fatalf("short = %v, long = %v", short.ops, long.ops)
	}
}
