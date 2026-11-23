package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// MobilePushStatus is go-bridge(mobile-push): whether Node's push service
// exists yet (ready) and whether a push can travel now (pushCapable: a live
// relay tunnel), both read at call time.
func (c *Client) MobilePushStatus(ctx context.Context) (ready, pushCapable bool, err error) {
	if c.idle() {
		// Node makes its push service at startup, always; a push travels
		// only through Node's relay client, which is not running.
		return true, false, nil
	}
	v, err := c.call(ctx, "/__alma_go/mobile-push", jsonx.NewObject())
	if err != nil {
		return false, false, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return false, false, fmt.Errorf("nodebridge: mobile-push: bad answer")
	}
	r, ok1 := o.Val("ready").(bool)
	p, ok2 := o.Val("pushCapable").(bool)
	if !ok1 || !ok2 {
		return false, false, fmt.Errorf("nodebridge: mobile-push: bad answer")
	}
	return r, p, nil
}

// MobilePhoneRemoved tells Node a paired phone was revoked in SQLite (B82):
// it drops MobilePushService's revoked cache and closes the phone sockets.
func (c *Client) MobilePhoneRemoved(ctx context.Context) error {
	body := jsonx.NewObject()
	body.Set("op", "phone-removed")
	v, err := c.call(ctx, "/__alma_go/mobile-push", body)
	if err != nil {
		return err
	}
	if o, _ := jsonx.AsObject(v); o == nil || o.Val("ok") != true {
		return fmt.Errorf("nodebridge: mobile-push phone-removed: bad answer")
	}
	return nil
}

// MobileQuestion asks Node to push a question card the Go dispatcher
// (userquestion) just showed to the paired phones (firePhoneQuestionNotification).
func (c *Client) MobileQuestion(ctx context.Context, threadID, requestID, header, question string) error {
	body := jsonx.NewObject()
	body.Set("op", "question")
	body.Set("threadId", threadID)
	body.Set("requestId", requestID)
	body.Set("header", header)
	body.Set("question", question)
	v, err := c.call(ctx, "/__alma_go/mobile-push", body)
	if err != nil {
		return err
	}
	if o, _ := jsonx.AsObject(v); o == nil || o.Val("ok") != true {
		return fmt.Errorf("nodebridge: mobile-push question: bad answer")
	}
	return nil
}
