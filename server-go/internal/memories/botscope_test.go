package memories

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Each bot's semantic memories are its own: a search for one agent never
// returns another's, and a search with no botId is unchanged (all of them).
func TestSearchScopedToBot(t *testing.T) {
	e := ssetup(t)
	alma := e.add(t, `{"content":"owner likes tea","threadId":"t1"}`)
	d := e.add(t, `{"content":"owner likes teal","threadId":"t2","metadata":{"botId":"bot_d"}}`)
	x := e.add(t, `{"content":"owner likes teak","threadId":"t3","metadata":{"botId":"bot_x"}}`)
	ids := func(body string) string {
		got := resultIDs(e.search(t, body))
		sort.Strings(got)
		return strings.Join(got, ",")
	}
	sorted := func(s ...string) string { sort.Strings(s); return strings.Join(s, ",") }
	if got := ids(`{"query":"owner","rewriteQuery":false,"threshold":0}`); got != sorted(alma, d, x) {
		t.Fatalf("unscoped: %s", got)
	}
	if got := ids(`{"query":"owner","rewriteQuery":false,"threshold":0,"botId":"bot_d"}`); got != d {
		t.Fatalf("bot_d: %s", got)
	}
	if got := ids(`{"query":"owner","rewriteQuery":false,"threshold":0,"botId":"alma"}`); got != alma {
		t.Fatalf("alma: %s", got)
	}
	// An empty botId is falsy, as in Node: no scope.
	if got := ids(`{"query":"owner","rewriteQuery":false,"threshold":0,"botId":""}`); got != sorted(alma, d, x) {
		t.Fatalf("empty botId: %s", got)
	}
	// limit is applied after the scope, not before.
	if got := ids(`{"query":"owner","rewriteQuery":false,"threshold":0,"limit":1,"botId":"bot_x"}`); got != x {
		t.Fatalf("limit 1 bot_x: %s", got)
	}
}

func TestSleepBotID(t *testing.T) {
	for raw, want := range map[string]string{
		`null`:              "",
		`{}`:                "",
		`{"botId":"alma"}`:  "",
		`{"botId":"bot_d"}`: "bot_d",
		`{"tags":["x"]}`:    "",
	} {
		v, err := jsonx.Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if got := sleepBotID(&sleepMemory{metadata: v}); got != want {
			t.Errorf("%s: %q", raw, got)
		}
	}
}

// A bot's people facts go to its own people/<name>.md, never elsewhere.
func TestAppendBotPerson(t *testing.T) {
	dir := t.TempDir()
	if err := appendBotPerson(dir, "@Alice", "likes tea"); err != nil {
		t.Fatal(err)
	}
	if err := appendBotPerson(dir, "alice", "moved to Kyoto"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "people", "alice.md"))
	if err != nil || string(raw) != "likes tea\nmoved to Kyoto\n" {
		t.Fatalf("%q %v", raw, err)
	}
	for _, bad := range []string{"", "..", "../x", `a\b`} {
		if appendBotPerson(dir, bad, "x") == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
