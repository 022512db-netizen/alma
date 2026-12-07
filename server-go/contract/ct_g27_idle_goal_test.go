//go:build contract

package contract

import (
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G27 slice 2, a goal's turns while Node is idle: on a fresh lazy server
// a new goal's opening turn and its continuation (StartTurn → SendClaimed,
// threads/genctl.go idleClaimed) run as Node-less turns, the end-of-turn
// evaluation reads Go's registry for its busy check (threadshttp/goal.go),
// and Node never starts. The goal turns inherit the last interactive turn's
// tool selection (server/inherit.go): their requests send the tools the
// interactive turn sent. Run alone, on a fresh server:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG27IdleGoal$' sh server-go/scripts/contract.sh go
func TestCtG27IdleGoal(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" ||
		os.Getenv("ALMA_GO_TURN_BEGIN") == "0" || os.Getenv("ALMA_GO_IDLE_TURN") == "0" || os.Getenv("ALMA_NODE_GO_STARTED_TURN") == "1" || logPath == "" {
		t.Skip("idle goal: go mode, fresh lazy server, Go's turns on")
	}
	g21NoNode(t, logPath, "boot")
	c := newClient(t)
	db := ctDB(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	mcToolModel(t, c, model)
	ws := ctWorkspace(t, c, t.TempDir())
	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": ws["id"]})["id"])
	logCount := func(s string) int {
		b, _ := os.ReadFile(logPath)
		return strings.Count(string(b), s)
	}
	sock := wsDial(t, "/ws/threads")
	sock.waitFor(0, 10*time.Second, "generating_snapshot", isType("generating_snapshot"))

	// Evaluator verdicts (first rule added wins: the second check's
	// transcript holds both replies), then the turns.
	llm.On(goalEval("ct-g27g reply two"), mockllm.Reply{Text: `{"met": true, "reason": "ct-g27g shows DONE"}`})
	llm.On(goalEval("ct-g27g reply one"), mockllm.Reply{Text: `{"met": false, "reason": "ct-g27g needs DONE"}`})
	llm.On(tfStream("ct-g27g needs DONE"), mockllm.Reply{Text: "ct-g27g reply two"})
	llm.On(tfStream("ct-g27g-a print DONE"), mockllm.Reply{Text: "ct-g27g reply one"})
	llm.On(tfStream("ct-g27g hello"), mockllm.Reply{Text: "ct-g27g hi"})

	// An interactive turn with a tool selection of its own.
	evs := turnEvents(t, sock, tfSend(sock, "generate_response", map[string]any{
		"threadId": tid, "model": model, "enabledMCPServerIds": []any{}, "tools": []any{"Read", "Bash"},
		"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": "ct-g27g hello"}}},
	}), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("interactive turn: types %v", evTypes(evs))
	}
	g21NoNode(t, logPath, "interactive turn")

	idle0, node0 := logCount("[GoIdle] send "), logCount("Node prepares it")
	mark := sock.mark()
	resp := c.put("/api/threads/"+esc(tid)+"/goal", map[string]any{"condition": "ct-g27g-a print DONE"}).Want(200).Obj()
	if resp["started"] != true {
		t.Fatalf("PUT goal: %v", resp)
	}
	sock.waitFor(mark, 60*time.Second, "finished goal", func(m map[string]any) bool {
		return m["type"] == "goal_updated" && dig(m, "data", "threadId") == tid && dig(m, "data", "goal", "achievedAt") != nil
	})
	tfIdle(t, c, tid)
	<-time.After(1500 * time.Millisecond) // no further turn
	tfIdle(t, c, tid)
	g21NoNode(t, logPath, "goal")

	if n := logCount("[GoIdle] send ") - idle0; n < 2 {
		t.Fatalf("%d idle sends logged, want the opening turn's and the continuation's", n)
	}
	if n := logCount("Node prepares it") - node0; n != 0 {
		t.Fatalf("%d goal sends went to Node", n)
	}
	for _, needle := range []string{
		"[Goal] thread " + tid + ": opening turn started from Go (claim ",
		"[Goal] thread " + tid + ": continuation turn started from Go (claim ",
		"[Goal] post-turn check on " + tid + ": active=true busy=false turns=0 (Go)",
		"[Goal] post-turn check on " + tid + ": active=true busy=false turns=1 (Go)",
		"[Goal] thread " + tid + ": achieved — ct-g27g shows DONE (Go)",
	} {
		if logCount(needle) != 1 {
			t.Errorf("log: %q seen %d times, want 1", needle, logCount(needle))
		}
	}

	// The rows: hello, its answer, the opening turn, its answer, the
	// continuation (almaGoalTurn, goalCondition), its answer.
	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	var texts []string
	for _, m := range msgs {
		texts = append(texts, str(dig(m, "message", "role"))+":"+firstText(m))
	}
	if len(msgs) != 6 || assistantText(msgs[5]) != "ct-g27g reply two" {
		t.Fatalf("messages %q", texts)
	}
	if md := dig(msgs[4], "metadata"); dig(md, "almaGoalTurn") != true || dig(md, "goalCondition") != "ct-g27g-a print DONE" || dig(md, "source") != "goal" {
		t.Fatalf("continuation row metadata %v", md)
	}
	if md := dig(msgs[2], "metadata"); dig(md, "almaGoalTurn") != nil || dig(md, "source") != "goal" {
		t.Fatalf("opening row metadata %v", md)
	}
	var g string
	if err := db.QueryRow(`SELECT json_extract(metadata, '$.goal.turnsEvaluated') || ' ' || json_extract(metadata, '$.goal.lastReason') FROM chat_threads WHERE id = ?`, tid).Scan(&g); err != nil {
		t.Fatal(err)
	}
	if g != "2 ct-g27g shows DONE" {
		t.Fatalf("stored goal: %q", g)
	}

	// The goal turns' requests send the interactive turn's tools.
	var sets []string
	for _, rq := range llm.Requests() {
		if !rq.IsGeneration() || !rq.Stream || strings.Contains(string(rq.Body), goalJudge) {
			continue
		}
		sets = append(sets, ctToolNames(&rq))
	}
	if len(sets) != 3 || sets[0] == "" || sets[1] != sets[0] || sets[2] != sets[0] {
		t.Fatalf("turn tool lists %q, want the interactive turn's three times", sets)
	}
	if !strings.Contains(sets[0], "Read") || !strings.Contains(sets[0], "Bash") {
		t.Fatalf("interactive tools %q lack the selection", sets[0])
	}
	if n := logCount("[GoIdle] thread " + tid + ": goal turn inherits the last interactive turn's settings"); n != 2 {
		t.Fatalf("%d inheritances logged, want 2", n)
	}
}

// ctToolNames is a request's tool names, sorted, comma-joined.
func ctToolNames(rq *mockllm.Request) string {
	tools, _ := rq.JSON["tools"].([]any)
	var names []string
	for _, tl := range tools {
		n := str(dig(tl, "function", "name"))
		if n == "" {
			n = str(dig(tl, "name"))
		}
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

// firstText is a stored row's first text part.
func firstText(m any) string {
	parts, _ := dig(m, "message", "parts").([]any)
	for _, p := range parts {
		if dig(p, "type") == "text" {
			return str(dig(p, "text"))
		}
	}
	return ""
}
