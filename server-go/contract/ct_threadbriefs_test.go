//go:build contract

package contract

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

var mcBriefConfigShape = obj{
	"enabled": "bool", "autoTodo": "bool", "projectSuggestions": "bool",
	"minUserTurns": "number", "minNewChars": "number",
	"cluster": obj{"threads": "number", "spread": "number"},
}

var mcBriefShape = obj{
	"topic": "string", "goal": "string", "objects": arr{"string"}, "conclusions": arr{"string"},
	"followUp": "object|null",
}

// mcBriefPipeline gives the test a mock tool model (settings.toolModel) and
// restores the thread-brief config afterwards.
func mcBriefPipeline(t *testing.T, c *ctClient) *mockllm.Server {
	t.Helper()
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	mcToolModel(t, c, model)
	orig := c.get("/api/thread-briefs/config").Want(200).Obj()["config"]
	t.Cleanup(func() { c.put("/api/thread-briefs/config", orig) })
	return llm
}

// mcBodyHas matches a mock request whose raw body contains every substring.
func mcBodyHas(subs ...string) func(*mockllm.Request) bool {
	return func(r *mockllm.Request) bool {
		b := string(r.Body)
		for _, s := range subs {
			if !strings.Contains(b, s) {
				return false
			}
		}
		return true
	}
}

func mcJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

const mcBriefSystemMarker = "for a background index"

func TestThreadBriefsConfig(t *testing.T) {
	c := newClient(t)
	orig := c.get("/api/thread-briefs/config").Want(200).Obj()["config"]
	t.Cleanup(func() { c.put("/api/thread-briefs/config", orig) })

	// route: GET /api/thread-briefs/config
	got := c.get("/api/thread-briefs/config").Want(200).Obj()
	assertShape(t, "thread-briefs config", got, obj{"config": mcBriefConfigShape, "defaults": mcBriefConfigShape, "enabledAt": "string|null"})
	assertShape(t, "defaults", got["defaults"], obj{
		"enabled": true, "autoTodo": true, "projectSuggestions": true,
		"minUserTurns": float64(2), "minNewChars": float64(400),
		"cluster": obj{"threads": float64(3), "spread": float64(2)},
	})

	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	// route: PUT /api/thread-briefs/config
	// Booleans are true unless explicitly false; numbers are rounded and
	// clamped; a non-number falls back to the default.
	put := c.put("/api/thread-briefs/config", map[string]any{
		"enabled": true, "autoTodo": "no", "projectSuggestions": false,
		"minUserTurns": 0, "minNewChars": 999999,
		"cluster": map[string]any{"threads": 1, "spread": "x"},
	}).Want(200).Obj()
	want := obj{
		"enabled": true, "autoTodo": true, "projectSuggestions": false,
		"minUserTurns": float64(1), "minNewChars": float64(100000),
		"cluster": obj{"threads": float64(2), "spread": float64(2)},
	}
	assertShape(t, "PUT config", put, obj{"config": want})
	ev := ws.waitFor(mark, 10*time.Second, "thread_brief_config_changed", isType("thread_brief_config_changed"))
	assertShape(t, "thread_brief_config_changed", ev, obj{"data": want})

	// Persisted; switching on stamps enabledAt.
	got = c.get("/api/thread-briefs/config").Want(200).Obj()
	assertShape(t, "config after PUT", got, obj{"config": want, "enabledAt": "string"})

	// Upper clamps and rounding; missing fields take defaults; enabled:false.
	put = c.put("/api/thread-briefs/config", map[string]any{
		"enabled": false, "minUserTurns": 7.6, "minNewChars": -5,
		"cluster": map[string]any{"threads": 99, "spread": 99},
	}).Want(200).Obj()
	assertShape(t, "PUT config 2", put, obj{"config": obj{
		"enabled": false, "autoTodo": true, "projectSuggestions": true,
		"minUserTurns": float64(8), "minNewChars": float64(0),
		"cluster": obj{"threads": float64(50), "spread": float64(50)},
	}})

	// An empty body resets every dial to the defaults.
	put = c.put("/api/thread-briefs/config", map[string]any{}).Want(200).Obj()
	assertShape(t, "PUT empty config", put, obj{"config": mcExact(got["defaults"])})
}

func TestThreadBriefsBackfill(t *testing.T) {
	c := newClient(t)
	llm := mcBriefPipeline(t, c)
	c.put("/api/thread-briefs/config", map[string]any{"projectSuggestions": false}).Want(200)

	marker := mcToken("ctbrief")
	tid := mcToken("ctbt")
	mcImportThread(t, c, map[string]any{
		"id": tid, "title": "brief " + marker,
		"messages": mcConversation(tid+"m",
			"Help me plan the "+marker+" rollout. I will email the vendor tomorrow about pricing.",
			"Sure — here is a rollout plan with three phases.",
			"Great, let's go with phase one first.",
		),
	})
	cron := mcToken("ctbc")
	mcImportThread(t, c, map[string]any{
		"id": cron, "title": "⏰ Cron: nightly " + marker,
		"messages": mcConversation(cron+"m", "cron run "+marker),
	})
	cronMeta := mcToken("ctbm")
	mcImportThread(t, c, map[string]any{
		"id": cronMeta, "title": "meta cron " + marker, "metadata": map[string]any{"isCron": true},
		"messages": mcConversation(cronMeta+"m", "cron run "+marker),
	})

	// route: GET /api/thread-briefs/:threadId
	assertShape(t, "brief before", c.get("/api/thread-briefs/"+esc(tid)).Want(200).Obj(), obj{"brief": nil, "updatedAt": nil})
	assertShape(t, "brief of unknown thread", c.get("/api/thread-briefs/"+esc(mcToken("nope"))).Want(200).Obj(), obj{"brief": nil, "updatedAt": nil})

	brief := map[string]any{
		"topic": "Rollout plan for " + marker, "goal": "ship " + marker,
		"objects": []any{marker, "Vendor"}, "conclusions": []any{"phase one first"},
		"followUp": map[string]any{"what": "email the vendor", "quote": "I will email the vendor tomorrow"},
	}
	llm.On(mcBodyHas(mcBriefSystemMarker, "USER: Help me plan the "+marker), mockllm.Reply{Text: "```json\n" + mcJSON(brief) + "\n```"})

	// route: POST /api/thread-briefs/backfill
	for _, bad := range []any{map[string]any{}, map[string]any{"threadIds": []any{}}, map[string]any{"threadIds": "x"}} {
		r := c.post("/api/thread-briefs/backfill", bad).Want(400).Obj()
		assertShape(t, "backfill without ids", r, obj{"error": "threadIds is required"})
	}

	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	unknown := mcToken("nope")
	r := c.post("/api/thread-briefs/backfill", map[string]any{"threadIds": []any{tid, unknown, cron, cronMeta}}).Want(200).Obj()
	assertShape(t, "backfill", r, obj{
		"queued":  arr{"string"},
		"skipped": arr{obj{"threadId": "string", "reason": "string"}},
	})
	if q := r["queued"].([]any); len(q) != 1 || q[0] != tid {
		t.Fatalf("queued %v, want [%s]", q, tid)
	}
	reasons := map[string]string{}
	for _, s := range r["skipped"].([]any) {
		reasons[str(dig(s, "threadId"))] = str(dig(s, "reason"))
	}
	if reasons[unknown] != "thread not found" || reasons[cron] != "cron thread" || reasons[cronMeta] != "cron thread" {
		t.Fatalf("skipped reasons %v", reasons)
	}

	ev := ws.waitFor(mark, 30*time.Second, "thread_brief_updated", func(m map[string]any) bool {
		return m["type"] == "thread_brief_updated" && dig(m, "data", "threadId") == tid
	})
	assertShape(t, "thread_brief_updated", ev, obj{"data": obj{"threadId": tid, "brief": mcBriefShape}})
	if dig(ev, "data", "brief", "topic") != "Rollout plan for "+marker || dig(ev, "data", "brief", "followUp", "what") != "email the vendor" {
		t.Fatalf("brief %v", dig(ev, "data", "brief"))
	}
	// The follow-up tags the inbox thread 待办 and broadcasts the thread.
	upd := ws.waitFor(mark, 5*time.Second, "thread_updated (gtd todo)", func(m map[string]any) bool {
		return threadEvent("thread_updated", tid)(m) && dig(m, "data", "metadata", "gtdStatus") == "todo"
	})
	assertShape(t, "thread_updated autoTodo", upd, obj{"data": obj{"metadata": obj{"autoTodo": obj{"at": "string", "what": "email the vendor", "quote": "I will email the vendor tomorrow"}}}})
	th := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
	if dig(th, "metadata", "gtdStatus") != "todo" {
		t.Fatalf("thread metadata after follow-up %v", th["metadata"])
	}

	// The clerk saw USER/ASSISTANT lines of the conversation, non-streaming.
	var briefReq *mockllm.Request
	for _, q := range llm.RequestsOf(mockllm.KindChat) {
		if mcBodyHas(mcBriefSystemMarker, marker)(&q) {
			q := q
			briefReq = &q
		}
	}
	if briefReq == nil {
		t.Fatal("no brief request reached the tool model")
	}
	if b := string(briefReq.Body); !strings.Contains(b, "ASSISTANT: Sure") || !strings.Contains(b, "Conversation:") {
		t.Fatalf("brief prompt lacks the material: %s", b)
	}

	got := c.get("/api/thread-briefs/" + esc(tid)).Want(200).Obj()
	assertShape(t, "brief after", got, obj{"brief": mcBriefShape, "updatedAt": "string"})
	if dig(got, "brief", "goal") != "ship "+marker || dig(got, "brief", "objects", 0) != marker {
		t.Fatalf("stored brief %v", got["brief"])
	}

	// A reply without a topic is no brief: nothing is stored.
	other := mcToken("ctbo")
	mcImportThread(t, c, map[string]any{
		"id": other, "title": "no brief " + marker,
		"messages": mcConversation(other+"m", "Unparseable "+marker, "ok"),
	})
	llm.On(mcBodyHas(mcBriefSystemMarker, "USER: Unparseable "+marker), mockllm.Reply{Text: `{"topic": "", "goal": "x"}`})
	c.post("/api/thread-briefs/backfill", map[string]any{"threadIds": []any{other}}).Want(200)
	if _, ok := llm.WaitFor(30*time.Second, mcBodyHas(mcBriefSystemMarker, "USER: Unparseable "+marker)); !ok {
		t.Fatal("backfill of the second thread never reached the tool model")
	}
	time.Sleep(700 * time.Millisecond)
	assertShape(t, "brief from a topic-less reply", c.get("/api/thread-briefs/"+esc(other)).Want(200).Obj(), obj{"brief": nil, "updatedAt": nil})
}
