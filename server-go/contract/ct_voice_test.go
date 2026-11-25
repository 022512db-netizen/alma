//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
)

// No Telegram bot token is ever configured here, so a valid request stops
// before any TTS generation or Telegram call.
func TestVoiceSend(t *testing.T) {
	c := newClient(t)
	if tok := dig(c.get("/api/settings").Want(200).JSON(), "telegram", "botToken"); tok != nil && tok != "" {
		t.Skip("a Telegram bot token is configured: a valid send would reach Telegram")
	}

	// route: POST /api/voice/send
	for _, body := range []map[string]any{{}, {"text": ""}, {"text": 42}, {"chatId": "1"}} {
		r := c.post("/api/voice/send", body).Want(400)
		assertShape(t, "voice send invalid", r.Obj(), obj{"success": false, "error": `Missing "text" field`})
	}
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	wakes := func() int { b, _ := os.ReadFile(logf); return strings.Count(string(b), "[GoLazy] wake") }
	woke := wakes()
	r := c.post("/api/voice/send", map[string]any{"text": "hello", "chatId": "123"}).Want(200)
	assertShape(t, "voice send no context", r.Obj(), obj{"success": false, "error": "No active Telegram context and no bot token configured"})
	// An idle lazy Node runs no turn, so it holds no send_voice callback:
	// the send is Go's alone (G23).
	if os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" && logf != "" && woke == 0 && wakes() != 0 {
		t.Errorf("lazy: a voice send woke Node")
	}
}
