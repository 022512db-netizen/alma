package server

import (
	"context"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/cronops"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/weixin"
	"github.com/yetone/alma/server-go/internal/weixinbridge"
)

// weixinChildEnv tells Node's WeixinBridge (ALMA_GO_WEIXIN_BRAIN=1) to hand
// the bot's messages to internal/weixinbridge at ALMA_GO_WEIXIN_URL; Node
// keeps the WeixinBot transport only with ALMA_NODE_CHANNEL_WEIXIN=1
// (ALMA_GO_WEIXIN_BOT=1 otherwise, G13b). ALMA_NODE_WEIXIN=1 sets neither: the whole
// bot stays in Node. Exactly one process owns the brain, chosen here, at
// startup.
func weixinChildEnv(env []string, r *router.Registry, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, weixinbridge.EnvURL+"=") && !strings.HasPrefix(kv, weixinbridge.EnvBrain+"=") && !strings.HasPrefix(kv, weixinbridge.EnvBot+"=") {
			out = append(out, kv)
		}
	}
	if r.Enabled(weixin.Group) && weixinbridge.Enabled() {
		out = append(out, weixinbridge.EnvURL+"=http://127.0.0.1:"+strconv.Itoa(port), weixinbridge.EnvBrain+"=1")
		if weixinBotInGo(r) {
			out = append(out, weixinbridge.EnvBot+"=1")
		}
	}
	return out
}

// weixinBotInGo: the WeixinBot transport (its poll, sends and state files)
// runs in Go (G13b) with the brain, unless ALMA_NODE_CHANNEL_WEIXIN=1 (or
// ALMA_NODE_GEN_OWNER / _REGISTRY) leaves it to Node.
func weixinBotInGo(r *router.Registry) bool {
	return r.Enabled(weixin.Group) && weixinbridge.Enabled() && !cronops.NodeChannel("WEIXIN")
}

// chatSendWeixin is chatsend.Service.Weixin: the Go WeixinBot's send, or
// Node's while it holds the bot.
func (s *Server) chatSendWeixin(ctx context.Context, req *jsonx.Object) (*jsonx.Object, bool) {
	if s.WeixinBrain == nil || !s.WeixinBrain.BotInGo() {
		return nil, false
	}
	return s.WeixinBrain.ChatSend(ctx, req)
}
