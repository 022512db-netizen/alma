package server

import (
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/discord"
	"github.com/yetone/alma/server-go/internal/discordbridge"
	"github.com/yetone/alma/server-go/internal/router"
)

// discordChildEnv tells Node (ALMA_GO_DISCORD_URL) that the Go server runs
// the Discord bot's gateway shards and makes its REST requests (B20), and
// (ALMA_GO_DISCORD_BRAIN=1) that its DiscordBridge hands the bot's messages
// to internal/discordbridge. ALMA_NODE_DISCORD=1 sets neither: the whole bot
// stays in Node. Exactly one process owns the bot, chosen here, at startup.
func discordChildEnv(env []string, r *router.Registry, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "ALMA_GO_DISCORD_URL=") && !strings.HasPrefix(kv, discordbridge.EnvBrain+"=") {
			out = append(out, kv)
		}
	}
	if r.Enabled(discord.Group) && discordbridge.Enabled() {
		out = append(out, "ALMA_GO_DISCORD_URL=http://127.0.0.1:"+strconv.Itoa(port), discordbridge.EnvBrain+"=1")
	}
	return out
}
