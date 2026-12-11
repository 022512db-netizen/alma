package threads

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/genreg"
)

// G220: the idle driver enters a chat channel's plain send; with Node up,
// and for any other branch, the send stays Node's.
func TestG220ChannelEntry(t *testing.T) {
	no := false
	provider := func(string) (string, bool, error) { return "openai", true, nil }
	idle := entryInputs{decision: genreg.DecisionTurn, plugins: &no, provider: provider, branches: true}
	up := entryInputs{decision: genreg.DecisionTurn, plugins: &no, provider: provider}
	const send = `{"type":"generate_response","data":{"threadId":"t","model":"p:m","userMessage":{"role":"user","parts":[{"type":"text","text":"hi"}]}`
	for _, c := range []struct {
		name, msg string
		in        entryInputs
		want      string
	}{
		{"telegram", send + `,"source":"telegram","ephemeralContext":"[System: x]"}}`, idle, ""},
		{"telegram group", send + `,"source":"telegram-group"}}`, idle, ""},
		{"discord", send + `,"source":"discord","ephemeralContext":"ctx"}}`, idle, ""},
		{"weixin", send + `,"source":"weixin"}}`, idle, ""},
		{"feishu", send + `,"source":"feishu","ephemeralContext":"[quoted]"}}`, idle, ""}, // G224
		{"lark", send + `,"source":"lark"}}`, idle, ""},
		{"raft", send + `,"source":"raft","ephemeralContext":"[System: r]"}}`, idle, ""}, // G284
		{"feishu, Node up", send + `,"source":"feishu"}}`, up, "source"},
		{"team", send + `,"source":"team"}}`, idle, "source"},
		{"object context", send + `,"source":"telegram","ephemeralContext":{"a":1}}}`, idle, "ephemeral turn"},
		{"retry", `{"type":"generate_response","data":{"threadId":"t","model":"p:m","retryOfMessageId":"a1","source":"telegram"}}`, idle, "source"},
		{"Node up", send + `,"source":"telegram"}}`, up, "source"},
	} {
		if got := entryFallback([]byte(c.msg), c.in); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if IdleSource([]byte(`"discord"`)) != "discord" || IdleSource([]byte(`"feishu"`)) != "feishu" || IdleSource([]byte(`"raft"`)) != "raft" || IdleSource([]byte(`"cron"`)) != "cron" {
		t.Error("IdleSource")
	}
	t.Setenv("ALMA_NODE_IDLE_RAFT", "1")
	if IdleSource([]byte(`"raft"`)) != "" {
		t.Error("G284 kill switch")
	}
	t.Setenv("ALMA_NODE_IDLE_FEISHU", "1")
	if IdleSource([]byte(`"lark"`)) != "" || IdleSource([]byte(`"discord"`)) != "discord" {
		t.Error("G224 kill switch")
	}
	t.Setenv("ALMA_NODE_IDLE_CHANNEL", "1")
	if got := entryFallback([]byte(send+`,"source":"telegram"}}`), idle); got != "source" {
		t.Errorf("kill switch: %q", got)
	}
	if IdleSource([]byte(`"telegram"`)) != "" {
		t.Error("kill switch: IdleSource")
	}
}
