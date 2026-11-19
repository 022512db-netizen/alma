package server

import (
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/feishu"
	"github.com/yetone/alma/server-go/internal/feishubridge"
	"github.com/yetone/alma/server-go/internal/router"
)

// feishuChildEnv tells Node's FeishuBridge (ALMA_GO_FEISHU_BRAIN=1) to hand
// the bot's messages to internal/feishubridge at ALMA_GO_FEISHU_URL; Node
// keeps the lark-cli transport. ALMA_NODE_FEISHU=1 sets neither: the whole
// bot stays in Node. Exactly one process owns the brain, chosen here, at
// startup.
func feishuChildEnv(env []string, r *router.Registry, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, feishubridge.EnvURL+"=") && !strings.HasPrefix(kv, feishubridge.EnvBrain+"=") {
			out = append(out, kv)
		}
	}
	if r.Enabled(feishu.Group) && feishubridge.Enabled() {
		out = append(out, feishubridge.EnvURL+"=http://127.0.0.1:"+strconv.Itoa(port), feishubridge.EnvBrain+"=1")
	}
	return out
}
