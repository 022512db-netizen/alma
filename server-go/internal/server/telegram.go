package server

import (
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/telegram"
	"github.com/yetone/alma/server-go/internal/telegrambridge"
)

// telegramChildEnv tells Node (ALMA_GO_TELEGRAM_URL) that the Go server
// makes the Telegram bot's Bot API requests and runs its getUpdates poll
// (B19), and (ALMA_GO_TELEGRAM_BRAIN=1) that its MessageBridge hands the
// bot's messages to internal/telegrambridge. ALMA_NODE_TELEGRAM=1 sets
// neither: the whole bot stays in Node. Exactly one process owns the bot,
// chosen here, at startup.
func telegramChildEnv(env []string, r *router.Registry, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "ALMA_GO_TELEGRAM_URL=") && !strings.HasPrefix(kv, telegrambridge.EnvBrain+"=") {
			out = append(out, kv)
		}
	}
	if r.Enabled(telegram.Group) && telegrambridge.Enabled() {
		out = append(out, "ALMA_GO_TELEGRAM_URL=http://127.0.0.1:"+strconv.Itoa(port), telegrambridge.EnvBrain+"=1")
	}
	return out
}
