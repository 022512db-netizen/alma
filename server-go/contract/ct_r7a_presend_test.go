//go:build contract

package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// Request build R7a: a Go turn's pre-send compaction (prepareTurnRequest's
// decideTurnStartCompaction, the compaction, the persist and its broadcasts)
// runs in Go's runner. Thread A compacts at turn start, then sends once more
// under the threshold (the wire ratio and thrash state the first turn left
// in Node's tables decide that second turn); thread U never reaches the
// threshold. The broadcasts in order, every row with its parent and depth,
// the summary request and the turn requests are the same in node and go
// modes (contract/testdata/r7a-presend.golden.txt, recorded in node mode).
func TestCtTurnPresendCompaction(t *testing.T) {
	c := newClient(t)
	ctSandboxHome(t, c)
	// The history (and so presend) is Go's only with the activity context off; an earlier
	// activity test leaves Node's activity store up for the rest of the run.
	ctActivityOff(t, c)
	llm := ctLLM(t)
	// custom (openai-chat) is a type the Go server builds the summary model for.
	model := b6Provider(t, c, "custom", llm.URL+"/v1", "mock-r7a", map[string]any{"apiFormat": "openai-chat"})
	const window = 200000
	b6WindowModel(t, c, model, window)
	ws := wsDial(t, "/ws/threads")
	r := &c4Rec{t: t, labels: map[string]string{}}
	isSummary := func(q *mockllm.Request) bool {
		return q.Stream && strings.Contains(q.LastUserText(), "full conversation to compact")
	}
	turnOf := func(text string) func(q *mockllm.Request) bool {
		return func(q *mockllm.Request) bool {
			return q.Stream && !isSummary(q) && strings.Contains(q.LastUserText(), text)
		}
	}
	seed := func(tid, tag string, near bool) {
		for i := 0; i < 5; i++ {
			text := fmt.Sprintf("ct-r7a-%s-seed-%d hello", tag, i)
			reply := mockllm.Reply{Text: fmt.Sprintf("ct-r7a-%s-reply-%d", tag, i) + c5Pad}
			if i == 4 && near {
				reply.Usage = &mockllm.Usage{Input: 190000, Output: 20}
			}
			llm.Once(turnOf(text), reply)
			evs := turnEvents(t, ws, generate(t, ws, tid, model, text+c5Pad), tid)
			if indexOf(evs, 0, isType("generation_completed")) < 0 {
				t.Fatalf("seed %s %d did not complete; types %v", tag, i, evTypes(evs))
			}
		}
	}
	compactedTokens := map[float64]bool{}
	events := func(label string, evs []map[string]any) {
		for i, ev := range evs {
			typ := str(ev["type"])
			data, _ := ev["data"].(map[string]any)
			switch typ {
			case "thread_generating":
				r.line("%s event %s %v", label, typ, data["isGenerating"])
			case "generation_completed":
				r.line("%s event %s", label, typ)
			case "context_compaction_started":
				r.line("%s event %s %s", label, typ, c4JSON(map[string]any{"messageCount": data["messageCount"], "duringMultiTurn": data["duringMultiTurn"]}))
			case "context_compacted":
				c4Tokens(t, data["originalTokens"])
				if data["success"] == true {
					compactedTokens[c4Tokens(t, data["compactedTokens"])] = true
				}
				keys := make([]string, 0, len(data))
				for k := range data {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				r.line("%s event %s count=%v success=%v keys=%v", label, typ, data["compactedMessageCount"], data["success"], keys)
			case "context_usage_update":
				if i > 0 && str(evs[i-1]["type"]) == "context_compacted" {
					r.line("%s event %s window=%v", label, typ, data["contextWindow"])
				}
			case "message_updated":
				if dig(data, "metadata", "isCompacted") == true {
					keys := make([]string, 0, len(data))
					for k := range data {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					r.line("%s event %s %s isCompacted keys=%v", label, typ, r.label(str(data["id"])), keys)
				}
			case "message_added":
				parent := "-"
				if p := str(data["parentId"]); p != "" {
					parent = r.label(p)
				}
				extra := ""
				if dig(data, "metadata", "isCompactionIndicator") == true {
					extra = " " + c4JSON(c4NormAll(dig(data, "message", "parts")))
				}
				r.line("%s event %s %s %s parent=%s depth=%v%s", label, typ, r.label(str(data["id"])), str(dig(data, "message", "role")), parent, data["depth"], extra)
			}
		}
	}
	rows := func(label, tid string) {
		msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
		for _, m := range msgs {
			id := r.label(str(dig(m, "id")))
			parent := "-"
			if p := str(dig(m, "parentId")); p != "" {
				parent = r.label(p)
			}
			meta, _ := dig(m, "metadata").(map[string]any)
			head := fmt.Sprintf("%s row %s %s parent=%s depth=%v", label, id, str(dig(m, "message", "role")), parent, dig(m, "depth"))
			switch {
			case meta["isCompactionIndicator"] == true:
				var ids []string
				raw, _ := meta["compactedMessageIds"].([]any)
				for _, x := range raw {
					ids = append(ids, r.label(str(x)))
				}
				orig := c4Tokens(t, meta["originalTokens"])
				comp := c4Tokens(t, meta["compactedTokens"])
				if !compactedTokens[comp] {
					t.Fatalf("indicator compactedTokens %v was not broadcast (%v)", comp, compactedTokens)
				}
				r.line("%s indicator count=%v ids=%v orig>comp=%v summary=%q text=%s", head, meta["compactedMessageCount"], ids, orig > comp,
					c4Norm(str(meta["compactionSummary"])), c4JSON(c4NormAll(dig(m, "message", "parts"))))
			case meta["isCompacted"] == true:
				r.line("%s compacted", head)
			default:
				r.line("%s", head)
			}
		}
	}
	// body records a request: its messages but the system prompt (the date
	// context moves it), and every other field, tools by hash.
	body := func(label string, q *mockllm.Request) {
		var b map[string]any
		if err := json.Unmarshal(q.Body, &b); err != nil {
			t.Fatalf("%s body: %v", label, err)
		}
		var msgs []any
		raw, _ := b["messages"].([]any)
		for _, m := range raw {
			if dig(m, "role") == "system" {
				continue
			}
			msgs = append(msgs, c4NormAll(m))
		}
		b["messages"] = msgs
		if tools, ok := b["tools"]; ok {
			sum := sha256.Sum256(mustJSON(tools))
			b["tools"] = fmt.Sprintf("<%d tools %s>", len(tools.([]any)), hex.EncodeToString(sum[:6]))
		}
		out := c5SentAt.ReplaceAllString(string(mustJSON(b)), "[Message sent-at: <time>]")
		r.line("%s request %s", label, out)
	}
	turn := func(label, tid, text, reply string, wantCompact bool) {
		before := len(llm.Requests())
		llm.Once(turnOf(text), mockllm.Reply{Text: reply})
		evs := turnEvents(t, ws, generate(t, ws, tid, model, text), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("turn %s did not complete; types %v", label, evTypes(evs))
		}
		if got := indexOf(evs, 0, isType("context_compaction_started")) >= 0; got != wantCompact {
			t.Fatalf("turn %s compacted=%v, want %v; types %v", label, got, wantCompact, evTypes(evs))
		}
		events(label, evs)
		rows(label, tid)
		found := false
		for _, q := range llm.Requests()[before:] {
			q := q
			switch {
			case isSummary(&q):
				body(label+" summary", &q)
			case turnOf(text)(&q):
				body(label+" turn", &q)
				found = true
			}
		}
		if !found {
			t.Fatalf("no %s request", label)
		}
	}

	tidA := str(ctThread(t, c, map[string]any{"model": model})["id"])
	seed(tidA, "a", true)
	llm.Once(func(q *mockllm.Request) bool {
		return isSummary(q) && strings.Contains(q.LastUserText(), "ct-r7a-a-seed-0")
	}, mockllm.Reply{Text: "## ct-r7a-summary-a"})
	turn("A1", tidA, "ct-r7a-a-go", "ct-r7a-a done", true)
	turn("A2", tidA, "ct-r7a-a-again", "ct-r7a-a again done", false)

	tidU := str(ctThread(t, c, map[string]any{"model": model})["id"])
	seed(tidU, "u", false)
	turn("U", tidU, "ct-r7a-u-go", "ct-r7a-u done", false)

	out := make([]string, len(r.lines))
	for i, l := range r.lines {
		out[i] = strings.NewReplacer(tidA, "<threadA>", tidU, "<threadU>").Replace(l)
	}
	goldenCompare(t, "r7a-presend.golden.txt", out)
	// G7 step 4.2h: Go builds the pre-send wire and agrees with Node's.
	if g7PrepareInGo() && os.Getenv("ALMA_NODE_GEN_PRESEND_COMPACT") != "1" {
		for _, tid := range []string{tidA, tidU} {
			b27Lines(t, 0, 1, "[GoPrepare] thread "+tid+": presend agrees with Go")
		}
		if got := b27Count(t, 0, "[GoPrepare] mismatch presend"); got != 0 {
			t.Errorf("%d presend mismatch(es)", got)
		}
	}
}
