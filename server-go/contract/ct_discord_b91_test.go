//go:build contract

package contract

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// B91: the /api/discord/* routes with the bot connected, against the same
// in-process REST and gateway mocks as B20 (no real Discord, a made-up
// token). It covers what B20 leaves out: attachments, stickers, DMs (the
// user and DM channel fetched, then cached), deletes, the sticker list, a
// second guild fetched for the server list, a split reply, custom and
// malformed reaction emoji, and the routes' failure answers. The
// transcript is compared with testdata/discord-b91.golden.txt, recorded
// from Node; in go mode the routes run in Go.
func TestCtDiscordB91(t *testing.T) {
	c := newClient(t)
	m := ctAuthServer(t)
	home := ctSandboxHome(t, c)
	gw := ctDiscordGateway(t)

	const api = "/discord.com/api/v10"
	const token = "ct-discord-token"
	m.json("GET", api+"/gateway/bot", 200, map[string]any{
		"url": gw.url, "shards": 1,
		"session_start_limit": map[string]any{"total": 1000, "remaining": 999, "reset_after": 14400000, "max_concurrency": 1},
	})
	var mu sync.Mutex
	next := 300
	reply := func(channel string) func(w http.ResponseWriter, _ *http.Request, _ string) {
		return func(w http.ResponseWriter, _ *http.Request, _ string) {
			mu.Lock()
			next++
			id := strconv.Itoa(next)
			mu.Unlock()
			msg := ctDiscordMessage(id, ctDiscordBot, "")
			msg["channel_id"] = channel
			if channel != "700" {
				delete(msg, "guild_id")
			}
			ctAuthWrite(w, 200, msg)
		}
	}
	m.on("POST", api+"/channels/700/messages", reply("700"))
	m.on("POST", api+"/channels/650/messages", reply("650"))
	m.json("GET", api+"/users/@me/guilds", 200, []any{
		map[string]any{"id": "800", "name": "CT Guild", "icon": nil, "owner": false, "permissions": "0", "features": []any{}},
		map[string]any{"id": "801", "name": "Second", "icon": nil, "owner": false, "permissions": "0", "features": []any{}},
	})
	m.json("GET", api+"/guilds/801", 200, map[string]any{
		"id": "801", "name": "Second", "icon": nil, "owner_id": "901", "approximate_member_count": 4, "features": []any{},
		"roles": []any{}, "emojis": []any{}, "stickers": []any{},
	})
	m.json("GET", api+"/guilds/801/channels", 200, []any{
		map[string]any{"id": "810", "type": 0, "name": "lobby", "position": 0, "guild_id": "801", "permission_overwrites": []any{}},
		map[string]any{"id": "811", "type": 2, "name": "Voice", "position": 1, "guild_id": "801", "permission_overwrites": []any{}},
		map[string]any{"id": "812", "type": 4, "name": "Cat", "position": 2, "guild_id": "801", "permission_overwrites": []any{}},
	})
	sticker := func(id, guild, name string) map[string]any {
		return map[string]any{"id": id, "name": name, "description": nil, "tags": "x", "type": 2, "format_type": 1, "available": true, "guild_id": guild}
	}
	m.json("GET", api+"/guilds/800/stickers", 200, []any{sticker("555", "800", "wave")})
	m.json("GET", api+"/guilds/801/stickers", 200, []any{sticker("556", "801", "nod")})
	m.json("GET", api+"/users/901", 200, ctDiscordOwner)
	m.json("POST", api+"/users/@me/channels", 200, map[string]any{"id": "650", "type": 1, "last_message_id": nil, "recipients": []any{ctDiscordOwner}})
	m.json("GET", api+"/channels/700/messages/100", 200, ctDiscordMessage("100", ctDiscordBot, "bye"))
	m.on("DELETE", api+"/channels/700/messages/100", func(w http.ResponseWriter, _ *http.Request, _ string) { w.WriteHeader(204) })
	m.json("GET", api+"/channels/700/messages/101", 404, map[string]any{"message": "Unknown Message", "code": 10008})
	m.json("GET", api+"/channels/700/messages", 200, []any{
		ctDiscordMessage("52", ctDiscordBot, "third"),
		ctDiscordMessage("51", ctDiscordOwner, "second"),
	})
	m.on("PUT", api+"/channels/700/messages/52/reactions/party:123456789012345678/@me", func(w http.ResponseWriter, _ *http.Request, _ string) {
		w.WriteHeader(204)
	})

	png := filepath.Join(home, "ct-b91 shot.png")
	if err := os.WriteFile(png, []byte("\x89PNG\r\n\x1a\nct"), 0o644); err != nil {
		t.Fatal(err)
	}
	txt := filepath.Join(home, "notes.txt")
	if err := os.WriteFile(txt, []byte("line one\nline two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(png); os.Remove(txt) })

	boundary := regexp.MustCompile(`formdata-undici-\d+`)
	norm := func(s string) string {
		s = ctDiscordNormalize(s)
		s = strings.ReplaceAll(s, home, "HOME")
		return boundary.ReplaceAllString(s, "formdata-undici-B")
	}
	var lines []string
	record := func(label string, r *ctResp) {
		lines = append(lines, fmt.Sprintf("%s %d %s", label, r.Status, norm(string(r.Body))))
	}
	recordReqs := func(label string) {
		for _, q := range m.take() {
			s := norm(q.String())
			if strings.Contains(s, "multipart/form-data") {
				s = strconv.QuoteToASCII(s)
			}
			lines = append(lines, label+" > "+s)
		}
	}

	ctPatchSettingsUndo(t, c, map[string]any{"discord": map[string]any{"enabled": true, "botToken": token}})
	gw.waitFor(t, `"op":3,`)
	m.take()

	// route: POST /api/discord/channels/:channelId/send
	long := strings.Repeat("A line of the long answer. ", 90) // 2430 units: two parts
	record("send-long", c.post("/api/discord/channels/700/send", map[string]any{"message": long, "replyTo": "100"}))
	recordReqs("send-long")
	record("send-unknown", c.post("/api/discord/channels/799/send", map[string]any{"message": "nowhere"}))
	recordReqs("send-unknown")

	// route: POST /api/discord/channels/:channelId/send-photo
	record("photo", c.post("/api/discord/channels/700/send-photo", map[string]any{"filePath": png, "caption": "a shot"}))
	recordReqs("photo")
	record("photo-missing", c.post("/api/discord/channels/700/send-photo", map[string]any{"filePath": filepath.Join(home, "nope.png")}))
	recordReqs("photo-missing")

	// route: POST /api/discord/channels/:channelId/send-file
	record("file", c.post("/api/discord/channels/700/send-file", map[string]any{"filePath": txt}))
	recordReqs("file")

	// route: POST /api/discord/channels/:channelId/sticker
	record("sticker", c.post("/api/discord/channels/700/sticker", map[string]any{"stickerId": "555"}))
	recordReqs("sticker")

	// route: POST /api/discord/dm
	record("dm", c.post("/api/discord/dm", map[string]any{"userId": "901", "message": "hi owner"}))
	recordReqs("dm")
	record("dm-again", c.post("/api/discord/dm", map[string]any{"userId": "901", "message": "hi again"}))
	recordReqs("dm-again")
	record("dm-unknown", c.post("/api/discord/dm", map[string]any{"userId": "999", "message": "who"}))
	recordReqs("dm-unknown")

	// route: DELETE /api/discord/channels/:channelId/messages/:messageId
	record("delete", c.del("/api/discord/channels/700/messages/100"))
	recordReqs("delete")
	record("delete-gone", c.del("/api/discord/channels/700/messages/101"))
	recordReqs("delete-gone")

	// route: GET /api/discord/channels/:channelId/messages
	record("messages", c.get("/api/discord/channels/700/messages?limit=abc&around=51"))
	recordReqs("messages")

	// route: POST /api/discord/reaction
	record("reaction-custom", c.post("/api/discord/reaction", map[string]any{"channelId": "700", "messageId": "52", "emoji": "<:party:123456789012345678>"}))
	recordReqs("reaction-custom")
	record("reaction-bad", c.post("/api/discord/reaction", map[string]any{"channelId": "700", "messageId": "52", "emoji": "%E4"}))
	recordReqs("reaction-bad")

	// route: GET /api/discord/servers
	record("servers", c.get("/api/discord/servers"))
	recordReqs("servers")
	record("servers-again", c.get("/api/discord/servers"))
	recordReqs("servers-again")

	// route: GET /api/discord/stickers
	record("stickers", c.get("/api/discord/stickers"))
	recordReqs("stickers")
	record("stickers-801", c.get("/api/discord/stickers?guildId=801"))
	recordReqs("stickers-801")

	c.put("/api/settings", map[string]any{"discord": map[string]any{"enabled": false, "botToken": token}}).Want(200)
	gw.waitFor(t, "gw 1 closed")
	time.Sleep(500 * time.Millisecond)
	m.take()

	got := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "discord-b91.golden.txt")
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("golden:\n%s", got)
		return
	}
	want, _ := os.ReadFile(golden)
	if got == string(want) {
		return
	}
	wl := strings.Split(string(want), "\n")
	gl := strings.Split(got, "\n")
	for i := 0; i < len(gl) || i < len(wl); i++ {
		var g, w string
		if i < len(gl) {
			g = gl[i]
		}
		if i < len(wl) {
			w = wl[i]
		}
		if g != w {
			t.Errorf("line %d:\n got %.3000s\nwant %.3000s", i+1, g, w)
			break
		}
	}
	t.Fatalf("differs from %s; got:\n%s", golden, got)
}
