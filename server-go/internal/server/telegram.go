package server

import (
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/telegram"
)

// telegramChildEnv tells Node (ALMA_GO_TELEGRAM_URL) that the Go server
// makes the Telegram bot's Bot API requests and runs its getUpdates poll
// (B19).
func telegramChildEnv(env []string, r *router.Registry, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "ALMA_GO_TELEGRAM_URL=") {
			out = append(out, kv)
		}
	}
	if r.Enabled(telegram.Group) {
		out = append(out, "ALMA_GO_TELEGRAM_URL=http://127.0.0.1:"+strconv.Itoa(port))
	}
	return out
}
