//go:build contract

package contract

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// The scheduler itself, not run-now: a one-shot due a few seconds out fires
// on its own timer (Node's CronService, or the Go scheduler with the cron
// group on), starts its turn through Node's /ws/threads path, and leaves the
// same thread, messages, run record and broadcasts in every mode.

// ctCronDueSoon is an "at" schedule d from now, as toISOString writes it.
func ctCronDueSoon(d time.Duration) string {
	return time.Now().Add(d).UTC().Format("2006-01-02T15:04:05.000Z")
}

// ctCronFired waits for the job's single run to complete and returns it.
func ctCronFired(t *testing.T, c *ctClient, id string) map[string]any {
	t.Helper()
	var run map[string]any
	eventually(t, 60*time.Second, "the scheduled run to complete", func() bool {
		runs := c.get("/api/cron/jobs/" + esc(id) + "/runs").Want(200).Arr()
		if len(runs) == 1 && dig(runs, 0, "completedAt") != nil {
			run = runs[0].(map[string]any)
			return true
		}
		return false
	})
	assertShape(t, "scheduled run", run, cronRunShape)
	return run
}

func TestCtCronScheduledFireIsolated(t *testing.T) {
	c := newClient(t)
	cronReady(t, c)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	marker := uniq("cron-fire")
	llm.On(mockllm.MatchUserText(marker), mockllm.Reply{Text: "scheduled hi " + marker})
	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	name := uniq("ct cron fire")
	// route: POST /api/cron/jobs
	j := ctCronJob(t, c, map[string]any{
		"name": name, "scheduleType": "at", "schedule": ctCronDueSoon(3 * time.Second),
		"payload": map[string]any{"agentTurn": "please " + marker, "model": model},
	})
	id := str(j["id"])
	if dig(j, "enabled") != true || j["runCount"] != 0.0 {
		t.Fatalf("new one-shot: %v", j)
	}

	// route: GET /api/cron/jobs/:id/runs
	run := ctCronFired(t, c, id)
	if run["error"] != nil || !strings.Contains(str(run["result"]), "scheduled hi "+marker) {
		t.Fatalf("scheduled isolated run: %v", run)
	}
	// route: GET /api/cron/jobs/:id
	// A one-shot is consumed: disabled before it runs, counted once.
	job := c.get("/api/cron/jobs/" + esc(id)).Want(200).Obj()
	assertShape(t, "one-shot after its run", job, obj{"enabled": false, "runCount": 1.0, "lastRunAt": "string"})
	if !strings.Contains(str(job["lastRunResult"]), marker) {
		t.Fatalf("lastRunResult: %v", job["lastRunResult"])
	}

	// route: WS /ws/threads
	// The run's hidden thread: its user turn (the job's text, with the run's
	// correlation) and the reply, broadcast as any turn's are.
	ws.waitFor(mark, 10*time.Second, "cron_state_changed", isType("cron_state_changed"))
	user := ws.waitFor(mark, 10*time.Second, "the run's user message", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "message", "role") == "user" &&
			strings.Contains(str(dig(m, "data", "message", "parts", 0, "text")), marker)
	})
	tid := str(dig(user, "data", "threadId"))
	if tid == "" {
		t.Fatalf("user message_added without threadId: %v", user)
	}
	t.Cleanup(func() { c.del("/api/threads/" + esc(tid)) })
	if dig(user, "data", "metadata", "cronRunId") != run["id"] {
		t.Fatalf("user message cronRunId %v, run %v", dig(user, "data", "metadata"), run["id"])
	}
	ws.waitFor(mark, 10*time.Second, "the run's generation_completed", func(m map[string]any) bool {
		return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
	})
	th := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
	if str(th["title"]) != "⏰ Cron: "+name || dig(th, "metadata", "isCron") != true {
		t.Fatalf("hidden thread: title %v metadata %v", th["title"], th["metadata"])
	}
	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	if len(msgs) != 2 || !strings.Contains(assistantText(msgs[1]), "scheduled hi "+marker) {
		t.Fatalf("hidden thread messages: %v", msgs)
	}
}

func TestCtCronScheduledFireMain(t *testing.T) {
	c := newClient(t)
	cronReady(t, c)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	marker := uniq("cron-main")
	llm.On(mockllm.MatchUserText(marker), mockllm.Reply{Text: "routine says " + marker})
	th := ctThread(t, c, map[string]any{"model": model})
	conv := str(th["id"])
	// route: GET /api/threads/:id
	// Opened once, as the app does: the conversation's path is marked repaired.
	c.get("/api/threads/" + esc(conv)).Want(200)
	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	name := uniq("ct routine")
	// route: POST /api/cron/jobs
	j := ctCronJob(t, c, map[string]any{
		"name": name, "scheduleType": "at", "schedule": ctCronDueSoon(3 * time.Second), "executionMode": "main",
		"payload": map[string]any{"systemEvent": "check " + marker, "threadId": conv},
	})
	id := str(j["id"])

	// route: GET /api/cron/jobs/:id/runs
	run := ctCronFired(t, c, id)
	assertShape(t, "main run", run, obj{"error": "[Delivery Success]"})
	if str(run["result"]) != "routine says "+marker {
		t.Fatalf("main run result: %v", run)
	}

	// route: WS /ws/threads
	// The reply joins the conversation as one message from Alma, a routine
	// card naming its job and run; the work stays in a side thread.
	posted := ws.waitFor(mark, 10*time.Second, "the routine's reply in the conversation", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "threadId") == conv
	})
	assertShape(t, "posted reply", posted, obj{"data": obj{
		"message":  obj{"role": "assistant"},
		"metadata": obj{"personal": obj{"type": "routine", "jobId": id, "runId": run["id"], "title": name, "threadId": "string"}},
	}})
	side := str(dig(posted, "data", "metadata", "personal", "threadId"))
	t.Cleanup(func() { c.del("/api/threads/" + esc(side)) })
	if side == conv {
		t.Fatalf("the run worked in the conversation itself")
	}
	sth := c.get("/api/threads/" + esc(side)).Want(200).Obj()
	if str(sth["title"]) != "⏰ Cron: "+name || dig(sth, "metadata", "cronFor") != conv || dig(sth, "metadata", "isCron") != true {
		t.Fatalf("side thread: title %v metadata %v", sth["title"], sth["metadata"])
	}
	// The side thread's prompt is the routine with its instructions.
	smsgs := c.get("/api/threads/" + esc(side) + "/messages").Want(200).Arr()
	if p := str(dig(smsgs, 0, "message", "parts", 0, "text")); !strings.HasPrefix(p, "check "+marker+"\n\n[System: This is your scheduled routine \""+name+"\", running quietly") {
		t.Fatalf("side thread prompt: %q", p)
	}
	msgs := c.get("/api/threads/" + esc(conv) + "/messages").Want(200).Arr()
	if len(msgs) != 1 || assistantText(msgs[0]) != "routine says "+marker {
		t.Fatalf("conversation after the routine: %v", msgs)
	}
}
