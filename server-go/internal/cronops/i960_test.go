package cronops

import (
	"context"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// yetone/alma-releases#960: a delivery to DingTalk is Go's alone: never
// handed to Node, an error when no robot runs.
func TestI960DeliverDingtalk(t *testing.T) {
	body := func(target any) *jsonx.Object {
		b := jsonx.NewObject()
		b.Set("platform", "dingtalk")
		b.Set("target", target)
		b.Set("text", "**daily**")
		return b
	}
	o := &Ops{}
	if _, err := o.deliver(body("cid1")); err == nil || errors.Is(err, errDefer) {
		t.Errorf("no robot: %v", err)
	}
	var got []string
	o.Dingtalk = func(_ context.Context, chat, text string) error {
		got = append(got, chat+"|"+text)
		return nil
	}
	if _, err := o.deliver(body("cid1")); err != nil || len(got) != 1 || got[0] != "cid1|**daily**" {
		t.Errorf("send: %v %q", err, got)
	}
	if _, err := o.deliver(body(5.0)); err == nil || errors.Is(err, errDefer) {
		t.Errorf("bad target: %v", err)
	}
	p := jsonx.NewObject()
	p.Set("deliveryPlatform", "dingtalk")
	if v, ok := deliveryPlatform(p); !ok || v != "dingtalk" {
		t.Errorf("deliveryPlatform %v %v", v, ok)
	}
}
