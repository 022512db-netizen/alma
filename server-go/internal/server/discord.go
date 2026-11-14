package server

import (
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/discord"
	"github.com/yetone/alma/server-go/internal/router"
)

// discordChildEnv tells Node (ALMA_GO_DISCORD_URL) that the Go server runs
// the Discord bot's gateway shards and makes its REST requests (B20).
func discordChildEnv(env []string, r *router.Registry, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "ALMA_GO_DISCORD_URL=") {
			out = append(out, kv)
		}
	}
	if r.Enabled(discord.Group) {
		out = append(out, "ALMA_GO_DISCORD_URL=http://127.0.0.1:"+strconv.Itoa(port))
	}
	return out
}
