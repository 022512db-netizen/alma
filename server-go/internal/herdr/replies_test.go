package herdr

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestParseReplies(t *testing.T) {
	cases := []struct {
		raw  string
		want []string
	}{
		{`{"replies": ["Run the tests", "Push it"]}`, []string{"Run the tests", "Push it"}},
		{"```json\n{\"replies\": [\"好，提交吧\"]}\n```", []string{"好，提交吧"}},
		{`Sure: {"replies": ["- **Push** it.", "\"Open a PR\"", "push it", "[README](x) 更新一下。"]}`, []string{"Push it", "Open a PR", "README 更新一下"}},
		{`{"replies": ["a", "1", "", 3, "Fix it", "Ship it", "Tag it", "Drop it"]}`, []string{"Fix it", "Ship it", "Tag it"}},
		{`{"replies": []}`, nil},
		{`not json`, nil},
		{`{"suggestions": ["x y"]}`, nil},
	}
	for _, c := range cases {
		if got := ParseReplies(c.raw); !reflect.DeepEqual(got, c.want) {
			t.Errorf("ParseReplies(%q) = %q, want %q", c.raw, got, c.want)
		}
	}
}

func TestRepliesPrompt(t *testing.T) {
	p := RepliesPrompt("  修一下登录  ", "改好了。要不要我顺便把 Android 也改掉？")
	if !strings.Contains(p, "The user's last message:\n\"\"\"\n修一下登录\n\"\"\"") || !strings.Contains(p, "要不要我顺便把 Android 也改掉") {
		t.Fatalf("prompt: %s", p)
	}
	if strings.Contains(RepliesPrompt("", "done"), "user's last message") {
		t.Fatal("no ask, no ask block")
	}
	long := strings.Repeat("字", repliesReplyTail+50) + "END"
	if p := RepliesPrompt("", long); !strings.Contains(p, "…") || !strings.Contains(p, "END") {
		t.Fatal("a long reply is read from its end")
	}
}

func TestRepliesForCachesAndShares(t *testing.T) {
	var calls atomic.Int32
	gate := make(chan struct{})
	x := NewReplies(RepliesOptions{Write: func(ctx context.Context, prompt string) (string, bool, error) {
		calls.Add(1)
		<-gate
		return `{"replies": ["Push it"]}`, true, nil
	}})
	var wg sync.WaitGroup
	got := make([]RepliesResult, 3)
	for i := range got {
		wg.Add(1)
		go func(i int) { defer wg.Done(); got[i] = x.For(context.Background(), "ask", "Want me to push it?") }(i)
	}
	for calls.Load() == 0 {
	}
	close(gate)
	wg.Wait()
	for _, r := range got {
		if !r.Made || !reflect.DeepEqual(r.Replies, []string{"Push it"}) {
			t.Fatalf("got %+v", r)
		}
	}
	if r := x.For(context.Background(), "ask", "Want me to push it?"); !r.Made || calls.Load() != 1 {
		t.Fatalf("second ask: %+v, %d calls", r, calls.Load())
	}
}

func TestRepliesForReasons(t *testing.T) {
	ctx := context.Background()
	if r := NewReplies(RepliesOptions{}).For(ctx, "", "Want me to push it?"); r.Reason != "no_model" || r.Made {
		t.Fatalf("no writer: %+v", r)
	}
	off := NewReplies(RepliesOptions{On: func() bool { return false }, Write: func(context.Context, string) (string, bool, error) { return "", true, nil }})
	if r := off.For(ctx, "", "Want me to push it?"); r.Reason != "off" {
		t.Fatalf("off: %+v", r)
	}
	var calls int
	noModel := NewReplies(RepliesOptions{Write: func(context.Context, string) (string, bool, error) { calls++; return "", false, nil }})
	noModel.For(ctx, "", "Want me to push it?")
	if r := noModel.For(ctx, "", "Want me to push it?"); r.Reason != "no_model" || calls != 2 {
		t.Fatalf("no model is asked again, not kept: %+v %d", r, calls)
	}
	failed := NewReplies(RepliesOptions{Write: func(context.Context, string) (string, bool, error) { return "", true, errors.New("boom") }})
	if r := failed.For(ctx, "", "Want me to push it?"); r.Reason != "failed" || r.Made {
		t.Fatalf("failed: %+v", r)
	}
	if r := failed.For(ctx, "", " "); r.Reason != "short" {
		t.Fatalf("short: %+v", r)
	}
	none := NewReplies(RepliesOptions{Write: func(context.Context, string) (string, bool, error) { return `{"replies": []}`, true, nil }})
	if r := none.For(ctx, "", "The answer is 42."); !r.Made || len(r.Replies) != 0 {
		t.Fatalf("none: %+v", r)
	}
	if js := string(jsonx.Marshal(none.For(ctx, "", "The answer is 42.").JS())); js != `{"replies":[],"made":true}` {
		t.Fatalf("js: %s", js)
	}
}

func TestRepliesOn(t *testing.T) {
	parse := func(s string) *jsonx.Object { v, _ := jsonx.Parse([]byte(s)); o, _ := jsonx.AsObject(v); return o }
	if !RepliesOn(nil) || !RepliesOn(parse(`{}`)) || !RepliesOn(parse(`{"chat":{"autoSuggestions":{}}}`)) {
		t.Fatal("on by default")
	}
	if RepliesOn(parse(`{"chat":{"autoSuggestions":{"enabled":false}}}`)) {
		t.Fatal("off when the switch is off")
	}
}
