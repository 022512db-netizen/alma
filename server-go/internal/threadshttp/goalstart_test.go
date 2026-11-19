package threadshttp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestGoalStartInGo (go-bridge(goal-start)): a new goal's opening turn
// sent from Go — the frame (startGoalTurn's message, source 'goal', no
// metadata, goalStart), busy and unsent outcomes, and which body models
// Go takes.
func TestGoalStartInGo(t *testing.T) {
	var frames [][]byte
	reply := struct{ sent, busy bool }{true, false}
	s := &Service{Goals: &Goals{StartTurn: func(threadID string, frame []byte) (string, bool, bool) {
		frames = append(frames, frame)
		if !reply.sent {
			return "", false, reply.busy
		}
		return "c1", true, false
	}}}
	started, ok := s.goalStartInGo("th1", "openai:gpt-x", "tests pass")
	if !started || !ok {
		t.Fatalf("started=%v ok=%v", started, ok)
	}
	var f struct {
		Type string `json:"type"`
		Data map[string]any
	}
	if err := json.Unmarshal(frames[0], &f); err != nil {
		t.Fatal(err)
	}
	want := `{"threadId":"th1","model":"openai:gpt-x","userMessage":{"role":"user","parts":[{"type":"text","text":"Work toward this goal until it holds:\n\ntests pass"}]},"source":"goal","goalStart":true}`
	if got := string(frames[0]); f.Type != "generate_response" || got != `{"type":"generate_response","data":`+want+`}` {
		t.Fatalf("frame %s", got)
	}
	reply.sent, reply.busy = false, true
	if started, ok := s.goalStartInGo("th1", "openai:gpt-x", "c"); started || !ok {
		t.Fatalf("busy: started=%v ok=%v, want false true (startGoalTurn's busy)", started, ok)
	}
	reply.busy = false
	if _, ok := s.goalStartInGo("th1", "openai:gpt-x", "c"); ok {
		t.Fatal("an unsent turn did not fall back to Node")
	}

	body := func(model any) *jsonx.Object {
		o := jsonx.NewObject()
		o.Set("condition", "c")
		o.Set("model", model)
		return o
	}
	ctx := context.Background()
	if m := s.goalOpeningModel(ctx, nil, "th1", body("openai:gpt-x")); m != "openai:gpt-x" {
		t.Fatalf("body model: %q", m)
	}
	for _, m := range []any{"gpt-x", 7.0, true} {
		if got := s.goalOpeningModel(ctx, nil, "th1", body(m)); got != "" {
			t.Fatalf("model %v taken by Go: %q", m, got)
		}
	}
	t.Setenv("ALMA_NODE_GOAL_START", "1")
	if m := s.goalOpeningModel(ctx, nil, "th1", body("openai:gpt-x")); m != "" {
		t.Fatal("the kill switch did not keep the opening turn in Node")
	}
	t.Setenv("ALMA_NODE_GOAL_START", "")
	if m := (&Service{Goals: &Goals{}}).goalOpeningModel(ctx, nil, "th1", body("openai:gpt-x")); m != "" {
		t.Fatal("without StartTurn (Go turns off) the opening turn is not Node's")
	}
	if m := (&Service{}).goalOpeningModel(ctx, nil, "th1", body("openai:gpt-x")); m != "" {
		t.Fatal("with the goal group off (ALMA_NODE_GOAL=1) the opening turn is not Node's")
	}
}
