package cronops

import (
	"os"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestG168RepeatGolden: Go's answers equal Node's, recorded by
// electron/personal/repeatedReply.golden.test.ts.
func TestG168RepeatGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/g168_repeat.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	g, _ := jsonx.AsObject(v)
	list := func(k string) []*jsonx.Object {
		var out []*jsonx.Object
		a, _ := g.Val(k).([]any)
		for _, x := range a {
			o, _ := jsonx.AsObject(x)
			out = append(out, o)
		}
		if len(out) == 0 {
			t.Fatalf("no %s", k)
		}
		return out
	}
	for _, c := range list("sentinels") {
		text, _ := c.Val("text").(string)
		if got := IsNoOutputSentinel(text); got != c.Val("out") {
			t.Errorf("IsNoOutputSentinel(%q) = %v, Node %v", text, got, c.Val("out"))
		}
	}
	for _, c := range list("pairs") {
		a, _ := c.Val("earlier").(string)
		b, _ := c.Val("later").(string)
		got, ok := IsNearDuplicateReply(a, b)
		if !ok || got != c.Val("out") {
			t.Errorf("IsNearDuplicateReply(%q, %q) = %v %v, Node %v", a, b, got, ok, c.Val("out"))
		}
	}
	for _, c := range list("paths") {
		path, _ := c.Val("path").([]any)
		id, _ := c.Val("id").(string)
		got, ok := RepeatedReply(path, id)
		want, _ := c.Val("out").(string)
		if !ok || got != want {
			t.Errorf("%v: RepeatedReply = %q %v, Node %q", c.Val("name"), got, ok, want)
		}
	}
}

// Where Go could read a row differently from V8, it leaves it to Node.
func TestG168RepeatUnsure(t *testing.T) {
	if _, ok := IsNearDuplicateReply("ΣΟΦΙΑ ΣΟΦΙΑ ΣΟΦΙΑ ΣΟΦΙΑ", "σοφια σοφια σοφια σοφια"); ok {
		t.Error("a capital sigma: want unsure")
	}
	row := func(id, role, text, at string) any {
		v, _ := jsonx.Parse([]byte(`{"id":"` + id + `","message":{"role":"` + role + `","parts":[{"type":"text","text":"` + text + `"}]},"createdAt":"` + at + `"}`))
		return v
	}
	ans := "I have finished the migration and pushed it to main."
	if _, ok := RepeatedReply([]any{row("a1", "assistant", ans, "2026-03-01 10:00:00"), row("a2", "assistant", ans, "2026-03-01T10:01:00.000Z")}, "a2"); ok {
		t.Error("a stamp that is not toISOString: want unsure")
	}
	if _, ok := RepeatedReply([]any{"x", row("a2", "assistant", ans, "2026-03-01T10:01:00.000Z")}, "a2"); ok {
		t.Error("a row that is not an object: want unsure")
	}
}
