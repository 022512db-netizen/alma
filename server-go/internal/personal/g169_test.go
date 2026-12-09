package personal

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestG169ReplyTargetHooks: Go answers replyTarget and recentUserText when
// it can, never as a typed nil, and Node when it can not.
func TestG169ReplyTargetHooks(t *testing.T) {
	var calls []string
	h := &NodeHost{Call: func(_ context.Context, body any, _ bool) (any, error) {
		o, _ := jsonx.AsObject(body)
		op, _ := o.Val("op").(string)
		calls = append(calls, op)
		if op == "recentUserText" {
			return "from node", nil
		}
		return jsonx.NewObject(), nil
	}}
	ctx := context.Background()
	goOK := true
	quote := jsonx.NewObject()
	quote.Set("messageId", "u1")
	var answer *jsonx.Object
	h.GoReplyTarget = func(context.Context, string, *jsonx.Object) (*jsonx.Object, bool) { return answer, goOK }
	h.GoRecentUserText = func(context.Context, string) (string, bool) { return "from go", goOK }

	if r := h.ReplyTarget(ctx, "t", nil); r != nil {
		t.Fatalf("none: %#v, want an untyped nil", r)
	}
	answer = quote
	if r, _ := h.ReplyTarget(ctx, "t", nil).(*jsonx.Object); r != quote {
		t.Fatalf("quote: %v", r)
	}
	if got := h.RecentUserText(ctx, "t"); got != "from go" {
		t.Fatalf("text: %q", got)
	}
	if len(calls) != 0 {
		t.Fatalf("Node asked: %v", calls)
	}
	goOK = false
	h.ReplyTarget(ctx, "t", nil)
	if got := h.RecentUserText(ctx, "t"); got != "from node" {
		t.Fatalf("fallback text: %q", got)
	}
	if len(calls) != 2 || calls[0] != "replyTarget" || calls[1] != "recentUserText" {
		t.Fatalf("fallback calls: %v", calls)
	}
}
