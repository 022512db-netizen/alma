package server

import (
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/weixin"
	"github.com/yetone/alma/server-go/internal/weixinbridge"
)

// weixinChildEnv tells Node's WeixinBridge (ALMA_GO_WEIXIN_BRAIN=1) to hand
// the bot's messages to internal/weixinbridge at ALMA_GO_WEIXIN_URL; Node
// keeps the WeixinBot transport. ALMA_NODE_WEIXIN=1 sets neither: the whole
// bot stays in Node. Exactly one process owns the brain, chosen here, at
// startup.
func weixinChildEnv(env []string, r *router.Registry, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, weixinbridge.EnvURL+"=") && !strings.HasPrefix(kv, weixinbridge.EnvBrain+"=") {
			out = append(out, kv)
		}
	}
	if r.Enabled(weixin.Group) && weixinbridge.Enabled() {
		out = append(out, weixinbridge.EnvURL+"=http://127.0.0.1:"+strconv.Itoa(port), weixinbridge.EnvBrain+"=1")
	}
	return out
}
