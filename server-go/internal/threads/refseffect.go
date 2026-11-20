package threads

// Lifecycle endgame F6 (PLAN.md "Lifecycle endgame"): the refs-effect bridge
// (nodebridge.Client.RefsEffect: a resolve-cache invalidation and/or a
// thread-sync broadcast after a Go write) is a frame on the bridge socket
// instead of POST /__alma_go/refs-effect:
//
//	Go → Node  {"type":"__alma_go","op":"refs_effect","invalidate"?:"…","broadcast"?:{"type":"…","data":…}}
//
// then a fence, so the effect is done when PushRefsEffect returns, as it was
// when the HTTP call answered. Node runs the HTTP handler's code.

import (
	"context"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// refsEffectFence bounds the wait for Node's fence echo: a dropped socket
// never echoes, and some callers' contexts have no deadline (the HTTP
// call's client timeout was 10s).
const refsEffectFence = 10 * time.Second

// PushRefsEffect sends a refs effect on the bridge socket and waits for Node
// to have run it. nodebridge.ErrNotPushed: the frame was not sent (the
// socket is down); the caller uses HTTP.
func (s *Service) PushRefsEffect(ctx context.Context, invalidate *string, typ string, data any) error {
	if err := s.Channel.SendUpstream(ctx, refsEffectFrame(invalidate, typ, data)); err != nil {
		return nodebridge.ErrNotPushed
	}
	fctx, cancel := context.WithTimeout(ctx, refsEffectFence)
	defer cancel()
	return s.Fence(fctx)
}

// refsEffectFrame is the refs_effect frame, POST /__alma_go/refs-effect's
// body with the bridge envelope.
func refsEffectFrame(invalidate *string, typ string, data any) []byte {
	// A jsonx object, not a struct: data is often a *jsonx.Object, which
	// encoding/json would write as {}.
	env := jsonx.NewObject()
	env.Set("type", "__alma_go")
	env.Set("op", "refs_effect")
	if invalidate != nil {
		env.Set("invalidate", *invalidate)
	}
	if typ != "" {
		ev := jsonx.NewObject()
		ev.Set("type", typ)
		ev.Set("data", data)
		env.Set("broadcast", ev)
	}
	return jsonx.Marshal(env)
}
