//go:build contract

package contract

import (
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B86b: a dispatched run's conclusion reaches the main conversation — the
// turn's end (thread event) → the agent → a notice posted there. In go
// mode this crosses the bridge both ways (Node's events to Go, Go's notice
// back to Node), so it is the path where two owners would show.
func TestCtPersonalRunReportsToMain(t *testing.T) {
	c := newClient(t)
	main := ctPersonalMain(t, c)
	ctPersonalSettings(t, c, map[string]any{"reportResults": true, "dailyBudgetUsd": nil})

	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	task := "Check the flights " + uniq("task")
	llm.On(mockllm.MatchUserText(task), mockllm.Reply{Text: "Done: the 9:40 flight is still on time."})
	run := c.post("/api/personal/dispatch", map[string]any{"task": task, "title": uniq("ct report"), "model": model, "sourceThreadId": main}).Want(200).Obj()
	runID, thread := str(run["id"]), str(run["threadId"])
	t.Cleanup(func() { c.del("/api/threads/" + esc(thread)) })

	eventually(t, 30*time.Second, "run report in the main thread", func() bool {
		for _, m := range c.get("/api/threads/" + esc(main) + "/messages").Want(200).Arr() {
			if dig(m, "metadata", "personal", "runId") == runID && dig(m, "message", "role") == "assistant" {
				return true
			}
		}
		return false
	})
	done := c.get("/api/personal/runs/" + esc(runID)).Want(200).Obj()
	assertShape(t, "run done", done, obj{"status": "done", "completedAt": "string", "summary": "string"})
}
