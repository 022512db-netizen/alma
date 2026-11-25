//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// b22Norm replaces the run's ids, titles, paths and times with stable
// placeholders. Bodies are normalised as the raw bytes the server sent, so
// key order is part of the golden.
type b22Norm struct {
	names map[string]string
	order []string
	subs  [][2]string
}

func newB22Norm() *b22Norm { return &b22Norm{names: map[string]string{}} }

// add names s <idN> (or the given label) the first time it is seen.
func (n *b22Norm) add(s string, label ...string) {
	if s == "" || n.names[s] != "" {
		return
	}
	name := "<id" + itoa(len(n.order)+1) + ">"
	if len(label) > 0 {
		name = label[0]
	}
	n.names[s] = name
	n.order = append(n.order, s)
}

func (n *b22Norm) sub(from, to string) { n.subs = append(n.subs, [2]string{from, to}) }

var (
	b22TS     = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z`)
	b22Backup = regexp.MustCompile(`backup-\d+`)
)

func (n *b22Norm) str(s string) string {
	for _, p := range n.subs {
		s = strings.ReplaceAll(s, p[0], p[1])
	}
	keys := append([]string(nil), n.order...)
	sort.SliceStable(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	for _, k := range keys {
		s = strings.ReplaceAll(s, k, n.names[k])
	}
	s = b22TS.ReplaceAllString(s, "<ts>")
	return b22Backup.ReplaceAllString(s, "backup-<n>")
}

// learn registers the thread id, title and every path message's ids of a
// GET /api/threads/:id-shaped object.
func (n *b22Norm) learn(th map[string]any) {
	n.add(str(th["id"]))
	if title := str(th["title"]); strings.HasPrefix(title, "ct thread-") {
		n.add(title, "<title"+itoa(len(n.order)+1)+">")
	}
	msgs, _ := th["messages"].([]any)
	for _, m := range msgs {
		id := str(dig(m, "id"))
		if i := strings.LastIndex(id, "--"); i >= 0 {
			n.add(id[i+2:])
		}
		n.add(id)
		n.add(str(dig(m, "message", "id")))
	}
}

// TestCtThreadsB22 walks the B22 routes (PLAN.md "B22 design"):
// GET /api/threads/:id, branch, activate, message rollback with a real
// snapshot (a mock-LLM turn in a temp workspace) and PUT
// /api/thread-briefs/config, with each step's /ws/threads broadcasts.
// Node, Go and go-proxy share one golden.
func TestCtThreadsB22(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	n := newB22Norm()
	var lines []string
	step := func(name string, r *ctResp) *ctResp {
		lines = append(lines, name+" "+itoa(r.Status)+" "+n.str(string(r.Body)))
		return r
	}
	// events records this run's broadcasts since mark (the ones naming a
	// thread or message id this test knows), after waiting for want.
	events := func(mark int, want ...string) {
		for _, typ := range want {
			ws.waitFor(mark, 10*time.Second, typ, isType(typ))
		}
		for _, m := range ws.since(mark) {
			typ := str(m["type"])
			// A finished turn's late effects (memory extraction's
			// message_updated, the usage meter) are not the routes'.
			if typ == "message_updated" || typ == "context_usage_update" {
				continue
			}
			ours := false
			for _, k := range []string{"id", "threadId", "messageId"} {
				if v := str(dig(m, "data", k)); v != "" && n.names[v] != "" {
					ours = true
				}
			}
			if typ == "thread_brief_config_changed" {
				ours = true
			}
			if ours {
				lines = append(lines, "  ws "+typ+" "+n.str(string(mustJSON(m["data"]))))
			}
		}
	}

	th := ctThread(t, c, nil)
	tid := str(th["id"])
	n.learn(th)
	src := "/api/threads/" + esc(tid)
	t2Inject(t, c, tid, "user", t2Text("ct b22 hello: the first question runs past thirty units"))
	t2Inject(t, c, tid, "assistant",
		map[string]any{"type": "reasoning", "text": "thinking", "state": "streaming"},
		t2Text("ct b22 answer"))
	t2Inject(t, c, tid, "user", t2Text("ct b22 second"))
	t2Inject(t, c, tid, "assistant", t2Text("ct b22 second answer"))

	// route: GET /api/threads/:id
	// The first read migrates the path (Go's migrateTreePath in the go
	// modes, Node with ALMA_NODE_GEN_PATH_MIGRATE/OWNER); the second is a
	// settled read.
	mark := ws.mark()
	first := c.get(src).Want(200)
	n.learn(first.Obj())
	step("get first", first)
	settledRead := step("get settled", c.get(src).Want(200))
	step("get missing", c.get("/api/threads/ct-b22-no-such-thread"))
	events(mark, "thread_updated")

	msgs := first.Obj()["messages"].([]any)
	a1 := str(dig(msgs[1], "id"))
	u2 := str(dig(msgs[2], "id"))

	// route: POST /api/threads/:id/branch
	mark = ws.mark()
	step("branch no target", c.post(src+"/branch", map[string]any{}))
	step("branch unknown thread", c.post("/api/threads/ct-b22-nope/branch", map[string]any{"targetMessageId": a1}))
	step("branch unknown message", c.post(src+"/branch", map[string]any{"targetMessageId": "ct-b22-nope"}))
	br := c.post(src+"/branch", map[string]any{"targetMessageId": a1}).Want(201)
	bid := str(br.Obj()["id"])
	t.Cleanup(func() { c.del("/api/threads/" + esc(bid)) })
	n.learn(br.Obj())
	step("branch", br)
	events(mark, "thread_created")
	if got := c.get("/api/threads/" + esc(bid)).Want(200); string(got.Body) != string(br.Body) {
		t.Fatalf("GET of the branch differs from the branch response:\n%s\n%s", got.Body, br.Body)
	}
	mark = ws.mark()
	br2 := c.post(src+"/branch", map[string]any{"targetMessageId": u2, "title": "ct b22 own title"}).Want(201)
	bid2 := str(br2.Obj()["id"])
	t.Cleanup(func() { c.del("/api/threads/" + esc(bid2)) })
	n.learn(br2.Obj())
	step("branch titled", br2)
	events(mark, "thread_created")
	// Branching leaves the source as it was.
	if again := c.get(src).Want(200); string(again.Body) != string(settledRead.Body) {
		t.Fatalf("the source changed after branching:\n%s\n%s", again.Body, settledRead.Body)
	}

	// route: POST /api/threads/:id/activate
	mark = ws.mark()
	step("activate", c.post(src+"/activate", nil))
	step("activate missing", c.post("/api/threads/ct-b22-nope/activate", nil))
	events(mark)

	// route: PUT /api/thread-briefs/config
	before := c.get("/api/thread-briefs/config").Want(200).Obj()["config"]
	t.Cleanup(func() { c.put("/api/thread-briefs/config", before) })
	mark = ws.mark()
	step("brief config off", c.put("/api/thread-briefs/config", map[string]any{"enabled": false, "minUserTurns": 7.5, "cluster": map[string]any{"threads": 99}}))
	events(mark, "thread_brief_config_changed")
	mark = ws.mark()
	step("brief config on", c.put("/api/thread-briefs/config", map[string]any{"enabled": true}))
	events(mark, "thread_brief_config_changed")
	cfg := c.get("/api/thread-briefs/config").Want(200).Obj()
	if cfg["enabledAt"] == nil {
		t.Fatalf("enabling did not start the clock: %v", cfg)
	}

	// route: POST /api/messages/:messageId/rollback
	// A real snapshot: a mock-LLM turn in a temp workspace.
	dir := t.TempDir()
	n.sub(dir, "<ws>")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wsp := ctWorkspace(t, c, dir)
	n.add(str(wsp["id"]), "<workspace>")
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	n.add(model, "<model>")
	llm.On(tfStream("ct-b22-snap"), mockllm.Reply{Text: "snap reply"})
	llm.On(tfStream("ct-b22-later"), mockllm.Reply{Text: "later reply"})
	rt := ctThread(t, c, map[string]any{"model": model, "workspaceId": str(wsp["id"])})
	rid := str(rt["id"])
	n.learn(rt)
	u, a, _ := tfTurn(t, ws, rid, model, "ct-b22-snap")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lu, la, _ := tfTurn(t, ws, rid, model, "ct-b22-later")
	for _, id := range []string{u, a, lu, la} {
		n.add(id)
	}
	tfIdle(t, c, rid)
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rb := "/api/messages/" + esc(u) + "/rollback"
	mark = ws.mark()
	step("rollback bad mode", c.post(rb, map[string]any{"mode": "all"}))
	step("rollback unknown", c.post("/api/messages/ct-b22-nope/rollback", map[string]any{"mode": "files-only"}))
	step("rollback no snapshot", c.post("/api/messages/"+esc(a)+"/rollback", map[string]any{"mode": "files-only"}))
	step("rollback files", c.post(rb, map[string]any{"mode": "files-only"}).Want(200))
	events(mark, "message_rollback")
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "original\n" {
		t.Fatalf("a.txt after rollback = %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); !os.IsNotExist(err) {
		t.Fatalf("b.txt survived the rollback: %v", err)
	}
	mark = ws.mark()
	step("rollback files and messages", c.post(rb, map[string]any{"mode": "files-and-messages"}).Want(200))
	events(mark, "message_rollback")
	if all := tfAll(t, c, rid); len(all) != 1 || all[0] != u {
		t.Fatalf("rows after rollback = %v", all)
	}

	out := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "threads-b22.golden.txt")
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("golden:\n%s", out)
		return
	}
	want, _ := os.ReadFile(golden)
	if out != string(want) {
		t.Fatalf("differs from %s; got:\n%s\nwant:\n%s", golden, out, want)
	}
}

// b22Seed makes a thread with two settled turns (injected) and reads it
// once so its path is migrated; it returns the thread id and path ids.
func b22Seed(t *testing.T, c *ctClient, extra map[string]any) (string, []string) {
	t.Helper()
	tid := str(ctThread(t, c, extra)["id"])
	t2Inject(t, c, tid, "user", t2Text("ct b22 p0 one"))
	t2Inject(t, c, tid, "assistant", t2Text("ct b22 p0 one answer"))
	t2Inject(t, c, tid, "user", t2Text("ct b22 p0 two"))
	t2Inject(t, c, tid, "assistant", t2Text("ct b22 p0 two answer"))
	return tid, t2ActivePath(t, c, tid)
}

// TestCtThreadsB22HeldByAnotherClient: delete, switch-version and branch
// while a second /ws/threads client holds the thread. The holder sees every
// change as a broadcast, and its next read agrees with the server.
func TestCtThreadsB22HeldByAnotherClient(t *testing.T) {
	c := newClient(t)
	holder := wsDial(t, "/ws/threads")
	tid, path := b22Seed(t, c, nil)
	held := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
	if len(held["messages"].([]any)) != 4 {
		t.Fatalf("seeded %d messages", len(held["messages"].([]any)))
	}

	// Branch at the first answer, then go back to the source: unchanged.
	mark := holder.mark()
	br := c.post("/api/threads/"+esc(tid)+"/branch", map[string]any{"targetMessageId": path[1]}).Want(201).Obj()
	bid := str(br["id"])
	t.Cleanup(func() { c.del("/api/threads/" + esc(bid)) })
	holder.waitFor(mark, 5*time.Second, "thread_created", threadEvent("thread_created", bid))
	if got := t2ActivePath(t, c, tid); !tfEq(got, path) {
		t.Fatalf("source path after branch = %v, want %v", got, path)
	}
	if got := t2ActivePath(t, c, bid); len(got) != 2 {
		t.Fatalf("branch path = %v", got)
	}

	// Delete the last answer: the holder hears message_deleted, and its
	// next read reconciles (no dangling id on the path).
	mark = holder.mark()
	c.del("/api/messages/" + esc(path[3])).Want(204)
	holder.waitFor(mark, 5*time.Second, "message_deleted", func(m map[string]any) bool {
		return m["type"] == "message_deleted" && dig(m, "data", "id") == path[3]
	})
	th := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
	for _, m := range th["messages"].([]any) {
		if str(dig(m, "id")) == path[3] {
			t.Fatal("a deleted message is still served")
		}
	}

	// Switch-version on a slot with one version is a no-op that still
	// broadcasts thread_updated; the holder's next read matches the path.
	mark = holder.mark()
	c.post("/api/messages/"+esc(path[1])+"/switch-version", map[string]any{"direction": "next"}).Want(200)
	holder.waitFor(mark, 5*time.Second, "thread_updated", threadEvent("thread_updated", tid))
	if got := t2ActivePath(t, c, tid); len(got) == 0 || got[0] != path[0] {
		t.Fatalf("path after switch = %v", got)
	}
}

// TestCtThreadsB22RollbackWhileGenerating: a rollback asked for while a
// turn streams on the thread is Node's (the bridge says busy before Go
// writes anything); files-only leaves the live turn's messages alone and
// the turn still ends normally. An archive pass during the turn does not
// disturb it either.
func TestCtThreadsB22RollbackWhileGenerating(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wsp := ctWorkspace(t, c, dir)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	llm.On(tfStream("ct-b22-first"), mockllm.Reply{Text: "first reply"})
	llm.On(tfStream("ct-b22-held"), mockllm.Reply{Text: "held words", Hold: true})
	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": str(wsp["id"])})["id"])
	u, _, _ := tfTurn(t, ws, tid, model, "ct-b22-first")
	tfIdle(t, c, tid)

	mark := generate(t, ws, tid, model, "ct-b22-held")
	added := ws.waitFor(mark, 30*time.Second, "assistant message_added", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "message", "role") == "assistant"
	})
	aid := str(dig(added, "data", "id"))
	ws.waitFor(mark, 30*time.Second, "streamed text", func(m map[string]any) bool {
		return m["type"] == "message_delta" && dig(m, "data", "messageId") == aid
	})
	before := tfAll(t, c, tid)

	// route: POST /api/messages/:messageId/rollback
	c.post("/api/messages/"+esc(u)+"/rollback", map[string]any{"mode": "files-only"}).Want(200)
	if after := tfAll(t, c, tid); !tfEq(after, before) {
		t.Fatalf("a files-only rollback mid-turn changed the rows: %v -> %v", before, after)
	}
	// route: POST /api/threads/archive
	c.post("/api/threads/archive", nil).Want(200, 503)
	if th := c.get("/api/threads/" + esc(tid)).Want(200).Obj(); th["isGenerating"] != true {
		t.Fatalf("the live thread stopped generating: %v", th["isGenerating"])
	}

	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
	ws.waitFor(smark, 10*time.Second, "generation_stopped", func(m map[string]any) bool {
		return m["type"] == "generation_stopped" && dig(m, "data", "threadId") == tid
	})
	tfIdle(t, c, tid)
	ids, _ := tfRows(t, c, tid)
	if !contains(ids, aid) {
		t.Fatalf("the live turn's reply is gone after the rollback: %v", ids)
	}
}

// TestCtThreadsB22ConcurrentRollbackSwitch: a files-and-messages rollback
// and switch-versions race on one thread while a reader polls it. Every
// read is whole (each served message id is a stored row, no partial
// delete is visible), and the end state is the rollback's.
func TestCtThreadsB22ConcurrentRollbackSwitch(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wsp := ctWorkspace(t, c, dir)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	llm.On(tfStream("ct-b22-race"), mockllm.Reply{Text: "race reply"})
	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": str(wsp["id"])})["id"])
	u, _, _ := tfTurn(t, ws, tid, model, "ct-b22-race one")
	for i := 0; i < 3; i++ {
		tfTurn(t, ws, tid, model, "ct-b22-race more")
	}
	tfIdle(t, c, tid)
	path := t2ActivePath(t, c, tid)
	if len(path) != 8 {
		t.Fatalf("seeded path %v", path)
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})
	var mu sync.Mutex
	var bad []string
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			r := c.do("GET", "/api/threads/"+esc(tid), nil)
			if r.Status != 200 {
				mu.Lock()
				bad = append(bad, "GET "+itoa(r.Status))
				mu.Unlock()
				continue
			}
			msgs, _ := r.Obj()["messages"].([]any)
			// The path is a prefix of the seeded one: never a hole.
			for i, m := range msgs {
				if i >= len(path) || str(dig(m, "id")) != path[i] {
					mu.Lock()
					bad = append(bad, "read "+string(mustJSON(m)))
					mu.Unlock()
					break
				}
			}
		}
	}()
	var rbStatus int
	var writers sync.WaitGroup
	writers.Add(2)
	go func() {
		defer writers.Done()
		rbStatus = c.do("POST", "/api/messages/"+esc(u)+"/rollback", map[string]any{"mode": "files-and-messages"}).Status
	}()
	go func() {
		defer writers.Done()
		for _, id := range path[1:] {
			if s := c.do("POST", "/api/messages/"+esc(id)+"/switch-version", map[string]any{"direction": "next"}).Status; s != 200 && s != 404 {
				mu.Lock()
				bad = append(bad, "switch "+itoa(s))
				mu.Unlock()
			}
		}
	}()
	writers.Wait()
	close(stop)
	wg.Wait()
	if rbStatus != 200 || len(bad) > 0 {
		t.Fatalf("rollback %d; bad: %v", rbStatus, bad)
	}
	if all := tfAll(t, c, tid); len(all) != 1 || all[0] != u {
		t.Fatalf("rows after the race = %v", all)
	}
	if got := t2ActivePath(t, c, tid); !tfEq(got, []string{u}) {
		t.Fatalf("path after the race = %v", got)
	}
}

// TestCtThreadsB22BranchIsAtomic: a reader polling the thread list while a
// branch is made sees the branch whole or not at all (rule 9).
func TestCtThreadsB22BranchIsAtomic(t *testing.T) {
	c := newClient(t)
	tid, path := b22Seed(t, c, nil)
	title := uniq("ct b22 atomic")
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	var bad []string
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			for _, it := range c.do("GET", "/api/threads", nil).Arr() {
				if dig(it, "title") != title {
					continue
				}
				r := c.do("GET", "/api/threads/"+esc(str(dig(it, "id"))), nil)
				if r.Status != 200 {
					continue
				}
				if k := len(r.Obj()["messages"].([]any)); k != 4 {
					mu.Lock()
					bad = append(bad, "branch read with "+itoa(k)+" messages")
					mu.Unlock()
				}
			}
		}
	}()
	br := c.post("/api/threads/"+esc(tid)+"/branch", map[string]any{"targetMessageId": path[3], "title": title}).Want(201).Obj()
	t.Cleanup(func() { c.del("/api/threads/" + esc(str(br["id"]))) })
	time.Sleep(200 * time.Millisecond)
	close(stop)
	wg.Wait()
	if len(bad) > 0 {
		t.Fatalf("partial branch reads: %v", bad)
	}
}
