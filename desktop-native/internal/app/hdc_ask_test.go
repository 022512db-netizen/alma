package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func hdcAskCall(result string, isErr bool, qs ...string) *herdr.ToolCall {
	var questions []any
	for _, q := range qs {
		questions = append(questions, map[string]any{"question": q, "header": "h", "options": []any{map[string]any{"label": "个人（你本人）"}, map[string]any{"label": "SSL.com eSigner (Recommended)"}}})
	}
	return &herdr.ToolCall{ID: "toolu_1", Name: "AskUserQuestion", Input: map[string]any{"questions": questions}, Result: result, HasResult: result != "", Done: result != "", IsError: isErr}
}

// As Claude Code 2.1 answers a call of two questions.
func TestHdcAskAnswers(t *testing.T) {
	q1 := `Windows 代码签名证书要以谁的身份购买？（CA 会核验，签名里显示的"发布者"名称也是它。）`
	q2 := "选哪家？"
	got := hdcAskAnswers(`Your questions have been answered: "`+q1+`"="个人（你本人）", "`+q2+`"="SSL.com eSigner (Recommended)". You can now continue with these answers in mind.`, []string{q1, q2})
	if got[q1] != "个人（你本人）" || got[q2] != "SSL.com eSigner (Recommended)" || len(got) != 2 {
		t.Fatalf("%q", got)
	}
	// Notes after one, a question left unanswered, the other sentence.
	got = hdcAskAnswers(`The user answered: "`+q1+`"="Type: 公司 \"A\"" notes: 先别买, "`+q2+`"=(no option selected) notes: 再看看. Read the answers carefully`, []string{q1, q2})
	if got[q1] != `Type: 公司 \"A\"` || len(got) != 1 {
		t.Fatalf("%q", got)
	}
}

func TestHdcAskPart(t *testing.T) {
	waiting := hdcAskPart(hdcAskCall("", false, "Q"))
	if waiting == nil || waiting.State != "input-available" || len(waiting.Output) != 0 {
		t.Fatalf("waiting: %+v", waiting)
	}
	done := hdcAskPart(hdcAskCall(`Your questions have been answered: "Q"="个人（你本人）". You can now continue with these answers in mind.`, false, "Q"))
	var out struct{ Answers map[string]string }
	if done == nil || done.State != "output-available" || json.Unmarshal(done.Output, &out) != nil || out.Answers["Q"] != "个人（你本人）" {
		t.Fatalf("done: %+v", done)
	}
	if p := hdcAskPart(hdcAskCall("The user doesn't want to proceed with this tool use.", true, "Q")); p == nil || p.State != "output-error" {
		t.Fatalf("declined: %+v", p)
	}
	if p := hdcAskPart(hdcAskCall("The user did not answer the questions.", false, "Q")); p == nil || p.State != "output-available" {
		t.Fatalf("unanswered: %+v", p)
	}
	// Words of no known answer: the plain tool card.
	if p := hdcAskPart(hdcAskCall("something else", false, "Q")); p != nil {
		t.Fatalf("unknown: %+v", p)
	}
	if hdcIsStep(herdr.ChatItem{Kind: herdr.KindTool, Tool: hdcAskCall("", false, "Q")}) {
		t.Fatal("a question folds into the steps")
	}
}
