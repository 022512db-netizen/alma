package cronops

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestG249RecentConversation: cronService.ts recentConversation(messages,
// 8, 400) — user/assistant text only, whitespace collapsed, routine
// prompts and empty rows skipped, clipped at 400 UTF-16 units, last 8.
func TestG249RecentConversation(t *testing.T) {
	row := func(role string, parts ...string) any {
		var ps []any
		for _, p := range parts {
			v, _ := jsonx.Parse([]byte(p))
			ps = append(ps, v)
		}
		m := jsonx.NewObject()
		m.Set("role", role)
		m.Set("parts", ps)
		r := jsonx.NewObject()
		r.Set("message", m)
		return r
	}
	long := strings.Repeat("😀", 201) // 402 units
	rows := []any{
		row("user", `{"type":"text","text":"  a\n\tb  "}`, `{"type":"file","url":"x"}`, `{"type":"text","text":"c"}`),
		row("system", `{"type":"text","text":"s"}`),
		row("assistant", `{"type":"text","text":"[System Event - CronJob \"x\"] run"}`),
		row("assistant", `{"type":"text","text":3}`),
		row("assistant", `{"type":"text","text":`+jsonx.MarshalString(long)+`}`),
		"junk",
	}
	want := "user: a b c\nassistant: " + strings.Repeat("😀", 200) + "…"
	if got := RecentConversation(rows); got != want {
		t.Errorf("got %q", got)
	}
	var many []any
	for i := 0; i < 30; i++ {
		many = append(many, row("user", `{"type":"text","text":"m`+string(rune('a'+i%26))+`"}`))
	}
	if got := RecentConversation(many); got != "user: mw\nuser: mx\nuser: my\nuser: mz\nuser: ma\nuser: mb\nuser: mc\nuser: md" {
		t.Errorf("last 8: %q", got)
	}
}
