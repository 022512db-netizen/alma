//go:build contract

package contract

import (
	"testing"
)

// Group actions go through the Telegram message bridge. The contract server
// has no bot configured, so every well-formed request stops at
// 400 "Telegram bot not active"; nothing reaches Telegram.

func TestCtGroupsValidation(t *testing.T) {
	c := newClient(t)
	notActive := "Telegram bot not active"

	// route: POST /api/groups/:chatId/pin
	wantErr(t, c.post("/api/groups/abc/pin", map[string]any{"messageId": 1}), 400, "chatId and messageId required")
	wantErr(t, c.post("/api/groups/0/pin", map[string]any{"messageId": 1}), 400, "chatId and messageId required")
	wantErr(t, c.post("/api/groups/-1001/pin", map[string]any{}), 400, "chatId and messageId required")
	wantErr(t, c.post("/api/groups/-1001/pin", map[string]any{"messageId": 7, "silent": false}), 400, notActive)

	// route: POST /api/groups/:chatId/unpin
	wantErr(t, c.post("/api/groups/abc/unpin", map[string]any{}), 400, "chatId required")
	// messageId is optional (unpin the latest).
	wantErr(t, c.post("/api/groups/-1001/unpin", map[string]any{}), 400, notActive)
	wantErr(t, c.post("/api/groups/-1001/unpin", nil), 400, notActive)

	// route: POST /api/groups/:chatId/send
	wantErr(t, c.post("/api/groups/abc/send", map[string]any{"message": "hi"}), 400, "Invalid chatId")
	wantErr(t, c.post("/api/groups/-1001/send", map[string]any{}), 400, "Message required")
	wantErr(t, c.post("/api/groups/-1001/send", map[string]any{"message": ""}), 400, "Message required")
	wantErr(t, c.post("/api/groups/-1001/send", map[string]any{"message": "hi"}), 400, notActive)

	// route: POST /api/groups/:chatId/send-photo
	wantErr(t, c.post("/api/groups/abc/send-photo", map[string]any{"filePath": "/tmp/x.png"}), 400, "Invalid chatId")
	wantErr(t, c.post("/api/groups/-1001/send-photo", map[string]any{"caption": "c"}), 400, "filePath required")
	wantErr(t, c.post("/api/groups/-1001/send-photo", map[string]any{"filePath": "/tmp/x.png", "caption": "c"}), 400, notActive)
	// route: POST /api/groups/:chatId/send-document
	wantErr(t, c.post("/api/groups/abc/send-document", map[string]any{"filePath": "/tmp/x.pdf"}), 400, "Invalid chatId")
	wantErr(t, c.post("/api/groups/-1001/send-document", map[string]any{}), 400, "filePath required")
	wantErr(t, c.post("/api/groups/-1001/send-document", map[string]any{"filePath": "/tmp/x.pdf"}), 400, notActive)
	// route: POST /api/groups/:chatId/send-video
	wantErr(t, c.post("/api/groups/abc/send-video", map[string]any{"filePath": "/tmp/x.mp4"}), 400, "Invalid chatId")
	wantErr(t, c.post("/api/groups/-1001/send-video", map[string]any{}), 400, "filePath required")
	wantErr(t, c.post("/api/groups/-1001/send-video", map[string]any{"filePath": "/tmp/x.mp4"}), 400, notActive)

	// route: POST /api/groups/:chatId/leave
	wantErr(t, c.post("/api/groups/abc/leave", nil), 400, "Invalid chatId")
	wantErr(t, c.post("/api/groups/-1001/leave", nil), 400, notActive)
}

// A body-less POST answers like an empty JSON object: the 400 "... required"
// of the missing field, never a 500 TypeError.
func TestCtGroupsNoBody(t *testing.T) {
	c := newClient(t)
	for p, msg := range map[string]string{"pin": "chatId and messageId required", "send": "Message required", "send-photo": "filePath required", "send-document": "filePath required", "send-video": "filePath required"} {
		wantErr(t, c.post("/api/groups/-1001/"+p, nil), 400, msg)
	}
	wantErr(t, c.post("/api/groups/-1001/unpin", nil), 400, "Telegram bot not active")
}
