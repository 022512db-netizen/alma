package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func exMsg(t *testing.T, role string, parts string) api.Message {
	t.Helper()
	var m api.Message
	if err := json.Unmarshal([]byte(`{"id":"m-`+role+`","message":{"role":"`+role+`","parts":`+parts+`}}`), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// Export writes the words alone, every part of each turn, or the thread
// as JSON (Discord: flydreamu2).
func TestExThreadExport(t *testing.T) {
	long := strings.Repeat("x", exToolOutputMax+5)
	tw := &api.ThreadWithMessages{
		Thread: api.Thread{ID: "th1", Title: "Fix: the build / again"},
		Messages: []api.Message{
			exMsg(t, "user", `[{"type":"text","text":"Why does it fail?"},{"type":"file","mediaType":"image/png","filename":"shot.png","url":"data:image/png;base64,AAAA"}]`),
			exMsg(t, "assistant", `[{"type":"step-start"},{"type":"reasoning","text":"Look at the log."},`+
				`{"type":"tool-Bash","toolCallId":"c1","state":"output-available","input":{"command":"make"},"output":"`+long+`"},`+
				`{"type":"tool-Read","toolCallId":"c2","state":"output-error","input":{"path":"a.md"},"errorText":"no such file"},`+
				`{"type":"text","text":"It needs `+"```"+` fixed."}]`),
		},
	}

	md, err := exRender(tw, tw.Title, exMarkdown)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(md); strings.Contains(got, "Thinking") || strings.Contains(got, "Tool:") || !strings.Contains(got, "## You\n\nWhy does it fail?") {
		t.Fatalf("plain Markdown:\n%s", got)
	}

	full, err := exRender(tw, tw.Title, exMarkdownFull)
	if err != nil {
		t.Fatal(err)
	}
	got := string(full)
	for _, want := range []string{
		"# Fix: the build / again\n",
		"## You\n\nWhy does it fail?\n\nFile: shot.png\n",
		"<details>\n<summary>Thinking</summary>\n\nLook at the log.\n\n</details>",
		"**Tool: Bash**\n\n```json\n{\n  \"command\": \"make\"\n}\n```",
		"… (5 more characters)",
		"**Tool: Read**",
		"Error:\n\n```\nno such file\n```",
		"It needs ``` fixed.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("full Markdown lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "AAAA") {
		t.Fatal("a data: URL was written out")
	}

	js, err := exRender(tw, tw.Title, exJSON)
	if err != nil {
		t.Fatal(err)
	}
	var back api.ThreadWithMessages
	if err := json.Unmarshal(js, &back); err != nil {
		t.Fatal(err)
	}
	if back.ID != "th1" || len(back.Messages) != 2 || len(back.Messages[1].Message.Parts) != 5 || back.Messages[1].Message.Parts[2].ToolName != "" && back.Messages[1].Message.Parts[2].Type != "tool-Bash" {
		t.Fatalf("JSON round trip: %+v", back)
	}
	if !strings.Contains(string(js), `"errorText": "no such file"`) {
		t.Fatalf("JSON lost a part's fields:\n%s", js)
	}

	for in, want := range map[string]string{
		"Fix: the build / again": "Fix the build again.md",
		"  ":                     "Conversation.md",
		"..hidden":               "hidden.md",
	} {
		if got := exFileName(in, exMarkdown); got != want {
			t.Fatalf("exFileName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := exFileName("a", exJSON); got != "a.json" {
		t.Fatalf("JSON name %q", got)
	}
}

// A fence is longer than any run of backticks in what it holds.
func TestExFence(t *testing.T) {
	if got := exFence("a ```` b", ""); !strings.HasPrefix(got, "`````\n") {
		t.Fatalf("fence %q", got)
	}
}
