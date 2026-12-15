package dingtalk

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestAnswerTextSkipsNestedSubagentParts(t *testing.T) {
	raw := `[
		{"type":"text","text":"Subagent note","parentToolCallId":"tc_1"},
		{"type":"tool-AttemptCompletion","parentToolCallId":"tc_1","output":{"result":"Subagent done"}},
		{"type":"text","text":"Main DingTalk answer."}
	]`
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got := AnswerText(v.([]any)); got != "Main DingTalk answer." {
		t.Fatalf("got %q, want %q", got, "Main DingTalk answer.")
	}
}
