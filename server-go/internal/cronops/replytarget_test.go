package cronops

import (
	"os"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestG169ReplyTargetGolden: Go's answers equal Node's, recorded by
// electron/personal/replyTarget.golden.test.ts.
func TestG169ReplyTargetGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/g169_reply_target.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	g, _ := jsonx.AsObject(v)
	targets, _ := g.Val("targets").([]any)
	latest, _ := g.Val("latest").([]any)
	if len(targets) < 100 || len(latest) < 5 {
		t.Fatalf("golden too small: %d %d", len(targets), len(latest))
	}
	quoted := 0
	for _, x := range targets {
		c, _ := jsonx.AsObject(x)
		path, _ := c.Val("path").([]any)
		opts, _ := jsonx.AsObject(c.Val("opts"))
		to, _ := opts.Val("to").(string)
		before, _ := opts.Val("before").(string)
		got, err := PickReplyTargetTo(path, "thread-1", to, before, jsonx.Truthy(opts.Val("always")))
		if err != nil {
			t.Errorf("%v %s: %v", c.Val("name"), jsonx.Marshal(opts), err)
			continue
		}
		want := "null"
		if c.Val("out") != nil {
			want = string(jsonx.Marshal(c.Val("out")))
			quoted++
		}
		gotS := "null"
		if got != nil {
			gotS = string(jsonx.Marshal(got))
		}
		if gotS != want {
			t.Errorf("%v %s: Go %s, Node %s", c.Val("name"), jsonx.Marshal(opts), gotS, want)
		}
	}
	if quoted == 0 {
		t.Error("no case quotes anything")
	}
	for _, x := range latest {
		c, _ := jsonx.AsObject(x)
		path, _ := c.Val("path").([]any)
		got, ok := LatestUserText(path)
		want, _ := c.Val("out").(string)
		if !ok || got != want {
			t.Errorf("%v: LatestUserText = %q %v, Node %q", c.Val("name"), got, ok, want)
		}
	}
	if _, ok := LatestUserText([]any{"x"}); ok {
		t.Error("a row that is not an object: want unsure")
	}
	if _, err := PickReplyTargetTo([]any{nil}, "t", "u1", "", true); err == nil {
		t.Error("a row that is not an object: want defer")
	}
}
