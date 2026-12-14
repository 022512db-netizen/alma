package turns

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai"
)

func steerTexts(msgs []ai.ModelMessage) []string {
	var out []string
	for _, m := range msgs {
		b, _ := m.MarshalJSON()
		out = append(out, string(b))
	}
	return out
}

// A message sent to a running subagent goes in before its next step and
// stays where it arrived at every step after (Discord: SongRenShuo).
func TestSubagentControlSteerAndStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	live, end := beginSubagentLive("task-1", "thread-1", cancel)
	defer end()

	step0 := []ai.ModelMessage{ai.UserMessage("do the release notes")}
	if out, steered := live.apply(step0); steered || len(out) != 1 {
		t.Fatalf("nothing sent: steered=%v len=%d", steered, len(out))
	}
	if !ControlSubagent("send", "task-1", "the user says: no release this time") {
		t.Fatal("send: run not held")
	}
	step1 := append(append([]ai.ModelMessage{}, step0...), ai.UserMessage("a"), ai.UserMessage("b"))
	out, steered := live.apply(step1)
	if !steered || len(out) != 4 {
		t.Fatalf("step 1: steered=%v len=%d", steered, len(out))
	}
	got := steerTexts(out)
	if !strings.Contains(got[3], "no release this time") || !strings.Contains(got[3], "sent while you were working") {
		t.Fatalf("step 1: the message is not last: %v", got)
	}
	step2 := append(append([]ai.ModelMessage{}, step1...), ai.UserMessage("c"))
	out, _ = live.apply(step2)
	got = steerTexts(out)
	if len(out) != 5 || !strings.Contains(got[3], "no release this time") || !strings.Contains(got[4], `"c"`) {
		t.Fatalf("step 2: the message moved: %v", got)
	}

	if ids := LiveSubagents(); len(ids) != 1 || ids[0] != "task-1" {
		t.Fatalf("live: %v", ids)
	}
	if ControlSubagent("send", "nope", "x") {
		t.Fatal("an unknown run was held")
	}
	if !ControlSubagent("stop", "task-1", "") || ctx.Err() == nil {
		t.Fatal("stop did not cancel the run")
	}
	end()
	if len(LiveSubagents()) != 0 {
		t.Fatal("ended run still live")
	}
}

// Stopping a conversation ends the runs it started, and only those
// (Discord: 周一凡).
func TestStopThreadSubagents(t *testing.T) {
	a, cancelA := context.WithCancel(context.Background())
	b, cancelB := context.WithCancel(context.Background())
	o, cancelO := context.WithCancel(context.Background())
	_, endA := beginSubagentLive("a", "t1", cancelA)
	defer endA()
	_, endB := beginSubagentLive("b", "t1", cancelB)
	defer endB()
	_, endO := beginSubagentLive("o", "t2", cancelO)
	defer endO()
	if ids := StopThreadSubagents("t1"); len(ids) != 2 || ids[0] != "a" || ids[1] != "b" {
		t.Fatalf("stopped %v", ids)
	}
	if a.Err() == nil || b.Err() == nil {
		t.Fatal("a run of the thread kept going")
	}
	if o.Err() != nil {
		t.Fatal("another thread's run was stopped")
	}
	if ids := StopThreadSubagents(""); ids != nil {
		t.Fatalf("no thread stopped %v", ids)
	}
}

func TestSubagentControlLiveMetaAndActivity(t *testing.T) {
	oldNow := subagentControlNow
	t.Cleanup(func() { subagentControlNow = oldNow })
	cur := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)
	subagentControlNow = func() time.Time { return cur }

	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, end := beginSubagentLive("meta-1", "t1", cancel)
	defer end()

	cur = cur.Add(45 * time.Second)
	NoteSubagentActivity("meta-1")

	meta := LiveSubagentMeta()
	m, ok := meta["meta-1"]
	if !ok || m.StartedAt != "2026-12-15T02:00:00.000Z" || m.LastActivityAt != "2026-12-15T02:00:45.000Z" {
		t.Fatalf("meta = %+v", meta)
	}

	req := httptest.NewRequest(http.MethodPost, SubagentControlPath, strings.NewReader(`{"op":"list"}`))
	w := httptest.NewRecorder()
	ServeSubagentControl(w, req)
	var body struct {
		IDs      []string                    `json:"ids"`
		Activity map[string]SubagentLiveMeta `json:"activity"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.IDs) != 1 || body.IDs[0] != "meta-1" || body.Activity["meta-1"] != m {
		t.Fatalf("control list = %+v", body)
	}
}
