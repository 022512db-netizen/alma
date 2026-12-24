package cronops

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestG249RecentConversation: cronService.ts recentConversation(messages,
// 8, 400) — user/assistant text only, whitespace collapsed, routine
// prompts and empty rows skipped, last 8; over 400 UTF-16 units (1600 for
// the newest reply) the start and the end stay.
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
		row("user", `{"type":"text","text":`+jsonx.MarshalString(long)+`}`),
		row("assistant", `{"type":"text","text":`+jsonx.MarshalString(long)+`}`),
		"junk",
	}
	want := "user: a b c\nuser: " + strings.Repeat("😀", 50) + " … " + strings.Repeat("😀", 150) + "\nassistant: " + long
	if got := RecentConversation(rows); got != want {
		t.Errorf("got %q", got)
	}
	question := "x" + strings.Repeat("😀", 900) + "要哪个？"
	got := RecentConversation([]any{row("assistant", `{"type":"text","text":`+jsonx.MarshalString(question)+`}`)})
	if !strings.HasSuffix(got, "😀要哪个？") || !strings.HasPrefix(got, "assistant: x😀") || strings.Contains(got, "\uFFFD") {
		t.Errorf("the newest reply's end: %q", got)
	}
	var many []any
	for i := 0; i < 30; i++ {
		many = append(many, row("user", `{"type":"text","text":"m`+string(rune('a'+i%26))+`"}`))
	}
	if got := RecentConversation(many); got != "user: mw\nuser: mx\nuser: my\nuser: mz\nuser: ma\nuser: mb\nuser: mc\nuser: md" {
		t.Errorf("last 8: %q", got)
	}
}
