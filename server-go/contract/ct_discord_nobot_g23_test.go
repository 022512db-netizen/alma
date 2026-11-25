//go:build contract

package contract

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// G23: the /api/discord/* routes with no bot. When the bot is Go's
// (G21b) Node makes no DiscordBridge, so its op 'state' could only say
// "inactive"; Go answers that itself instead of asking, which on a lazy
// launch used to wake Node. The answers (validation errors first, then
// "Discord bot not active", servers []) must not change once Node is up.
// Nothing reaches discord.com: there is no bot token.
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtDiscordNoBotIdleG23$' sh server-go/scripts/contract.sh go
func TestCtDiscordNoBotIdleG23(t *testing.T) {
	c := newClient(t)
	fresh := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1"
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	round := func() []string {
		var out []string
		rec := func(name string, r *ctResp) {
			out = append(out, name+" "+b23Itoa(r.Status)+" "+string(r.Body))
		}
		rec("servers", c.get("/api/discord/servers"))
		rec("send", c.post("/api/discord/channels/123/send", map[string]any{"message": "hi"}))
		rec("send empty", c.post("/api/discord/channels/123/send", map[string]any{}))
		rec("send-photo", c.post("/api/discord/channels/123/send-photo", map[string]any{"filePath": "/tmp/x.png"}))
		rec("send-file", c.post("/api/discord/channels/123/send-file", map[string]any{"filePath": "/tmp/x.txt"}))
		rec("sticker", c.post("/api/discord/channels/123/sticker", map[string]any{"stickerId": "9"}))
		rec("dm", c.post("/api/discord/dm", map[string]any{"userId": "42", "message": "hi"}))
		rec("delete", c.del("/api/discord/channels/123/messages/456"))
		rec("messages", c.get("/api/discord/channels/123/messages?limit=5"))
		rec("stickers", c.get("/api/discord/stickers"))
		rec("reaction", c.post("/api/discord/reaction", map[string]any{"channelId": "1", "messageId": "2", "emoji": "👍"}))
		return out
	}
	idle := round()
	if !strings.HasPrefix(idle[0], `servers 200 {"servers":[]}`) || !strings.Contains(idle[1], "Discord bot not active") || !strings.Contains(idle[2], "Message required") {
		t.Fatalf("no-bot answers: %q", idle[:3])
	}
	if fresh && logPath != "" {
		g21NoNode(t, logPath, "discord routes with no bot")
	}
	ctG22WakeNode(c)
	if woken := round(); !slices.Equal(idle, woken) {
		t.Fatalf("discord routes idle vs Node up:\n%s", ctLineDiff(idle, woken))
	}
}
