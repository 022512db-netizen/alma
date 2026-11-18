//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(recipes): the turn-end recipe evaluation (合成配方表,
// electron/references/recipes.ts) is Go's (internal/refs/recipes.go); Node's
// thread_generating:false gate posts the turn end to it. A thread whose
// signals fill "repeatable-doc-task" (a file and a snippet reference, a
// completed Write) gets one recipe_ready frame, its recipeState marked
// notified, and none on the next turn; GET /api/refs/recipes and POST
// /api/refs/recipes/state read and write the same state. A thread whose
// title Go cannot sanitize exactly (the 80-unit cut splits a surrogate pair)
// is evaluated by Node (threads-rt "recipes-eval"). The frames, the stored
// state and the GET bodies, as sent, must be byte-identical in node, go and
// go-proxy mode and with ALMA_NODE_RECIPES=1. The golden is recorded in node
// mode; the server log proves who evaluated.

func recipesInGo() bool {
	return ctServer() == "go" && os.Getenv("ALMA_NODE_RECIPES") != "1" && os.Getenv("ALMA_GO_ROUTES") != "off"
}

func TestCtTurnRecipes(t *testing.T) {
	db := ctDB(t)
	c := newClient(t)
	llm := ctLLM(t)
	pid, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	r := &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}
	r.n.add(str(pid["id"]))

	learn := func(tid string) {
		th := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
		r.n.learn(th)
		msgs, _ := th["messages"].([]any)
		for _, m := range msgs {
			r.n.add(str(dig(m, "slotId")))
		}
	}
	// recipeReady waits for the thread's recipe_ready frames since mark (or
	// their absence) and records them as sent.
	recipeReady := func(mark int, tid string, want bool) {
		if want {
			r.ws.waitFor(mark, 15*time.Second, "recipe_ready", func(m map[string]any) bool {
				return m["type"] == "recipe_ready" && dig(m, "data", "threadId") == tid
			})
		}
		<-time.After(1200 * time.Millisecond)
		learn(tid)
		msgs, raws := r.ws.since(mark), r.ws.rawSince(mark)
		n := 0
		for i, m := range msgs {
			if i < len(raws) && m["type"] == "recipe_ready" && dig(m, "data", "threadId") == tid {
				r.line("  frame " + r.n.str(raws[i]))
				n++
			}
		}
		if n == 0 {
			r.line("  no recipe_ready")
		}
	}
	stored := func(tid string) {
		var meta string
		if err := db.QueryRow(`SELECT COALESCE(json_extract(metadata, '$.recipeState'), 'null') FROM chat_threads WHERE id = ?`, tid).Scan(&meta); err != nil {
			t.Fatal(err)
		}
		r.line("  stored recipeState " + meta)
	}
	get := func(tid string) {
		resp := c.get("/api/refs/recipes?threadId=" + esc(tid)).Want(200)
		r.line("  GET " + r.n.str(string(resp.Body)))
	}
	// turn runs one turn: with write, it loads Write and writes out/report.md.
	turn := func(tid, text string, write bool) int {
		if write {
			load := mockllm.ToolCall{ID: "call_ct_recipes_load_" + text, Name: "Write", Args: `{}`}
			call := mockllm.ToolCall{ID: "call_ct_recipes_write_" + text, Name: "Write", Args: `{"file_path":"out/report.md","content":"ct recipes\n"}`}
			llm.On(func(rq *mockllm.Request) bool { return rq.Stream && rq.HasToolResult(call.ID) }, mockllm.Reply{Text: "ct-recipes wrote it"})
			llm.Once(func(rq *mockllm.Request) bool {
				return rq.Stream && rq.HasToolResult(load.ID) && !rq.HasToolResult(call.ID)
			}, mockllm.Reply{ToolCalls: []mockllm.ToolCall{call}})
			llm.Once(func(rq *mockllm.Request) bool {
				return rq.Stream && strings.Contains(rq.LastUserText(), text) && !rq.HasToolResult(load.ID)
			}, mockllm.Reply{ToolCalls: []mockllm.ToolCall{load}})
		} else {
			llm.On(tfStream(text), mockllm.Reply{Text: "ct-recipes plain reply"})
		}
		mark := generate(t, ws, tid, model, text)
		r.ws.waitFor(mark, 30*time.Second, "generation_completed", func(m map[string]any) bool {
			return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
		})
		tfIdle(t, c, tid)
		return mark
	}
	newThread := func(title string) string {
		wsp := ctWorkspace(t, c, t.TempDir())
		tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": str(wsp["id"]), "title": title})["id"])
		r.n.add(tid)
		now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
		ctExec(t, db, `INSERT INTO reference_links (from_uri, to_uri, to_kind, thread_id, source, created_at) VALUES (?, 'alma://file/ct-recipes.csv', 'file', ?, 'manual', ?), (?, 'alma://snippet/ct-recipes', 'snippet', ?, 'manual', ?)`,
			"alma://ct-recipes/"+tid+"/a", tid, now, "alma://ct-recipes/"+tid+"/b", tid, now)
		return tid
	}

	// 1. A filled recipe: one recipe_ready, marked notified.
	a := newThread("ct recipes [doc] (report)\tone")
	r.line("filled thread")
	recipeReady(turn(a, "ct-recipes-a1", true), a, true)
	stored(a)
	get(a)

	// 2. The next turn: already notified, no frame.
	r.line("next turn")
	recipeReady(turn(a, "ct-recipes-a2 不对，应该是周报", false), a, false)
	stored(a)

	// 3. Dismissed: the GET's open list is empty.
	r.line("dismissed")
	resp := c.post("/api/refs/recipes/state", map[string]any{"threadId": a, "recipeId": "repeatable-doc-task", "state": "dismissed"}).Want(200)
	r.line("  POST " + string(resp.Body))
	stored(a)
	get(a)

	// 4. A title whose label cut splits a surrogate pair: Node evaluates.
	b := newThread(strings.Repeat("b", 78) + "😀 tail")
	r.line("surrogate title")
	recipeReady(turn(b, "ct-recipes-b1", true), b, true)
	stored(b)

	goldenCompare(t, "turn-recipes.golden.txt", r.lines)

	if !b24HasLog(t) {
		return
	}
	log := b24Log(t)
	inGo := strings.Contains(log, "[recipes] thread "+a+": 1 recipe(s) ready, evaluated in Go")
	inNode := strings.Contains(log, "[recipes] thread "+b+": evaluated in Node")
	if inGo != recipesInGo() || inNode != recipesInGo() {
		t.Errorf("Go evaluated %s = %v, handed %s to Node = %v; want both %v (mode %s, ALMA_NODE_RECIPES=%q)", a, inGo, b, inNode, recipesInGo(), ctServer(), os.Getenv("ALMA_NODE_RECIPES"))
	}
}
