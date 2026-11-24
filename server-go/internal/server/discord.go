package server

import (
	"context"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/discord"
	"github.com/yetone/alma/server-go/internal/discordbridge"
	"github.com/yetone/alma/server-go/internal/jsonx"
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
		if !strings.HasPrefix(kv, "ALMA_GO_DISCORD_URL=") && !strings.HasPrefix(kv, discordbridge.EnvBrain+"=") && !strings.HasPrefix(kv, discordbridge.EnvBot+"=") {
			out = append(out, kv)
		}
	}
	if r.Enabled(discord.Group) && discordbridge.Enabled() {
		out = append(out, "ALMA_GO_DISCORD_URL=http://127.0.0.1:"+strconv.Itoa(port), discordbridge.EnvBrain+"=1")
		if discordBotInGo(r) {
			out = append(out, discordbridge.EnvBot+"=1") // G21b: Node makes no DiscordBridge
		}
	}
	return out
}

// discordBotInGo is whether the whole Discord bot runs here (G21b): the
// gateway and REST group is on and every part of the bot is Go's.
func discordBotInGo(r *router.Registry) bool {
	return r.Enabled(discord.Group) && discordbridge.BotInGo()
}

// chatSendDiscord is chatsend.Service.Discord: the Go bot's photo/file
// send (G21b).
func (s *Server) chatSendDiscord(ctx context.Context, req *jsonx.Object) (*jsonx.Object, bool) {
	if s.DiscordBrain == nil || !s.DiscordBrain.BotInGo() {
		return nil, false
	}
	return s.DiscordBrain.ChatSend(ctx, req)
}
