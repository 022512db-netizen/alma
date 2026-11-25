package discord

import (
	"net/http"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
)

// G23: with NodeNoBridge (the bot is Go's, so Node has no DiscordBridge)
// and Go's bot not running, the routes answer Node's {inactive:true}
// without asking Node: same answers as TestRouteInactiveAndValidation,
// no op sent.
func TestRouteNodeNoBridge(t *testing.T) {
	api := newFakeAPI(t)
	node := &fakeNode{state: map[string]any{"defer": true}}
	rt := New(Config{
		HTTP:         &http.Client{Transport: rewrite{api.srv.URL}},
		Rand:         func() float64 { return 0.5 },
		Route:        node.route,
		Logf:         t.Logf,
		NodeNoBridge: func() bool { return true },
	})
	t.Cleanup(rt.Close)
	reg := router.New("")
	rt.Register(reg)
	h := &harness{api, node, reg}
	h.want(t, "GET", "/api/discord/servers", "", 200, `{"servers":[]}`)
	h.want(t, "POST", "/api/discord/channels/1/send", `{}`, 400, `{"error":"Message required"}`)
	h.want(t, "POST", "/api/discord/channels/1/send", `{"message":"hi"}`, 400, `{"error":"Discord bot not active"}`)
	h.want(t, "POST", "/api/discord/dm", `{"userId":"5","message":"x"}`, 400, `{"error":"Discord bot not active"}`)
	h.want(t, "DELETE", "/api/discord/channels/1/messages/2", "", 400, `{"error":"Discord bot not active"}`)
	h.want(t, "GET", "/api/discord/channels/1/messages", "", 400, `{"error":"Discord bot not active"}`)
	h.want(t, "GET", "/api/discord/stickers", "", 400, `{"error":"Discord bot not active"}`)
	h.want(t, "POST", "/api/discord/reaction", `{"channelId":"1","messageId":"2","emoji":"x"}`, 400, `{"error":"Discord bot not active"}`)
	if err := rt.CronSend(t.Context(), "1", "hi"); err == nil || err.Error() != "Discord bot not active" {
		t.Fatalf("CronSend: %v", err)
	}
	if len(node.ops) != 0 {
		t.Fatalf("Node asked: %v", node.ops)
	}
	eqPaths(t, h.api.paths())
}
