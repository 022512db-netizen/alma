//go:build contract

package contract

import (
	"encoding/json"
	"testing"
)

// No bridge runs in the sandbox, so there are no channel mappings: these
// cover the shapes, the platform check and the dry-run/real split.

func TestChannelsList(t *testing.T) {
	c := newClient(t)
	// route: GET /api/channels/:platform
	for _, p := range []string{"telegram", "discord", "feishu", "lark"} {
		assertShape(t, "channels "+p, c.get("/api/channels/"+p).Want(200).Obj(), obj{"channels": "array"})
	}
	errContains(t, c.get("/api/channels/slack").Want(400), "Invalid platform")
}

func TestChannelsTelegramClearInactive(t *testing.T) {
	c := newClient(t)
	// route: POST /api/channels/telegram/clear-inactive
	dry := c.post("/api/channels/telegram/clear-inactive?dryRun=1", map[string]any{}).Want(200).Obj()
	assertShape(t, "dry run (query)", dry, obj{"count": "number", "threadIds": arr{"string"}})
	dry2 := c.post("/api/channels/telegram/clear-inactive", map[string]any{"dryRun": true}).Want(200).Obj()
	assertShape(t, "dry run (body)", dry2, obj{"count": dry["count"], "threadIds": "array"})
	if dry["count"] != 0.0 {
		t.Skipf("sandbox has %v inactive telegram sessions; not deleting them", dry["count"])
	}
	cleared := c.post("/api/channels/telegram/clear-inactive", map[string]any{}).Want(200).Obj()
	assertShape(t, "clear", cleared, obj{"deletedCount": 0.0, "deleted": "array"})
}

// TestChannelsListSeeded pins the rows: one entry per chat (GROUP BY), the
// thread title as label (an empty title or a missing thread: the chat id), newest
// first.
func TestChannelsListSeeded(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	th := ctThread(t, c, map[string]any{"title": "Seeded channel"})
	empty := ctThread(t, c, map[string]any{"title": "x"})
	ctExec(t, db, `UPDATE chat_threads SET title = '' WHERE id = ?`, str(empty["id"]))
	a, b, g := mcToken("ctch"), mcToken("ctch"), mcToken("ctch")
	// A mapping whose thread is gone needs the foreign key off (Node's
	// cascade removes it otherwise): the LEFT JOIN's null title.
	ctExec(t, db, `PRAGMA foreign_keys = OFF`)
	t.Cleanup(func() { ctExec(t, db, `PRAGMA foreign_keys = ON`) })
	ins := func(id, chat, thread, at string) {
		ctExec(t, db, `INSERT INTO channel_mappings (id, platform, external_chat_id, external_user_id, thread_id, is_active, created_at, updated_at)
			VALUES (?, 'feishu', ?, 'u', ?, 1, '2020-01-01T00:00:00.000Z', ?)`, id, chat, thread, at)
	}
	ins(a+"1", a, str(th["id"]), "2020-01-01T00:00:00.000Z")
	ins(b+"1", b, str(empty["id"]), "2020-01-03T00:00:00.000Z")
	ins(g+"1", g, mcToken("ctgone"), "2020-01-02T00:00:00.000Z")
	t.Cleanup(func() { ctExec(t, db, `DELETE FROM channel_mappings WHERE id IN (?, ?, ?)`, a+"1", b+"1", g+"1") })

	var mine []any
	for _, ch := range c.get("/api/channels/feishu").Want(200).Obj()["channels"].([]any) {
		if id := str(dig(ch, "externalChatId")); id == a || id == b || id == g {
			mine = append(mine, ch)
		}
	}
	got, _ := json.Marshal(mine)
	want := `[{"externalChatId":"` + b + `","label":"` + b + `","lastActive":"2020-01-03T00:00:00.000Z"},` +
		`{"externalChatId":"` + g + `","label":"` + g + `","lastActive":"2020-01-02T00:00:00.000Z"},` +
		`{"externalChatId":"` + a + `","label":"Seeded channel","lastActive":"2020-01-01T00:00:00.000Z"}]`
	if string(got) != want {
		t.Fatalf("channels\n got %s\nwant %s", got, want)
	}
}
