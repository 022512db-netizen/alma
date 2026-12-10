package threadshttp

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// g259Esc spells JSON text with escapes: each %XXXX becomes a backslash-u
// escape of that code unit and each ~ a backslash (built at run time, so no
// tool along the way turns a written pair into its character).
func g259Esc(s string) string {
	s = strings.ReplaceAll(s, "~", `\`)
	return strings.ReplaceAll(s, "%", `\`+"u")
}

func TestG259LoneSurrogateEscape(t *testing.T) {
	for s, want := range map[string]bool{
		`"plain"`:                false,
		`"%d83d%de00"`:           false,
		`"%D83D%DE00 x"`:         false,
		`"a~~ud800"`:             false,
		`"~~%d83d%de00"`:         false,
		`"%00e9~n"`:              false,
		`"%d83d%de00%d83c%df89"`: false,
		`"%d8`:                   false,
		`"%d800"`:                true,
		`"%dc00"`:                true,
		`"%d83d x"`:              true,
		`"%d83d%0041"`:           true,
		`"%d83d%d83d%de00"`:      true,
		`"%d83d%de00%de00"`:      true,
		`"~~%d800"`:              true,
		`"~UD800"`:               true,
		`"%d83d%de00%d83d"`:      true,
		`"x%d83d`:                true,
	} {
		if got := loneSurrogateEscape(g259Esc(s)); got != want {
			t.Errorf("%s: %v", g259Esc(s), got)
		}
	}
	t.Setenv("ALMA_NODE_SURROGATE_PAIRS", "1")
	if !loneSurrogateEscape(g259Esc(`"%d83d%de00"`)) {
		t.Error("kill switch: a pair must count")
	}
}

// A row holding an escaped pair is read in Go, decoded as JSON.parse
// decodes it; a lone surrogate is still Node's.
func TestG259GetThreadWithEscapedPair(t *testing.T) {
	db, reg, log := setupB22(t, nil)
	settled(t, db)
	exec(t, db, `UPDATE chat_messages SET message = ?, metadata = ? WHERE id = 'a'`,
		g259Esc(`{"id":"a","role":"assistant","parts":[{"type":"text","text":"hi %d83d%de00"}]}`), g259Esc(`{"note":"%d83c%df89"}`))
	var raw string
	if err := db.QueryRow(`SELECT message FROM chat_messages WHERE id = 'a'`).Scan(&raw); err != nil || !strings.Contains(raw, `\`+"ud83d") {
		t.Fatalf("fixture not escaped: %s %v", raw, err)
	}
	got := routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	msgs := got.Val("messages").([]any)
	a := msgs[1].(*jsonx.Object)
	grin, party := string(rune(0x1F600)), string(rune(0x1F389))
	if m := js(a.Val("message")); m != `{"id":"a","role":"assistant","parts":[{"type":"text","text":"hi `+grin+`"}]}` {
		t.Fatalf("message = %s", m)
	}
	if m := js(a.Val("metadata")); m != `{"note":"`+party+`","slotId":"a","depth":0,"versionIndex":0,"versionCount":1}` {
		t.Fatalf("metadata = %s", m)
	}
	if len(*log) != 0 {
		t.Fatalf("broadcasts = %v", *log)
	}

	db, reg, _ = setupB22(t, nil)
	settled(t, db)
	exec(t, db, `UPDATE chat_messages SET message = ? WHERE id = 'a'`, g259Esc(`{"role":"assistant","parts":[{"type":"text","text":"%d83d x"}]}`))
	t.Setenv("ALMA_NODE_GET_LONE_SURROGATE", "1")
	isDefer(t, reg, "GET", "/api/threads/t", "")
}
