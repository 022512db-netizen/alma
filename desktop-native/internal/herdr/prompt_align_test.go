package herdr

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// askPreviewCall is the AskUserQuestion call from a real Claude Code
// session (testdata/ask_preview/tool_use.jsonl: the transcript line, trimmed
// to its tool_use), as the chat carries it.
func askPreviewCall(t *testing.T) ToolCall {
	t.Helper()
	b, err := os.ReadFile("testdata/ask_preview/tool_use.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var line struct {
		Message struct {
			Content []struct {
				ID    string         `json:"id"`
				Name  string         `json:"name"`
				Input map[string]any `json:"input"`
			} `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal(b, &line); err != nil {
		t.Fatal(err)
	}
	u := line.Message.Content[0]
	return ToolCall{ID: u.ID, Name: u.Name, Input: u.Input}
}

func labels(p *PendingPrompt) []string {
	out := make([]string, len(p.Options))
	for i, o := range p.Options {
		out[i] = o.Label
	}
	return out
}

// A question with a preview beside its choices: the preview runs into the
// rows and the question is read from its last line only. The transcript's
// call has the question, header, choices and their meaning word for word.
func TestAlignPromptTakesTheTranscriptsWords(t *testing.T) {
	screen, err := os.ReadFile("testdata/ask_preview/screen.txt")
	if err != nil {
		t.Fatal(err)
	}
	raw := ParsePrompt(string(screen))
	if raw == nil {
		t.Fatal("no prompt read off the screen")
	}
	call := askPreviewCall(t)
	p := AlignPrompt(raw, []ToolCall{{ID: "toolu_x", Name: "Bash", Input: map[string]any{"command": "ls"}}, call})

	q := call.Input["questions"].([]any)[0].(map[string]any)
	if p.Question == nil || *p.Question != q["question"] {
		t.Errorf("question = %v", p.Question)
	}
	if p.Header == nil || *p.Header != "Skill code" {
		t.Errorf("header = %v", p.Header)
	}
	want := []string{"Skills as functions (Recommended)", "Read skills in run_code", "One-step skill load", "Type something.", "Chat about this"}
	if got := labels(p); !reflect.DeepEqual(got, want) {
		t.Errorf("labels = %q, want %q", got, want)
	}
	if !strings.HasPrefix(p.Options[0].Detail, "A skill can include a code.js.") || p.Options[3].Detail != "" {
		t.Errorf("details = %q / %q", p.Options[0].Detail, p.Options[3].Detail)
	}
	if p.Context != nil {
		t.Errorf("context = %+v, want none (it was the panel)", p.Context)
	}
	// The screen still says where the cursor is, and which row is free text.
	if p.Cursor != 0 || !p.IsFreeText(3) {
		t.Errorf("cursor = %d, free text = %v", p.Cursor, p.IsFreeText(3))
	}
	// The read itself is left as it was.
	if raw.Header != nil || raw.Options[0].Detail != "" {
		t.Error("AlignPrompt changed the prompt it was given")
	}

	// The cursor moves and the preview with it: still the same question.
	moved := strings.Replace(strings.Replace(string(screen), "❯ 1.", "  1.", 1), "  2. Read", "❯ 2. Read", 1)
	m := AlignPrompt(ParsePrompt(moved), []ToolCall{call})
	if m.Cursor != 1 || !IsSameQuestion(m, p) {
		t.Errorf("moved: cursor %d, same %v", m.Cursor, IsSameQuestion(m, p))
	}
}

// Of several questions, the one whose choices are on screen.
func TestAlignPromptPicksTheQuestionOnScreen(t *testing.T) {
	screen := "Dark mode?\n❯ 1. Follow the system      x\n  2. Always dark     y\n  3. Type something."
	var input map[string]any
	_ = json.Unmarshal([]byte(`{"questions":[
	  {"question":"Home?","header":"Home","options":[{"label":"A"},{"label":"B"}]},
	  {"question":"Dark mode?","header":"Dark mode","multiSelect":false,"options":[{"label":"Follow the system"},{"label":"Always dark"}]}]}`), &input)
	p := AlignPrompt(ParsePrompt(screen), []ToolCall{{ID: "t1", Name: "AskUserQuestion", Input: input}})
	if p.Header == nil || *p.Header != "Dark mode" {
		t.Errorf("header = %v", p.Header)
	}
	if got, want := labels(p), []string{"Follow the system", "Always dark", "Type something."}; !reflect.DeepEqual(got, want) {
		t.Errorf("labels = %q", got)
	}
}

// A question the transcript doesn't hold stays as the screen has it.
func TestAlignPromptUnrelatedCallLeavesTheScreen(t *testing.T) {
	screen := "Do you want to proceed?\n❯ 1. Yes\n  2. No"
	raw := ParsePrompt(screen)
	p := AlignPrompt(raw, []ToolCall{askPreviewCall(t)})
	if !SamePrompt(p, raw) || p.Header != nil {
		t.Errorf("got %+v", p)
	}
	if AlignPrompt(nil, nil) != nil {
		t.Error("nil in, not nil out")
	}
}

// A command waiting for permission takes the whole command from its call.
func TestAlignPromptPermissionTakesTheWholeCommand(t *testing.T) {
	screen := strings.Join([]string{
		"──────────────────────────────────────────",
		" Bash command",
		" Clone it",
		"╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌",
		" │ cd ~/magpie-wt/ && git clone -q https://gi",
		" │ plugins-rr && git log",
		"╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌",
		"",
		" Do you want to proceed?",
		" ❯ 1. Yes",
		"   2. No",
	}, "\n")
	raw := ParsePrompt(screen)
	if raw == nil || raw.Context == nil {
		t.Fatalf("read %+v", raw)
	}
	whole := "cd ~/magpie-wt/ && git clone -q https://github.com/a/plugins plugins-rr && git log --oneline -1"
	p := AlignPrompt(raw, []ToolCall{
		{Name: "Bash", Input: map[string]any{"command": whole, "description": "Clone plugins repo"}},
		{Name: "Bash", Input: map[string]any{"command": "ls -la"}},
	})
	if p.Context == nil || p.Context.Command == nil || *p.Context.Command != whole {
		t.Fatalf("context = %+v", p.Context)
	}
	if !reflect.DeepEqual(p.Context.Detail, []string{"Clone plugins repo"}) || p.Context.Title != "Bash command" {
		t.Errorf("context = %+v", p.Context)
	}
	if *raw.Context.Command == whole {
		t.Error("AlignPrompt changed the prompt it was given")
	}
}

// The calls still waiting are the last turn's tool calls with no result.
func TestPendingCalls(t *testing.T) {
	items := []ChatItem{
		{ID: "1", Kind: KindTool, Tool: &ToolCall{ID: "a", Name: "Bash", Done: true}},
		{ID: "2", Kind: KindAssistant, Text: "hi"},
		{ID: "3", Kind: KindTool, Tool: &ToolCall{ID: "b", Name: "AskUserQuestion"}},
	}
	got := PendingCalls(items)
	if len(got) != 1 || got[0].ID != "b" {
		t.Errorf("got %+v", got)
	}
}
