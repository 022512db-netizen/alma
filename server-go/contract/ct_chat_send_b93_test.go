//go:build contract

package contract

import "testing"

// TestCtChatSendB93 pins the platform routing of /api/chat/:chatId/send-*
// (B93: Go decides it, Node's bots only send): an active mapping picks
// Discord, Feishu, Lark or WeChat; an inactive one, an unknown platform or
// no mapping is Telegram, whose chat id is JS Number(). No bot runs in the
// sandbox, so every send ends at the platform's "not active".
func TestCtChatSendB93(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	png := t2TempFile(t, "ct-b93.png", t2PNG)
	p := mcToken("ctb93")
	chats := map[string]string{"discord": p + "dc", "feishu": p + "fs", "lark": p + "lk", "weixin": p + "wx", "slack": p + "sl"}
	ins := func(id, platform, chat string, active int) {
		ctExec(t, db, `INSERT INTO channel_mappings (id, platform, external_chat_id, external_user_id, thread_id, is_active, created_at, updated_at)
			VALUES (?, ?, ?, 'u', 'ct-b93-thread', ?, '2020-01-01T00:00:00.000Z', '2020-01-01T00:00:00.000Z')`, id, platform, chat, active)
	}
	ctExec(t, db, `PRAGMA foreign_keys = OFF`)
	t.Cleanup(func() { ctExec(t, db, `PRAGMA foreign_keys = ON`) })
	for platform, chat := range chats {
		ins(chat+"-m", platform, chat, 1)
	}
	ins(p+"off-m", "discord", "424242", 0)
	t.Cleanup(func() { ctExec(t, db, `DELETE FROM channel_mappings WHERE id LIKE ?`, p+"%") })

	nouns := map[string]string{"send-photo": "photos", "send-document": "documents", "send-video": "videos", "send-voice": "voice"}
	// route: POST /api/chat/:chatId/send-photo
	// route: POST /api/chat/:chatId/send-document
	// route: POST /api/chat/:chatId/send-video
	// route: POST /api/chat/:chatId/send-voice
	for _, kind := range []string{"send-photo", "send-document", "send-video", "send-voice"} {
		send := func(chat string, body map[string]any) *ctResp { return c.post("/api/chat/"+chat+"/"+kind, body) }
		file := map[string]any{"filePath": png, "caption": "ct"}
		assertShape(t, kind+" discord", send(chats["discord"], file).Want(400).Obj(), obj{"error": "Discord bot not active"})
		assertShape(t, kind+" feishu", send(chats["feishu"], file).Want(400).Obj(), obj{"error": "Feishu bot not active"})
		assertShape(t, kind+" lark", send(chats["lark"], file).Want(400).Obj(), obj{"error": "Lark bot not active"})
		assertShape(t, kind+" weixin", send(chats["weixin"], file).Want(400).Obj(), obj{"error": "WeChat does not support sending " + nouns[kind] + " via this endpoint"})
		assertShape(t, kind+" unknown platform", send(chats["slack"], file).Want(400).Obj(), obj{"error": "Invalid chatId"})
		assertShape(t, kind+" inactive mapping", send("424242", file).Want(400).Obj(), obj{"error": "Telegram bot not active"})
		assertShape(t, kind+" weixin no file", send(chats["weixin"], map[string]any{"filePath": ""}).Want(400).Obj(), obj{"error": "filePath required"})
		for _, chat := range []string{"0x10", "1e3", "-0.5", "%2012%20", "Infinity"} {
			assertShape(t, kind+" "+chat, send(chat, map[string]any{"filePath": 7}).Want(400).Obj(), obj{"error": "Telegram bot not active"})
		}
		for _, chat := range []string{"-0", "0b2", "%20"} {
			assertShape(t, kind+" "+chat, send(chat, file).Want(400).Obj(), obj{"error": "Invalid chatId"})
		}
	}
	// route: POST /api/chat/:chatId/send-audio
	// send-audio is Telegram only: a mapped chat is still a chat id to parse.
	assertShape(t, "audio discord", c.post("/api/chat/"+chats["discord"]+"/send-audio", map[string]any{"filePath": png}).Want(400).Obj(), obj{"error": "Invalid chatId"})
	assertShape(t, "audio inactive", c.post("/api/chat/424242/send-audio", map[string]any{"filePath": png}).Want(400).Obj(), obj{"error": "Telegram bot not active"})
	assertShape(t, "audio hex", c.post("/api/chat/0x10/send-audio", map[string]any{"filePath": png}).Want(400).Obj(), obj{"error": "Telegram bot not active"})
}
