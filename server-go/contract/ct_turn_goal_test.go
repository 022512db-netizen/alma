//go:build contract

package contract

import (
	"bytes"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(goal): a thread goal's end-of-turn evaluation (server.ts
// evaluateGoalAfterTurn, electron/goal.ts) is Go's
// (internal/threadshttp/goal.go); Node's thread_generating:false gate posts
// the turn end to it, and a "continue" starts the next turn from Go
// (go-bridge(goal-continue): a claimed generate_response, source 'goal',
// that streams in Go; ALMA_NODE_GOAL_CONTINUE=1 keeps Node's continueGoal),
// as does a new goal's opening turn (go-bridge(goal-start);
// ALMA_NODE_GOAL_START=1 keeps Node's startGoalTurn).
//
//   - a: a new goal's opening turn, an unusable verdict (prose) that
//     continues, a not-met JSON verdict that continues, a met verdict (its
//     reason trimmed) that ends it: three evaluator calls, two continuation
//     turns whose user message carries almaGoalTurn and goalCondition;
//   - b: a goal at turnsEvaluated 49 (an achievedAt:null key kept in place,
//     tokensSpent counted on) whose verdict has no reason: exhausted, no turn;
//   - d: a met verdict whose 200-unit reason cut splits a surrogate pair:
//     Node decides on the same text (threads-rt "goal-decide");
//   - e: a fresh goal met at once (achievedAt before lastReason), its reason
//     defaulted, the JSON taken out of prose;
//   - c: a tool model on a google provider (toolgen does not build it): Node
//     runs the whole evaluation (threads-rt "goal-eval").
//
// The evaluator requests' messages, the projected frames (goal_updated
// with its goal, in order with the turns' control frames), the user
// messages and the stored goal must be byte-identical in node, go and
// go-proxy mode and with ALMA_NODE_GOAL=1. The golden is recorded in node
// mode; the server log proves who evaluated.

func goalInGo() bool {
	return ctServer() == "go" && os.Getenv("ALMA_NODE_GOAL") != "1" && os.Getenv("ALMA_GO_ROUTES") != "off"
}

// goalStartGo: go-bridge(goal-start) sends a new goal's opening turn from
// Go; ALMA_NODE_GOAL_START=1 (or Go turns off) keeps Node's startGoalTurn.
func goalStartGo() bool {
	return goalInGo() && os.Getenv("ALMA_NODE_GOAL_START") != "1" && os.Getenv("ALMA_GO_TURNS") != "0"
}

var goalTimes = regexp.MustCompile(`"(setAt|achievedAt|pausedAt)":[1-9][0-9]{9,}[0-9.e+]*`)

func goalNorm(s string) string { return goalTimes.ReplaceAllString(s, `"$1":"T"`) }

const goalJudge = "You are judging whether a stated condition has been met"

func goalEval(substr string) func(*mockllm.Request) bool {
	return func(rq *mockllm.Request) bool {
		return bytes.Contains(rq.Body, []byte(goalJudge)) && bytes.Contains(rq.Body, []byte(substr))
	}
}

func TestCtTurnGoal(t *testing.T) {
	db := ctDB(t)
	c := newClient(t)
	llm := ctLLM(t)
	pid, model := ctProvider(t, c, llm, "custom")
	mcToolModel(t, c, model)
	ws := wsDial(t, "/ws/threads")
	r := &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}
	r.n.add(str(pid["id"]))

	newThread := func(title string) string {
		tid := str(ctThread(t, c, map[string]any{"model": model, "title": title})["id"])
		r.n.add(tid)
		return tid
	}
	// project: the thread's control frames since mark, goal_updated with
	// its goal.
	project := func(mark int, tid string) {
		msgs, raws := r.ws.since(mark), r.ws.rawSince(mark)
		var prev string
		for i, m := range msgs {
			if dig(m, "data", "id") != tid && dig(m, "data", "threadId") != tid {
				continue
			}
			var s string
			if m["type"] == "goal_updated" && i < len(raws) {
				s = "goal_updated " + goalNorm(r.n.str(raws[i]))
			} else {
				s = r.proj(m)
			}
			if s == "" || s == prev {
				continue
			}
			prev = s
			r.line("  ws " + s)
		}
	}
	// settled waits for the goal_updated frame whose goal is finished.
	settled := func(mark int, tid string) {
		r.ws.waitFor(mark, 60*time.Second, "finished goal", func(m map[string]any) bool {
			return m["type"] == "goal_updated" && dig(m, "data", "threadId") == tid && dig(m, "data", "goal", "achievedAt") != nil
		})
		tfIdle(t, c, tid)
		<-time.After(1500 * time.Millisecond) // no further turn
		tfIdle(t, c, tid)
	}
	evals := func(substr string) {
		n := 0
		for _, rq := range llm.Requests() {
			if !bytes.Contains(rq.Body, []byte(goalJudge)) || !bytes.Contains(rq.Body, []byte(substr)) {
				continue
			}
			n++
			r.line("  eval stream=" + b23v(rq.Stream) + " messages=" + r.n.str(b23v(rq.JSON["messages"])))
		}
		r.line("  evals " + b23v(n))
	}
	users := func(tid string) {
		th := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
		msgs, _ := th["messages"].([]any)
		for _, m := range msgs {
			role := str(dig(m, "message", "role"))
			var texts []string
			parts, _ := dig(m, "message", "parts").([]any)
			for _, p := range parts {
				if dig(p, "type") == "text" {
					texts = append(texts, str(dig(p, "text")))
				}
			}
			s := "  " + role + " " + b23v(strings.Join(texts, "|"))
			if role == "user" {
				for _, at := range []struct {
					name string
					meta any
				}{{"row", dig(m, "metadata")}, {"message", dig(m, "message", "metadata")}} {
					s += " " + at.name + ".almaGoalTurn=" + b23v(dig(at.meta, "almaGoalTurn")) + " " + at.name + ".goalCondition=" + b23v(dig(at.meta, "goalCondition"))
				}
			}
			r.line(s)
		}
	}
	stored := func(tid string) {
		var g string
		if err := db.QueryRow(`SELECT COALESCE(json_extract(metadata, '$.goal'), 'null') FROM chat_threads WHERE id = ?`, tid).Scan(&g); err != nil {
			t.Fatal(err)
		}
		r.line("  stored goal " + goalNorm(g))
	}
	seed := func(tid, goal string) {
		ctExec(t, db, `UPDATE chat_threads SET metadata = json_set(COALESCE(metadata, '{}'), '$.goal', json(?)) WHERE id = ?`, goal, tid)
	}
	turn := func(tid, text string) int {
		mark := generate(t, ws, tid, model, text)
		return mark
	}

	// Evaluator replies, by the turn the transcript ends with (first rule
	// added wins).
	llm.On(goalEval("ct-goal reply three"), mockllm.Reply{Text: `{"met": true, "reason": "  ct-goal shows DONE  "}`})
	llm.On(goalEval("ct-goal reply two"), mockllm.Reply{Text: "```json\n{\"met\": false, \"reason\": \"ct-goal needs DONE\"}\n```"})
	llm.On(goalEval("ct-goal reply one"), mockllm.Reply{Text: `{"met": false, "reason": "ct-goal not finished yet"}`})
	llm.On(goalEval("ct-goal-b reply"), mockllm.Reply{Text: `{"met": false}`})
	llm.On(goalEval("ct-goal-d reply"), mockllm.Reply{Text: `{"met": true, "reason": "` + strings.Repeat("r", 199) + `😀 tail"}`})
	llm.On(goalEval("ct-goal-e reply"), mockllm.Reply{Text: `Verdict: {"met": true} done`})
	llm.On(goalEval("ct-goal-c reply"), mockllm.Reply{Text: `{"met": true, "reason": "ct-goal-c ok"}`})
	// Turns.
	llm.On(tfStream("ct-goal needs DONE"), mockllm.Reply{Text: "ct-goal reply three"})
	llm.On(tfStream("ct-goal not finished yet"), mockllm.Reply{Text: "ct-goal reply two"})
	llm.On(tfStream("ct-goal-a"), mockllm.Reply{Text: "ct-goal reply one"})
	llm.On(tfStream("ct-goal-b turn"), mockllm.Reply{Text: "ct-goal-b reply"})
	llm.On(tfStream("ct-goal-d turn"), mockllm.Reply{Text: "ct-goal-d reply"})
	llm.On(tfStream("ct-goal-e turn"), mockllm.Reply{Text: "ct-goal-e reply"})
	llm.On(tfStream("ct-goal-c turn"), mockllm.Reply{Text: "ct-goal-c reply"})

	// a: continue (not met), continue (not met, fenced), achieved.
	a := newThread("ct goal a")
	r.line("goal a")
	mark := ws.mark()
	// route: PUT /api/threads/:id/goal
	resp := c.put("/api/threads/"+esc(a)+"/goal", map[string]any{"condition": "ct-goal-a print DONE"}).Want(200)
	r.line("  PUT " + goalNorm(r.n.str(string(resp.Body))))
	settled(mark, a)
	project(mark, a)
	evals("ct-goal reply one")
	users(a)
	stored(a)

	// b: exhausted at the 50th evaluated turn.
	b := newThread("ct goal b")
	seed(b, `{"condition":"ct-goal-b condition","setAt":1,"achievedAt":null,"turnsEvaluated":49,"lastReason":"before","tokensSpent":7}`)
	r.line("goal b")
	mark = turn(b, "ct-goal-b turn")
	settled(mark, b)
	project(mark, b)
	evals("ct-goal-b reply")
	stored(b)

	// d: the reason's 200-unit cut splits a surrogate pair.
	d := newThread("ct goal d")
	seed(d, `{"condition":"ct-goal-d condition","setAt":1,"turnsEvaluated":0}`)
	r.line("goal d")
	mark = turn(d, "ct-goal-d turn")
	settled(mark, d)
	project(mark, d)
	stored(d)

	// e: a fresh goal met at once (no lastReason yet: achievedAt comes
	// first), the reason defaulted.
	e := newThread("ct goal e")
	seed(e, `{"condition":"ct-goal-e condition","setAt":1,"turnsEvaluated":0,"tokensSpent":2}`)
	r.line("goal e")
	mark = turn(e, "ct-goal-e turn")
	settled(mark, e)
	project(mark, e)
	evals("ct-goal-e reply")
	stored(e)

	// c: the tool model is a google provider's.
	_, gmodel := ctProvider(t, c, llm, "google")
	mcToolModel(t, c, gmodel)
	cc := newThread("ct goal c")
	seed(cc, `{"condition":"ct-goal-c condition","setAt":1,"turnsEvaluated":3,"pausedAt":0}`)
	r.line("goal c")
	mark = turn(cc, "ct-goal-c turn")
	settled(mark, cc)
	project(mark, cc)
	stored(cc)

	goldenCompare(t, "turn-goal.golden.txt", r.lines)

	if !b24HasLog(t) {
		return
	}
	log := b24Log(t)
	checks := map[string]string{
		"a evaluated in Go":    "[Goal] post-turn check on " + a + ": active=true busy=false turns=0 (Go)",
		"a achieved in Go":     "[Goal] thread " + a + ": achieved — ct-goal shows DONE (Go)",
		"b exhausted in Go":    "[Goal] thread " + b + ": exhausted — Stopped after 50 goal turns without meeting the condition. Last check: Not met yet. (Go)",
		"d decided in Node":    "[Goal] thread " + d + ": decided in Node (verdict)",
		"c evaluated in Node":  "[Goal] thread " + cc + ": evaluated in Node (tool model provider)",
		"a continuation in Go": "[Goal] thread " + a + ": continuation turn started",
		"e achieved in Go":     "[Goal] thread " + e + ": achieved — Condition met. (Go)",
	}
	for what, needle := range checks {
		if got := strings.Contains(log, needle); got != goalInGo() {
			t.Errorf("%s = %v, want %v (mode %s, ALMA_NODE_GOAL=%q): %q", what, got, goalInGo(), ctServer(), os.Getenv("ALMA_NODE_GOAL"), needle)
		}
	}
	// go-bridge(goal-continue): a's two continuation turns are started from
	// Go and stream in Go; under ALMA_NODE_GOAL_CONTINUE=1 (or with Go
	// turns off) Node's continueGoal starts them and they stream in Node.
	fromGo := goalInGo() && os.Getenv("ALMA_NODE_GOAL_CONTINUE") != "1" && os.Getenv("ALMA_GO_TURNS") != "0"
	if got := strings.Count(log, "[Goal] thread "+a+": continuation turn started from Go (claim "); got != map[bool]int{true: 2}[fromGo] {
		t.Errorf("a continuations started from Go = %d, want %d (from Go %v)", got, map[bool]int{true: 2}[fromGo], fromGo)
	}
	// go-bridge(goal-start): a's opening turn (PUT goal) is sent from Go
	// too; ALMA_NODE_GOAL_START=1 keeps Node's startGoalTurn.
	startGo := goalStartGo()
	if got := strings.Count(log, "[Goal] thread "+a+": opening turn started from Go (claim "); got != map[bool]int{true: 1}[startGo] {
		t.Errorf("a opening turns started from Go = %d, want %d (from Go %v)", got, map[bool]int{true: 1}[startGo], startGo)
	}
	wantStreamed := map[bool]int{true: 2}[fromGo] + map[bool]int{true: 1}[startGo]
	if got := len(regexp.MustCompile(`\[GoTurn\] thread ` + regexp.QuoteMeta(a) + `: turn \S+ streams in Go`).FindAllString(log, -1)); got != wantStreamed {
		t.Errorf("a turns streamed in Go = %d, want %d (continuations from Go %v, opening from Go %v)", got, wantStreamed, fromGo, startGo)
	}
	for _, tid := range []string{cc, d} {
		if regexp.MustCompile(`(?m)\[Goal\] thread ` + regexp.QuoteMeta(tid) + `: \w+ — .*\(Go\)$`).MatchString(log) {
			t.Errorf("Go decided %s itself", tid)
		}
	}
}
