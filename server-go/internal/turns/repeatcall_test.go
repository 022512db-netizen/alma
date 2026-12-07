package turns

import (
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
)

func bashPart(id, cmd, stdout string, ms int) ai.UIMessagePart {
	return ai.UIMessagePart{
		Type: "tool-Bash", ToolCallID: id, State: ai.ToolStateOutputAvailable,
		Input:  map[string]any{"command": cmd},
		Output: map[string]any{"stdout": stdout, "exitCode": 0, "durationMs": ms},
	}
}

func TestRepeatGuard(t *testing.T) {
	var g repeatGuard
	var parts []ai.UIMessagePart
	for i := 0; i < repeatCallMax-1; i++ {
		parts = append(parts, bashPart("c"+strconv.Itoa(i), "rm -f out.txt", "", 10+i))
		if err := g.check(parts); err != nil {
			t.Fatalf("stopped after %d", i+1)
		}
	}
	// The same snapshot again (a later stream event): nothing counted twice.
	if err := g.check(parts); err != nil {
		t.Fatal("recounted")
	}
	// Across an auto-continue: a new stream's parts only.
	err := g.check([]ai.UIMessagePart{bashPart("next", "rm -f out.txt", "", 3)})
	if err == nil || err.Name != "RepeatedToolCallError" || !strings.Contains(err.Message, "same Bash call") {
		t.Fatalf("%+v", err)
	}
	if strings.ContainsAny(err.Message, "0123456789") {
		t.Fatal("digits in", err.Message)
	}
}

func TestRepeatGuardLeavesChangingResultsAlone(t *testing.T) {
	var g repeatGuard
	var parts []ai.UIMessagePart
	for i := 0; i < repeatCallMax*2; i++ {
		// Polling whose output moves on.
		parts = append(parts, bashPart("p"+strconv.Itoa(i), "gh run view", "step "+strconv.Itoa(i), 5))
		// Unfinished calls never count.
		parts = append(parts, ai.UIMessagePart{Type: "tool-Bash", ToolCallID: "s" + strconv.Itoa(i), State: "input-available", Input: map[string]any{"command": "ls"}})
	}
	if err := g.check(parts); err != nil {
		t.Fatal(err)
	}
	// Another call in between breaks the run.
	g = repeatGuard{}
	parts = nil
	for i := 0; i < repeatCallMax*2; i++ {
		cmd := "rm -f out.txt"
		if i%(repeatCallMax-1) == 0 {
			cmd = "ls"
		}
		parts = append(parts, bashPart("r"+strconv.Itoa(i), cmd, "", 1))
	}
	if err := g.check(parts); err != nil {
		t.Fatal(err)
	}
}

func TestHasFinishedStep(t *testing.T) {
	text := ai.UIMessagePart{Type: "text", Text: "Writing the file now"}
	streaming := ai.UIMessagePart{Type: "tool-Write", ToolCallID: "w", State: "input-streaming"}
	if hasFinishedStep([]ai.UIMessagePart{text, streaming}) {
		t.Fatal("a half-written reply is no step")
	}
	if !hasFinishedStep([]ai.UIMessagePart{text, bashPart("b", "ls", "", 1)}) {
		t.Fatal("a finished call is a step")
	}
	failed := ai.UIMessagePart{Type: "tool-Write", ToolCallID: "w", State: ai.ToolStateOutputError}
	if !hasFinishedStep([]ai.UIMessagePart{failed}) {
		t.Fatal("a failed call is a step too")
	}
}
