//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(compaction) C9: a compaction whose summary model only Node builds
// (here a plugin provider's, set as the compaction model) still runs in Go —
// the selection, the prompt, the retry, the result — and hands Node only the
// model call (/__alma_go/compact/summarize). Thread A compacts at turn start
// with a summary; thread B's summary calls fail (the turn goes on
// uncompacted); thread M compacts by hand. Every summary request must reach
// the mock through the plugin's own fetch (its marker header). The
// broadcasts, rows, summariser transcripts and the next requests are the same
// in node and go modes (contract/testdata/c9-callback.golden.txt, recorded in
// node mode). ALMA_NODE_COMPACT_CALLBACK=1 keeps the compaction in Node.

const c9PluginMain = `export async function activate(context) {
  const d = context.providers.register({
    id: 'sum', name: 'C9 Summary', authType: 'api_key', sdkType: 'openai-compatible',
    async isAuthenticated() { return true; },
    async getModels() { return [{ id: 'mock-c9-sum', name: 'Mock C9', capabilities: { streaming: true } }]; },
    async getSDKConfig() {
      return {
        apiKey: 'c9-key', baseURL: 'BASEURL',
        fetch: (url, init) => {
          const h = new Headers(init && init.headers);
          h.set('x-c9-plugin-fetch', 'yes');
          return globalThis.fetch(url, { ...init, headers: h });
        },
      };
    },
  });
  return { dispose() { d.dispose(); } };
}
`

func c9InGo() bool {
	// go-proxy turns every Go route off: Node compacts there.
	return ctServer() == "go" && os.Getenv("ALMA_NODE_COMPACT_CALLBACK") != "1" && os.Getenv("ALMA_NODE_COMPACT") != "1"
}

func TestC9CompactionSummaryCallback(t *testing.T) {
	c := newClient(t)
	ctSandboxHome(t, c)
	llm := ctLLM(t)
	model := b6Provider(t, c, "custom", llm.URL+"/v1", "mock-c9", map[string]any{"apiFormat": "openai-chat"})
	const window = 200000
	b6WindowModel(t, c, model, window)

	pid := ctPluginID("ct-c9")
	ctInstallPlugin(t, c, pid, map[string]any{"type": "provider", "permissions": []any{"providers:manage"}},
		strings.ReplaceAll(c9PluginMain, "BASEURL", llm.URL+"/v1"))
	sumModel := "plugin:" + pid + ":sum:mock-c9-sum"
	eventually(t, 15*time.Second, "plugin provider listed", func() bool {
		return strings.Contains(string(c.get("/api/providers").Body), "plugin:"+pid+":sum")
	})
	c.put("/api/settings", map[string]any{"chat": map[string]any{"autoCompact": map[string]any{"summaryModel": sumModel}}}).Want(200)
	t.Cleanup(func() {
		c.put("/api/settings", map[string]any{"chat": map[string]any{"autoCompact": map[string]any{"summaryModel": ""}}})
	})

	ws := wsDial(t, "/ws/threads")
	r := &c4Rec{t: t, labels: map[string]string{}}
	isSummary := func(q *mockllm.Request) bool {
		return q.Stream && strings.Contains(q.LastUserText(), "full conversation to compact")
	}
	summaryOf := func(tag string) func(q *mockllm.Request) bool {
		return func(q *mockllm.Request) bool {
			return isSummary(q) && strings.Contains(q.LastUserText(), "ct-c9-"+tag+"-seed-0")
		}
	}
	from := 0
	if b24HasLog(t) {
		from = len(b24Log(t))
	}
	turn := func(tid, text string, reply mockllm.Reply) []map[string]any {
		llm.Once(func(q *mockllm.Request) bool {
			return q.Stream && !isSummary(q) && strings.Contains(q.LastUserText(), text)
		}, reply)
		evs := turnEvents(t, ws, generate(t, ws, tid, model, text+c5Pad), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("turn %q did not complete; types %v", text, evTypes(evs))
		}
		return evs
	}
	seed := func(tid, tag string, near bool) {
		for i := 0; i < 5; i++ {
			reply := mockllm.Reply{Text: fmt.Sprintf("ct-c9-%s-reply-%d", tag, i) + c5Pad}
			if near && i == 4 {
				reply.Usage = &mockllm.Usage{Input: 190000, Output: 20}
			}
			turn(tid, fmt.Sprintf("ct-c9-%s-seed-%d hello", tag, i), reply)
		}
	}
	compactedTokens := map[float64]bool{}
	record := func(label, tag, tid string, evs []map[string]any, next string) {
		for _, ev := range evs {
			if ev["type"] == "context_compacted" && dig(ev, "data", "success") == true {
				compactedTokens[c4Tokens(t, dig(ev, "data", "compactedTokens"))] = true
			}
		}
		r.line("thread %s", label)
		r.events(evs, window)
		r.rows(c, tid, compactedTokens)
		n := 0
		for _, q := range llm.Requests() {
			q := q
			if !summaryOf(tag)(&q) {
				continue
			}
			n++
			if q.Model != "mock-c9-sum" || q.Header.Get("X-C9-Plugin-Fetch") != "yes" {
				t.Errorf("%s summary call went to %q (plugin fetch %q), not through the plugin", label, q.Model, q.Header.Get("X-C9-Plugin-Fetch"))
			}
			r.line("summary request %s %s", label, c4Norm(c5SentAt.ReplaceAllString(q.LastUserText(), "[Message sent-at: <time>]")))
		}
		if n == 0 {
			t.Fatalf("%s: the summary model was never asked", label)
		}
		for _, q := range llm.Requests() {
			q := q
			if isSummary(&q) || !q.Stream || !strings.Contains(q.LastUserText(), next) {
				continue
			}
			var body map[string]any
			if err := json.Unmarshal(q.Body, &body); err != nil {
				t.Fatalf("%s body: %v", label, err)
			}
			var msgs []any
			raw, _ := body["messages"].([]any)
			for _, m := range raw {
				if dig(m, "role") != "system" {
					msgs = append(msgs, c4NormAll(m))
				}
			}
			pretty, _ := json.MarshalIndent(msgs, "", "  ")
			r.line("request %s %s", label, pretty)
		}
	}
	turnStart := func(label, tag string) string {
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		seed(tid, tag, true)
		next := "ct-c9-" + tag + "-go"
		evs := turn(tid, next, mockllm.Reply{Text: "ct-c9-" + tag + " done"})
		if indexOf(evs, 0, isType("context_compaction_started")) < 0 {
			t.Fatalf("turn %s did not compact; types %v", label, evTypes(evs))
		}
		record(label, tag, tid, evs, next)
		return tid
	}

	llm.Once(summaryOf("a"), mockllm.Reply{Text: "## ct-c9-summary-a"})
	tidA := turnStart("A", "a")

	llm.On(summaryOf("b"), mockllm.Reply{Status: 400, ErrorMessage: "ct-c9 summary refused"})
	tidB := turnStart("B", "b")

	// M: a manual compaction on the same plugin summary model.
	tidM := str(ctThread(t, c, map[string]any{"model": model})["id"])
	seed(tidM, "m", false)
	llm.Once(summaryOf("m"), mockllm.Reply{Text: "## ct-c9-summary-m"})
	mark := ws.mark()
	ans := c.post("/api/threads/"+esc(tidM)+"/compact", map[string]any{}).Want(200).Obj()
	if ans["success"] != true {
		t.Fatalf("compact M: %v", ans)
	}
	// The compaction's gauge follows its context_compacted. A seed turn's end
	// gauge is sent from an async lookup and can land after mark, so waiting
	// for any context_usage_update of M can return before the compaction's
	// broadcasts arrive (it did on a loaded host).
	ws.waitFor(mark, 10*time.Second, "context_compacted", func(m map[string]any) bool {
		return m["type"] == "context_compacted" && dig(m, "data", "threadId") == tidM
	})
	at := mark
	for i, m := range ws.since(mark) {
		if m["type"] == "context_compacted" && dig(m, "data", "threadId") == tidM {
			at = mark + i + 1
			break
		}
	}
	ws.waitFor(at, 10*time.Second, "context_usage_update", func(m map[string]any) bool {
		return m["type"] == "context_usage_update" && dig(m, "data", "threadId") == tidM
	})
	var evs []map[string]any
	for _, m := range ws.since(mark) {
		if dig(m, "data", "threadId") == tidM || dig(m, "data", "id") == tidM {
			evs = append(evs, m)
		}
	}
	saved, _ := ans["savedTokens"].(float64)
	r.line("answer M success=%v compactedCount=%v saved>0=%v", ans["success"], ans["compactedCount"], saved > 0)
	turn(tidM, "ct-c9-m-next", mockllm.Reply{Text: "ct-c9-m done"})
	record("M", "m", tidM, evs, "ct-c9-m-next")

	if b24HasLog(t) {
		log := b24Log(t)[from:]
		for _, tid := range []string{tidA, tidB, tidM} {
			got := strings.Count(log, "[compactcallback] thread "+tid+":")
			if c9InGo() && got == 0 {
				t.Errorf("thread %s: Go did not run the compaction", tid)
			}
			if !c9InGo() && got != 0 {
				t.Errorf("thread %s: Go ran the compaction with it kept in Node", tid)
			}
		}
	}

	out := make([]string, len(r.lines))
	for i, l := range r.lines {
		out[i] = strings.NewReplacer(tidA, "<threadA>", tidB, "<threadB>", tidM, "<threadM>", pid, "<plugin>").Replace(l)
	}
	goldenCompare(t, "c9-callback.golden.txt", out)
}
