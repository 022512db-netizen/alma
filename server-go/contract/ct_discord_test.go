//go:build contract

package contract

import "testing"

// The Discord bridge never starts in the sandbox (no bot token): every
// route answers its validation errors, then "Discord bot not active".

func TestDiscordNotConnected(t *testing.T) {
	c := newClient(t)
	const inactive = "Discord bot not active"

	// route: GET /api/discord/servers
	assertShape(t, "servers", c.get("/api/discord/servers").Want(200).Obj(), obj{"servers": arr{}})

	// route: POST /api/discord/channels/:channelId/send
	errContains(t, c.post("/api/discord/channels/123/send", map[string]any{}).Want(400), "Message required")
	errContains(t, c.post("/api/discord/channels/123/send", map[string]any{"message": "hi"}).Want(400), inactive)

	// route: POST /api/discord/channels/:channelId/send-photo
	errContains(t, c.post("/api/discord/channels/123/send-photo", map[string]any{}).Want(400), "filePath required")
	errContains(t, c.post("/api/discord/channels/123/send-photo", map[string]any{"filePath": "/tmp/x.png"}).Want(400), inactive)

	// route: POST /api/discord/channels/:channelId/send-file
	errContains(t, c.post("/api/discord/channels/123/send-file", map[string]any{}).Want(400), "filePath required")
	errContains(t, c.post("/api/discord/channels/123/send-file", map[string]any{"filePath": "/tmp/x.txt"}).Want(400), inactive)

	// route: POST /api/discord/channels/:channelId/sticker
	errContains(t, c.post("/api/discord/channels/123/sticker", map[string]any{}).Want(400), "stickerId required")
	errContains(t, c.post("/api/discord/channels/123/sticker", map[string]any{"stickerId": "9"}).Want(400), inactive)

	// route: POST /api/discord/dm
	errContains(t, c.post("/api/discord/dm", map[string]any{}).Want(400), "userId required")
	errContains(t, c.post("/api/discord/dm", map[string]any{"userId": "42"}).Want(400), "Message required")
	errContains(t, c.post("/api/discord/dm", map[string]any{"userId": "42", "message": "hi"}).Want(400), inactive)

	// route: DELETE /api/discord/channels/:channelId/messages/:messageId
	errContains(t, c.del("/api/discord/channels/123/messages/456").Want(400), inactive)

	// route: GET /api/discord/channels/:channelId/messages
	errContains(t, c.get("/api/discord/channels/123/messages?limit=5").Want(400), inactive)

	// route: GET /api/discord/stickers
	errContains(t, c.get("/api/discord/stickers").Want(400), inactive)

	// route: POST /api/discord/reaction
	errContains(t, c.post("/api/discord/reaction", map[string]any{"channelId": "1", "messageId": "2"}).Want(400), "channelId, messageId, emoji required")
	errContains(t, c.post("/api/discord/reaction", map[string]any{"channelId": "1", "messageId": "2", "emoji": "👍"}).Want(400), inactive)
}
