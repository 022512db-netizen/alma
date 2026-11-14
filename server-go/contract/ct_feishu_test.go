//go:build contract

package contract

import "testing"

var feishuStateShape = obj{
	"phase": "string", "brand": "string", "verificationUrl": "string|null", "qrDataUrl": "string|null",
	"scanPurpose": "string", "error": "string|null", "configured": "bool", "appInfo": "object|null",
	"cliVersion": "string|null", "cliPath": "string|null",
}

func TestFeishuConnectState(t *testing.T) {
	c := newClient(t)
	// route: GET /api/feishu/connect/state
	st := c.get("/api/feishu/connect/state").Want(200).Obj()
	assertShape(t, "feishu state", st, feishuStateShape)
	assertShape(t, "feishu state (idle)", st, obj{"phase": "idle", "brand": "feishu", "configured": false})
	lark := c.get("/api/feishu/connect/state?brand=lark").Want(200).Obj()
	assertShape(t, "lark state", lark, obj{"phase": "idle", "brand": "lark"})
	// An unknown brand is feishu.
	assertShape(t, "bogus brand", c.get("/api/feishu/connect/state?brand=nope").Want(200).Obj(), obj{"brand": "feishu"})

	// route: POST /api/feishu/connect/cancel
	assertShape(t, "cancel", c.post("/api/feishu/connect/cancel", map[string]any{}).Want(200).Obj(), obj{"ok": true})
	assertShape(t, "cancel lark", c.post("/api/feishu/connect/cancel", map[string]any{"brand": "lark"}).Want(200).Obj(), obj{"ok": true})
	assertShape(t, "state after cancel", c.get("/api/feishu/connect/state").Want(200).Obj(), obj{"phase": "idle"})

	// route: POST /api/feishu/disconnect
	// With a lark-cli installed, disconnect runs `lark-cli auth logout`;
	// only exercise it where there is none.
	if st["cliPath"] != nil {
		t.Skipf("lark-cli present at %v; not running disconnect", st["cliPath"])
	}
	assertShape(t, "disconnect", c.post("/api/feishu/disconnect", map[string]any{}).Want(200).Obj(), obj{"ok": true})
	assertShape(t, "disconnect lark", c.post("/api/feishu/disconnect", map[string]any{"brand": "lark"}).Want(200).Obj(), obj{"ok": true})
	assertShape(t, "state after disconnect", c.get("/api/feishu/connect/state").Want(200).Obj(), obj{"phase": "idle", "configured": false, "appInfo": "null"})
	// POST /api/feishu/connect/start is not exercised: it installs lark-cli
	// and runs the real Feishu device-authorization flow.
}

func TestFeishuNotConnected(t *testing.T) {
	c := newClient(t)
	const inactive = "Feishu bot not active"
	// route: GET /api/feishu/status
	idle := obj{"running": false, "startedAt": "null", "lastEventTime": "null", "logFile": "", "bridgeLogFile": ""}
	assertShape(t, "feishu status", c.get("/api/feishu/status").Want(200).Obj(), idle)
	assertShape(t, "lark status", c.get("/api/feishu/status?brand=lark").Want(200).Obj(), idle)

	// route: POST /api/feishu/chats/:chatId/send
	errContains(t, c.post("/api/feishu/chats/oc_ct/send", map[string]any{}).Want(400), "Message required")
	errContains(t, c.post("/api/feishu/chats/oc_ct/send", map[string]any{"message": "hi"}).Want(400), inactive)
	errContains(t, c.post("/api/feishu/chats/oc_ct/send", map[string]any{"message": "hi", "brand": "lark"}).Want(400), inactive)

	// route: POST /api/feishu/send-photo
	errContains(t, c.post("/api/feishu/send-photo", map[string]any{}).Want(400), "chatId required")
	errContains(t, c.post("/api/feishu/send-photo", map[string]any{"chatId": "oc_ct"}).Want(400), "filePath required")
	errContains(t, c.post("/api/feishu/send-photo", map[string]any{"chatId": "oc_ct", "filePath": "/tmp/x.png"}).Want(400), inactive)

	// route: POST /api/feishu/send-file
	errContains(t, c.post("/api/feishu/send-file", map[string]any{}).Want(400), "chatId required")
	errContains(t, c.post("/api/feishu/send-file", map[string]any{"chatId": "oc_ct"}).Want(400), "filePath required")
	errContains(t, c.post("/api/feishu/send-file", map[string]any{"chatId": "oc_ct", "filePath": "/tmp/x.txt"}).Want(400), inactive)

	// route: POST /api/feishu/messages/:messageId/reaction
	errContains(t, c.post("/api/feishu/messages/om_ct/reaction", map[string]any{}).Want(400), "emoji required")
	errContains(t, c.post("/api/feishu/messages/om_ct/reaction", map[string]any{"emoji": "OK"}).Want(400), inactive)
}
