package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The table is origin's shared/lib/noOutputReply.test.ts.
func TestN4NoOutputSentinel(t *testing.T) {
	for _, s := range []string{
		"(no output)", "（无输出）", "(无输出)", "（無輸出）", "(出力なし)", "(No Output)",
		`"(no output)"`, "**（无输出）**", "`(no output)`", "无输出", "Nothing to report.",
		"巡检完了，没什么新的。\n\n（无输出）",
		"I'll check the Slack tabs first.\n(no output)",
		"磁盘已满，只剩 197MB，我先清理空间，再让它继续干活。 (no output)",
		"(no output京)", "(no output dying)", "(no output Discussion)", "（无输出了）",
	} {
		if !n4IsNoOutputSentinel(s) {
			t.Errorf("not silence: %q", s)
		}
	}
	for _, s := range []string{
		"", "   ", "这个命令无输出，所以我换了一种方式查。", "无需重复操作，三分钟已到。",
		"The build ran with no output errors.", "（无输出）之后我又查了一遍，发现 3 条新消息。",
		"The linter is clean (no output from eslint)",
	} {
		if n4IsNoOutputSentinel(s) {
			t.Errorf("silence: %q", s)
		}
	}
}

func TestN4NoOutputNotice(t *testing.T) {
	mk := func(role, text, meta string) *api.Message {
		var m api.Message
		raw := `{"id":"m","message":{"id":"m","role":"` + role + `","parts":[{"type":"text","text":` + string(must(json.Marshal(text))) + `}]},"metadata":` + meta + `}`
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatal(err)
		}
		return &m
	}
	for _, c := range []struct {
		m    *api.Message
		want bool
	}{
		{mk("assistant", "（无输出）", `{"personal":{"type":"message"}}`), true},
		{mk("assistant", "（无输出）", `{"personal":{"type":"routine"}}`), true},
		{mk("assistant", "（无输出）", `{}`), false},
		{mk("user", "(no output)", `{"personal":{}}`), false},
		{mk("assistant", "Three things happened today.", `{"personal":{"type":"message"}}`), false},
	} {
		if got := n4IsNoOutputNotice(c.m); got != c.want {
			t.Errorf("%q %s: %v", c.m.Message.Parts[0].Text, c.m.Role(), got)
		}
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}
