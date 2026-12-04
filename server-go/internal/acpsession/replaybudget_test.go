package acpsession

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/provider"
)

func rbUser(text string) ai.ModelMessage {
	return ai.ModelMessage{Role: "user", Parts: []ai.ModelPart{ai.TextPart(text)}}
}
func rbCall(id string, input any) ai.ModelMessage {
	return ai.ModelMessage{Role: "assistant", Parts: []ai.ModelPart{{Type: "tool-call", ToolCallID: id, ToolName: "Read", Input: input}}}
}
func rbResult(id, value string) ai.ModelMessage {
	return ai.ModelMessage{Role: "tool", Parts: []ai.ModelPart{{Type: "tool-result", ToolCallID: id, ToolName: "Read", Output: &provider.ToolResultOutput{Type: "text", Value: value}}}}
}
func rbTokens(ms []ai.ModelMessage) int {
	n := 0
	for _, m := range ms {
		n += messageTokens(m)
	}
	return n
}
func rbThread(turns, resultChars int) []ai.ModelMessage {
	ms := []ai.ModelMessage{ai.SystemMessage("You are Alma.")}
	for i := range turns {
		s := strconv.Itoa(i)
		ms = append(ms, rbUser("step "+s), rbCall("c"+s, map[string]any{"file_path": "/f" + s}), rbResult("c"+s, strings.Repeat("x", resultChars)),
			ai.ModelMessage{Role: "assistant", Parts: []ai.ModelPart{ai.TextPart("done " + s)}})
	}
	return append(ms, rbUser("and now the next thing"))
}

func TestReplayFits(t *testing.T) {
	ms := rbThread(3, 100)
	r := BoundReplayMessages(ms, 100_000, 0)
	if r.Changed || r.OmittedMessages != 0 || &r.Messages[0] != &ms[0] {
		t.Fatalf("%+v", r)
	}
	if ReplayBudgetTokens(0) != 100_000 || ReplayBudgetTokens(1_000_000) != 500_000 {
		t.Fatal("budget")
	}
}

func TestReplayClipsWithinBudget(t *testing.T) {
	ms := rbThread(60, 200_000)
	maxT := ReplayBudgetTokens(200_000)
	if rbTokens(ms) <= maxT*10 {
		t.Fatal("thread too small")
	}
	r := BoundReplayMessages(ms, maxT, 0)
	if rbTokens(r.Messages) > maxT || r.ClippedParts == 0 {
		t.Fatalf("tokens %d clipped %d", rbTokens(r.Messages), r.ClippedParts)
	}
	if !reflect.DeepEqual(r.Messages[0], ms[0]) || !reflect.DeepEqual(r.Messages[len(r.Messages)-1], ms[len(ms)-1]) {
		t.Fatal("ends changed")
	}
}

func TestReplayOmitsOldestAtUserBoundary(t *testing.T) {
	ms := rbThread(400, 50_000)
	r := BoundReplayMessages(ms, 20_000, 0)
	if r.OmittedMessages == 0 || rbTokens(r.Messages) > 20_000 || r.Messages[0].Role != "system" {
		t.Fatalf("%d %d", r.OmittedMessages, rbTokens(r.Messages))
	}
	if n := r.Messages[1]; n.Role != "user" || !strings.Contains(n.Content, strconv.Itoa(r.OmittedMessages)+" earliest messages") {
		t.Fatalf("note %+v", n)
	}
	if r.Messages[2].Role != "user" {
		t.Fatal("kept history does not start at a user message")
	}
	calls := map[string]bool{}
	for _, m := range r.Messages {
		for _, p := range m.Parts {
			if p.Type == "tool-call" {
				calls[p.ToolCallID] = true
			}
			if p.Type == "tool-result" && !calls[p.ToolCallID] {
				t.Fatalf("orphan result %s", p.ToolCallID)
			}
		}
	}
	if !reflect.DeepEqual(r.Messages[len(r.Messages)-1], ms[len(ms)-1]) {
		t.Fatal("last changed")
	}
}

func TestReplayKeepsLatestUser(t *testing.T) {
	huge := strings.Repeat("y", 100_000)
	ms := []ai.ModelMessage{rbUser("old"), rbResult("c0", strings.Repeat("z", 100_000)), rbUser(huge)}
	r := BoundReplayMessages(ms, 1_000, 0)
	last := r.Messages[len(r.Messages)-1]
	if last.Parts[0].Text != huge {
		t.Fatal("latest user clipped")
	}
}

func TestReplayAttachmentNote(t *testing.T) {
	ms := []ai.ModelMessage{
		{Role: "user", Parts: []ai.ModelPart{{Type: "file", MediaType: "image/png", Data: strings.Repeat("A", 400_000)}}},
		{Role: "assistant", Parts: []ai.ModelPart{ai.TextPart("nice picture")}},
		rbUser("what next"),
	}
	r := BoundReplayMessages(ms, 10_000, 0)
	if want := []ai.ModelPart{ai.TextPart("[image/png attachment left out of this replay]")}; !reflect.DeepEqual(r.Messages[0].Parts, want) {
		t.Fatalf("%+v", r.Messages[0].Parts)
	}
}

func TestClipTextUTF16(t *testing.T) {
	s := strings.Repeat("长", 20)
	got := clipText(s, 10)
	if got != strings.Repeat("长", 7)+"\n…[10 characters left out]…\n"+strings.Repeat("长", 3) {
		t.Fatal(got)
	}
	if EstimateTokens("hello world") != 3 || EstimateTokens("长长长") != 2 {
		t.Fatal("estimate")
	}
}

// agy keeps only the first ~192 KB of a prompt, whatever the window: a 481 KB
// replay lost its tail, the newest question (Discord: watsonldac, tovelo).
func TestReplayAgyByteBudget(t *testing.T) {
	var ms []ai.ModelMessage
	for i := range 40 {
		s := strconv.Itoa(i)
		ms = append(ms, rbUser("第 "+s+" 个问题"), rbCall("c"+s, map[string]any{"command": "qm status " + s}), rbResult("c"+s, strings.Repeat("日志输出", 1000)),
			ai.ModelMessage{Role: "assistant", Parts: []ai.ModelPart{ai.TextPart("第 " + s + " 轮的结论")}})
	}
	ms = append(ms, rbUser("哪个插件好用？"))
	bytesOf := func(list []ai.ModelMessage) int {
		n := 0
		for _, m := range list {
			n += messageBytes(m)
		}
		return n
	}
	if bytesOf(ms) < 400_000 {
		t.Fatalf("thread too small: %d", bytesOf(ms))
	}
	maxT := ReplayBudgetTokens(1_000_000)
	if r := BoundReplayMessagesWithin(ms, maxT, 0, 0); r.Changed {
		t.Fatal("token budget alone should let it through")
	}
	sys := strings.Repeat("你是 Alma。", 2000)
	maxB := ReplayBudgetBytes(IsAgyCommand("/opt/homebrew/bin/agy"), sys)
	if maxB != ReplayAgyPromptBytes-len(sys) {
		t.Fatalf("maxBytes %d", maxB)
	}
	r := BoundReplayMessagesWithin(ms, maxT, maxB, 0)
	if bytesOf(r.Messages) > maxB || r.OmittedMessages == 0 {
		t.Fatalf("bytes %d omitted %d", bytesOf(r.Messages), r.OmittedMessages)
	}
	if !reflect.DeepEqual(r.Messages[len(r.Messages)-1], ms[len(ms)-1]) {
		t.Fatal("latest user message changed")
	}
	all := ""
	for _, m := range r.Messages {
		all += m.Content
		for _, p := range m.Parts {
			all += p.Text
		}
	}
	if !strings.Contains(all, "第 39 轮的结论") || strings.Contains(all, "第 0 个问题") {
		t.Fatal("kept the wrong end")
	}
	if ReplayBudgetBytes(false, "x") != 0 || ReplayBudgetBytes(true, strings.Repeat("x", 500_000)) != 16_000 {
		t.Fatal("budget bytes")
	}
	if !IsAgyCommand("agy-acp") || IsAgyCommand("claude-code-acp") {
		t.Fatal("IsAgyCommand")
	}
}
