package threadshttp

import (
	"encoding/json"
	"testing"
)

// TestGoalContinueInGo (go-bridge(goal-continue)): which continuations Go
// starts itself, the frame it sends, and when Node's goal-continue op does.
func TestGoalContinueInGo(t *testing.T) {
	var frames [][]byte
	reply := struct{ sent, busy bool }{true, false}
	s := &Service{Goals: &Goals{StartTurn: func(threadID string, frame []byte) (string, bool, bool) {
		frames = append(frames, frame)
		if !reply.sent {
			return "", false, reply.busy
		}
		return "c1", true, false
	}}}
	if !s.goalContinueInGo("th1", "openai:gpt-x", "keep going", "tests pass") {
		t.Fatal("a prefixed model was not started from Go")
	}
	var f struct {
		Type string `json:"type"`
		Data struct {
			ThreadID    string `json:"threadId"`
			Model       string `json:"model"`
			UserMessage struct {
				Role  string `json:"role"`
				Parts []struct{ Type, Text string }
			} `json:"userMessage"`
			Source       string         `json:"source"`
			Meta         map[string]any `json:"userMessageMetadata"`
			GoalContinue bool           `json:"goalContinue"`
		} `json:"data"`
	}
	if err := json.Unmarshal(frames[0], &f); err != nil {
		t.Fatal(err)
	}
	d := f.Data
	if f.Type != "generate_response" || d.ThreadID != "th1" || d.Model != "openai:gpt-x" || d.Source != "goal" || !d.GoalContinue ||
		d.UserMessage.Role != "user" || len(d.UserMessage.Parts) != 1 || d.UserMessage.Parts[0].Type != "text" || d.UserMessage.Parts[0].Text != "keep going" ||
		d.Meta["almaGoalTurn"] != true || d.Meta["goalCondition"] != "tests pass" || len(d.Meta) != 2 {
		t.Fatalf("frame %s", frames[0])
	}
	// Busy: handled (dropped, as continueGoal's threadBusy drops it).
	reply.sent, reply.busy = false, true
	if !s.goalContinueInGo("th1", "openai:gpt-x", "g", "c") {
		t.Fatal("a busy thread fell back to Node")
	}
	// Not sent: Node's op.
	reply.busy = false
	if s.goalContinueInGo("th1", "openai:gpt-x", "g", "c") {
		t.Fatal("an unsent turn did not fall back to Node")
	}
	n := len(frames)
	for _, m := range []any{nil, "", "gpt-x", 7.0} {
		if s.goalContinueInGo("th1", m, "g", "c") {
			t.Fatalf("model %v did not fall back to Node", m)
		}
	}
	if len(frames) != n {
		t.Fatal("a Node fallback sent a frame")
	}
	t.Setenv("ALMA_NODE_GOAL_CONTINUE", "1")
	if s.goalContinueInGo("th1", "openai:gpt-x", "g", "c") || len(frames) != n {
		t.Fatal("the kill switch did not keep the continuation in Node")
	}
	t.Setenv("ALMA_NODE_GOAL_CONTINUE", "")
	if (&Service{Goals: &Goals{}}).goalContinueInGo("th1", "openai:gpt-x", "g", "c") {
		t.Fatal("without StartTurn (Go turns off) the continuation is not Node's")
	}
}
