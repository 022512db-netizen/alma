//go:build contract

package contract

import "testing"

// The /api/chat/:chatId/send-* routes deliver files to a chat platform
// (Telegram by default, or Discord/Feishu/Lark/WeChat when the chat id is
// mapped to one). The contract server runs no bot, so only the validation
// and "bot not active" answers are observable.
func TestChatSendToPlatformOffline(t *testing.T) {
	c := newClient(t)
	png := t2TempFile(t, "ct-pixel.png", t2PNG)
	// route: POST /api/chat/:chatId/send-photo
	// route: POST /api/chat/:chatId/send-document
	// route: POST /api/chat/:chatId/send-video
	// route: POST /api/chat/:chatId/send-voice
	for _, kind := range []string{"send-photo", "send-document", "send-video", "send-voice"} {
		base := "/api/chat/"
		assertShape(t, kind+" no filePath", c.post(base+"12345/"+kind, map[string]any{}).Want(400).Obj(), obj{"error": "filePath required"})
		// An unmapped, non-numeric chat id is not a Telegram chat.
		assertShape(t, kind+" bad chat", c.post(base+"ct-not-a-chat/"+kind, map[string]any{"filePath": png}).Want(400).Obj(), obj{"error": "Invalid chatId"})
		assertShape(t, kind+" zero chat", c.post(base+"0/"+kind, map[string]any{"filePath": png}).Want(400).Obj(), obj{"error": "Invalid chatId"})
		assertShape(t, kind+" no bot", c.post(base+"12345/"+kind, map[string]any{"filePath": png}).Want(400).Obj(), obj{"error": "Telegram bot not active"})
		c.post(base+"-100123/"+kind, map[string]any{"filePath": png}).Want(400)
	}
	// route: POST /api/chat/:chatId/send-audio
	// send-audio checks the chat id before the body and is Telegram-only.
	assertShape(t, "audio bad chat", c.post("/api/chat/ct-not-a-chat/send-audio", map[string]any{}).Want(400).Obj(), obj{"error": "Invalid chatId"})
	assertShape(t, "audio no filePath", c.post("/api/chat/12345/send-audio", map[string]any{}).Want(400).Obj(), obj{"error": "filePath required"})
	assertShape(t, "audio no bot", c.post("/api/chat/12345/send-audio", map[string]any{"filePath": png}).Want(400).Obj(), obj{"error": "Telegram bot not active"})
}
