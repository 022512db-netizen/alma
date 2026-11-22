//go:build contract

package contract

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G10: the cron scheduler's ops (server-go/internal/cronops) — what the Go
// scheduler used to ask Node's goCronOp over /__alma_go/cron. Every mode
// must give the same answers: a date with no offset is V8's (date-only
// forms UTC, a date-time local), a run's hidden thread lands in the default
// project, the run's reply is read back, a routine asked from the personal
// main conversation quotes the request, and an interval's live phase
// reaches the date reference's projected due times.

func TestCtCronOpsG10Dates(t *testing.T) {
	c := newClient(t)
	cronReady(t, c)
	local := func(y, m, d, h, mi, s int) time.Time { return time.Date(y, time.Month(m), d, h, mi, s, 0, time.Local) }
	cases := []struct {
		schedule string
		want     time.Time
	}{
		{"2099-03-05", time.Date(2099, 3, 5, 0, 0, 0, 0, time.UTC)},
		{"2099-04", time.Date(2099, 4, 1, 0, 0, 0, 0, time.UTC)},
		{"2099-03-05T10:15", local(2099, 3, 5, 10, 15, 0)},
		{"2099-03-05 10:15:30", local(2099, 3, 5, 10, 15, 30)},
		{"2099-03-05T10:15:30.25", local(2099, 3, 5, 10, 15, 30).Add(250 * time.Millisecond)},
	}
	ids := map[string]string{}
	for _, cs := range cases {
		// route: POST /api/cron/jobs
		j := ctCronJob(t, c, map[string]any{"name": uniq("ct g10 date"), "scheduleType": "at", "schedule": cs.schedule, "payload": map[string]any{"agentTurn": "x"}})
		ids[str(j["id"])] = cs.schedule
	}
	// route: GET /api/cron/jobs
	seen := 0
	for _, v := range c.get("/api/cron/jobs").Want(200).Arr() {
		j := v.(map[string]any)
		sch, ok := ids[str(j["id"])]
		if !ok {
			continue
		}
		seen++
		var want time.Time
		for _, cs := range cases {
			if cs.schedule == sch {
				want = cs.want
			}
		}
		if got := str(j["nextRunAt"]); got != want.UTC().Format("2006-01-02T15:04:05.000Z") {
			t.Errorf("at %q: nextRunAt %q, want %s (local zone %s)", sch, got, want.UTC().Format(time.RFC3339Nano), time.Local)
		}
	}
	if seen != len(cases) {
		t.Fatalf("GET /api/cron/jobs listed %d of %d jobs", seen, len(cases))
	}
}

func TestCtCronOpsG10Phases(t *testing.T) {
	c := newClient(t)
	cronReady(t, c)
	before := time.Now()
	// route: POST /api/cron/jobs
	j := ctCronJob(t, c, map[string]any{"name": uniq("ct g10 every"), "scheduleType": "every", "schedule": "12h", "payload": map[string]any{"agentTurn": "x"}})
	id := str(j["id"])
	day := before.UTC().Format("2006-01-02")
	end := before.UTC().Add(48 * time.Hour).Format("2006-01-02")
	uri := "alma://date/" + day + ".." + end + "~UTC"
	// route: GET /api/refs/resolve
	// The interval's phase is the scheduler's (Node's, or Go's read back):
	// its due times are projected from the armed timer, 12 h apart.
	var due []string
	eventually(t, 10*time.Second, "the interval's projected due times", func() bool {
		// A fresh threadId each time keeps the resolve cache out of it.
		r := c.get("/api/refs/resolve?uri=" + esc(uri) + "&threadId=" + esc(uniq("g10-nocache"))).Want(200).Obj()
		due = due[:0]
		for _, v := range dig(r, "payload", "scheduledTasks").([]any) {
			if dig(v, "id") == id {
				due = append(due, str(dig(v, "dueAt")))
			}
		}
		for _, e := range dig(r, "payload", "scheduleErrors").([]any) {
			if dig(e, "id") == id && strings.Contains(str(dig(e, "error")), "No matching live interval phase") {
				return false
			}
		}
		return len(due) > 0
	})
	first, err := time.Parse(time.RFC3339Nano, due[0])
	if err != nil {
		t.Fatalf("dueAt %q: %v", due[0], err)
	}
	if d := first.Sub(before); d < 12*time.Hour-time.Second || d > 12*time.Hour+30*time.Second {
		t.Fatalf("first projected tick %s is %s after the job was added", due[0], d)
	}
	if len(due) > 1 {
		second, _ := time.Parse(time.RFC3339Nano, due[1])
		if second.Sub(first) != 12*time.Hour {
			t.Fatalf("projected ticks %v are not 12 h apart", due)
		}
	}
}

func TestCtCronOpsG10ReplyTo(t *testing.T) {
	c := newClient(t)
	cronReady(t, c)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	marker := uniq("g10-quote")
	llm.On(mockllm.MatchUserText(marker), mockllm.Reply{Text: "noted " + marker})
	main := ctPersonalMain(t, c)
	ws := wsDial(t, "/ws/threads")
	turnEvents(t, ws, generate(t, ws, main, model, "## remind me   about "+marker+"\n- tomorrow"), main)
	msgs := c.get("/api/threads/" + esc(main) + "/messages").Want(200).Arr()
	var user, reply string
	for _, m := range msgs {
		switch dig(m, "message", "role") {
		case "user":
			user = str(dig(m, "id"))
		case "assistant":
			reply = str(dig(m, "id"))
		}
	}
	if user == "" || reply == "" {
		t.Fatalf("main conversation after the turn: %v", msgs)
	}
	add := func(src any) map[string]any {
		p := map[string]any{"agentTurn": "remind " + marker, "sourceThreadId": main, "replyTo": map[string]any{"messageId": "forged"}}
		if src != nil {
			p["sourceMessageId"] = src
		}
		// route: POST /api/cron/jobs
		return ctCronJob(t, c, map[string]any{"name": uniq("ct g10 quote"), "scheduleType": "every", "schedule": "1h", "enabled": false, "payload": p})
	}
	want := map[string]any{"messageId": user, "threadId": main, "role": "user", "excerpt": "remind me about " + marker + " tomorrow"}
	for _, src := range []any{reply, nil, 7.0} {
		j := add(src)
		if got := dig(j, "payload", "replyTo"); !reflect.DeepEqual(got, want) {
			t.Errorf("sourceMessageId %v: replyTo %v, want %v", src, got, want)
		}
		if _, ok := j["payload"].(map[string]any)["sourceMessageId"]; ok {
			t.Errorf("sourceMessageId %v kept in the payload", src)
		}
	}
	// Asked from the request itself: nothing before it to quote.
	if j := add(user); dig(j, "payload", "replyTo") != nil {
		t.Errorf("sourceMessageId = the request: replyTo %v", dig(j, "payload", "replyTo"))
	}
	// Not the main conversation: no quote.
	other := str(ctThread(t, c, nil)["id"])
	j := ctCronJob(t, c, map[string]any{"name": uniq("ct g10 quote"), "scheduleType": "every", "schedule": "1h", "enabled": false,
		"payload": map[string]any{"agentTurn": "x", "sourceThreadId": other, "sourceMessageId": reply}})
	if dig(j, "payload", "replyTo") != nil {
		t.Errorf("another conversation: replyTo %v", dig(j, "payload", "replyTo"))
	}
}

func TestCtCronOpsG10ThreadWorkspace(t *testing.T) {
	c := newClient(t)
	cronReady(t, c)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	dir, err := os.MkdirTemp("", "ct-g10-ws-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	wsID := str(ctWorkspace(t, c, dir)["id"])
	ctPatchSettingsUndo(t, c, map[string]any{"general": map[string]any{"defaultWorkspaceId": wsID}})
	marker := uniq("g10-ws")
	call := "call_" + strings.ReplaceAll(marker, "-", "_")
	llm.On(func(r *mockllm.Request) bool { return r.IsGeneration() && r.HasToolResult(call) }, mockllm.Reply{Text: "all done " + marker})
	llm.On(mockllm.MatchUserText(marker), mockllm.Reply{Text: "I'll look.",
		ToolCalls: []mockllm.ToolCall{{ID: call, Name: "Bash", Args: `{"command":"echo g10","description":"contract test"}`}}})
	ws := wsDial(t, "/ws/threads")
	name := uniq("ct g10 ws")
	j := ctCronJob(t, c, map[string]any{"name": name, "scheduleType": "every", "schedule": "1h", "enabled": false,
		"payload": map[string]any{"agentTurn": "please " + marker, "model": model}})
	id := str(j["id"])
	mark := ws.mark()
	// route: POST /api/cron/jobs/:id/run
	c.post("/api/cron/jobs/"+esc(id)+"/run", nil).Want(200)
	user := ws.waitFor(mark, 30*time.Second, "the run's user message", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "message", "role") == "user" &&
			strings.Contains(str(dig(m, "data", "message", "parts", 0, "text")), marker)
	})
	tid := str(dig(user, "data", "threadId"))
	t.Cleanup(func() { c.del("/api/threads/" + esc(tid)) })
	var run map[string]any
	eventually(t, 60*time.Second, "the run to complete", func() bool {
		runs := c.get("/api/cron/jobs/" + esc(id) + "/runs").Want(200).Arr()
		if len(runs) == 1 && dig(runs, 0, "completedAt") != nil {
			run = runs[0].(map[string]any)
			return true
		}
		return false
	})
	// The run's result is the whole reply's text, the narration before the
	// tool call included.
	if run["error"] != nil || str(run["result"]) != "I'll look.\nall done "+marker {
		t.Fatalf("run: %q", run)
	}
	th := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
	if th["workspaceId"] != wsID || str(th["title"]) != "⏰ Cron: "+name || dig(th, "metadata", "isCron") != true {
		t.Fatalf("hidden thread: workspace %v (want %s) title %v metadata %v", th["workspaceId"], wsID, th["title"], th["metadata"])
	}
}
