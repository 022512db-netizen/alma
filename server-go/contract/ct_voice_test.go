//go:build contract

package contract

import "testing"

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
	r := c.post("/api/voice/send", map[string]any{"text": "hello", "chatId": "123"}).Want(200)
	assertShape(t, "voice send no context", r.Obj(), obj{"success": false, "error": "No active Telegram context and no bot token configured"})
}
