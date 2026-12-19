package cronops

import (
	"context"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// A routine delivered to Feishu or Lark goes to that bot, never to the
// Telegram Bot API with a Feishu chat id.
func TestDeliverFeishuAndLark(t *testing.T) {
	body := func(platform string) *jsonx.Object {
		o := jsonx.NewObject()
		o.Set("platform", platform)
		o.Set("target", "oc_42")
		o.Set("text", "digest")
		return o
	}
	telegram := 0
	tg := func(context.Context, string, string, []providers.Header, []byte) (*providers.FetchResult, error) {
		telegram++
		return nil, errors.New("telegram called")
	}
	// The bot is Node's: Node sends it.
	o := &Ops{Telegram: tg}
	for _, p := range []string{"feishu", "lark"} {
		if _, err := o.deliver(body(p)); !errors.Is(err, errDefer) {
			t.Fatalf("%s with Node's bot: %v", p, err)
		}
	}
	var sent []string
	o.Feishu = func(_ context.Context, platform, chat, text string) (bool, error) {
		sent = append(sent, platform+":"+chat+":"+text)
		if platform == "lark" {
			return true, errors.New("Lark bot not active (Settings → Lark)")
		}
		return true, nil
	}
	if _, err := o.deliver(body("feishu")); err != nil {
		t.Fatal(err)
	}
	if _, err := o.deliver(body("lark")); err == nil || errors.Is(err, errDefer) {
		t.Fatalf("lark inactive: %v", err)
	}
	if len(sent) != 2 || sent[0] != "feishu:oc_42:digest" || sent[1] != "lark:oc_42:digest" {
		t.Fatalf("sent %v", sent)
	}
	o.Feishu = func(context.Context, string, string, string) (bool, error) { return false, nil }
	if _, err := o.deliver(body("feishu")); !errors.Is(err, errDefer) {
		t.Fatalf("unhandled: %v", err)
	}
	if telegram != 0 {
		t.Fatalf("a Feishu/Lark delivery went to Telegram %d times", telegram)
	}
}
