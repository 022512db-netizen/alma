package nodebridge

import (
	"context"
	"errors"
	"log"
	"os"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// RefsEffect runs Node's in-memory follow-ups of a references write the Go
// server made (POST /__alma_go/refs-effect, go-bridge(refs) in
// electron/server.ts): invalidate, when non-nil, drops resolve-cache
// entries starting with it ("" drops them all); typ, when set, is
// broadcast to /ws/threads through broadcastThreadSync with data.
//
// Lifecycle endgame F6: with EffectPush set (the threads bridge socket is
// Go's), the same effect is a frame on that socket, fenced, so it lands in
// order with Go's other frames and is done when RefsEffect returns, as over
// HTTP. ErrNotPushed from the push (the socket is down) falls back to HTTP.
// Kill switch ALMA_NODE_GEN_REFS_PUSH=1 (or ALMA_NODE_GEN_OWNER=1).
func (c *Client) RefsEffect(ctx context.Context, invalidate *string, typ string, data any) error {
	if c.idle() {
		// G19: no Node cache to drop. The /ws/threads clients, when Go's
		// hub serves them while Node is idle (G7 part 6, IdleSync), get
		// the broadcast from Go; otherwise there are none (a client
		// opening that socket starts Node).
		if typ != "" && c.IdleSync != nil {
			c.IdleSync(typ, data)
			// Node's "[GoBridge] refs effect pushed by Go: <type>", for the
			// same effect Go's hub served (lifecycleF6Check).
			log.Printf("[GoHub] refs effect served by Go's hub (Node idle): %s", typ)
		}
		return nil
	}
	if c.EffectPush != nil && RefsPushInGo() {
		err := c.EffectPush(ctx, invalidate, typ, data)
		if !errors.Is(err, ErrNotPushed) {
			return err
		}
	}
	b := jsonx.NewObject()
	if invalidate != nil {
		b.Set("invalidate", *invalidate)
	}
	if typ != "" {
		ev := jsonx.NewObject()
		ev.Set("type", typ)
		ev.Set("data", data)
		b.Set("broadcast", ev)
	}
	return c.post(ctx, "/__alma_go/refs-effect", b)
}

// ErrNotPushed is EffectPush's answer when it could not send the frame; the
// effect then goes over HTTP.
var ErrNotPushed = errors.New("nodebridge: effect not pushed")

// RefsPushInGo: lifecycle endgame F6 is on.
func RefsPushInGo() bool {
	return os.Getenv("ALMA_NODE_GEN_REFS_PUSH") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1"
}
