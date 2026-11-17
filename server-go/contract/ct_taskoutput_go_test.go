//go:build contract

package contract

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(tasks): a background Task's record reaches the Go server's copy
// (go-tasks-mirror.ts), GET /api/agents lists it while it runs, and a later
// turn's TaskOutput (block) waits for it and returns the subagent's text —
// the same in node and go modes.
func TestTaskOutputBackgroundTask(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	tag := uniq("ct-tout")
	desc := "contract bg " + tag
	subPrompt := "BGTASK " + tag
	subFinal := "BGRESULT " + tag + " one two three four five six seven eight nine ten"
	launch, wait := "call_bg_task", "call_task_output"

	llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), subPrompt) },
		mockllm.Reply{Text: subFinal, Delay: 400 * time.Millisecond})
	// The launch turn's follow-up; later requests carry its result too.
	llm.Once(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult(launch) },
		mockllm.Reply{Text: "launched " + tag})
	llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag+"-bg") }, mockllm.Reply{
		ToolCalls: []mockllm.ToolCall{{ID: launch, Name: "Task", Args: `{"description":"` + desc + `","prompt":"` + subPrompt + `","subagent_type":"general-purpose","model":"` + model + `","run_in_background":true}`}},
	})

	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	evs := turnEvents(t, ws, generate(t, ws, tid, model, tag+"-bg"), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("launch turn did not complete; types %v", evTypes(evs))
	}

	// The running task, from GET /api/agents.
	var taskID string
	deadline := time.Now().Add(10 * time.Second)
	for taskID == "" && time.Now().Before(deadline) {
		res := c.get("/api/agents").Want(200).Obj()
		running, _ := res["running"].([]any)
		for _, r := range running {
			if o, _ := r.(map[string]any); o != nil && o["description"] == desc {
				taskID = str(o["id"])
			}
		}
		if taskID == "" {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if taskID == "" {
		t.Fatalf("the background task is not among the running agents")
	}

	llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult(wait) }, mockllm.Reply{Text: "waited " + tag})
	llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag+"-wait") }, mockllm.Reply{
		ToolCalls: []mockllm.ToolCall{{ID: wait, Name: "TaskOutput", Args: `{"task_id":"` + taskID + `","block":true,"timeout":60000}`}},
	})
	evs = turnEvents(t, ws, generate(t, ws, tid, model, tag+"-wait"), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("wait turn did not complete; types %v", evTypes(evs))
	}
	var follow *mockllm.Request
	reqs := llm.RequestsOf(mockllm.KindResponses)
	if len(reqs) == 0 {
		reqs = llm.RequestsOf(mockllm.KindChat)
	}
	for i := range reqs {
		if reqs[i].HasToolResult(wait) {
			follow = &reqs[i]
		}
	}
	if follow == nil || !bytes.Contains(follow.Body, []byte(subFinal)) || !bytes.Contains(follow.Body, []byte(`completed`)) {
		var body string
		if follow != nil {
			body = string(follow.Body)
		}
		t.Fatalf("TaskOutput did not return the finished task: %s", body)
	}

	// Done: GET /api/agents/tasks/:id has its result.
	task := c.get("/api/agents/tasks/" + esc(taskID)).Want(200).Obj()
	if !strings.Contains(string(mustJSON(task)), subFinal) {
		t.Fatalf("task detail: %v", task)
	}
}
