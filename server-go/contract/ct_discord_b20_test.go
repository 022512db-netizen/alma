//go:build contract

package contract

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// B20: the Discord bot's network side against in-process mocks: the REST
// API behind the auth mock (ALMA_TEST_AUTH_BASE sends
// https://discord.com/api/… there as /discord.com/api/…) and a gateway
// WebSocket on its own loopback port, which GET /gateway/bot points at.
// The transcript — the frames the gateway saw (identify, presence, resume,
// the close codes), the REST requests the bot made (a 429 and its retry,
// the replies to commands, the routes' calls) and the routes' answers — is
// compared with testdata/discord-b20.golden.txt, recorded from Node. In go
// mode the socket and every REST request belong to the Go server, in node
// and go-proxy mode to discord.js.
func TestCtDiscordB20(t *testing.T) {
	c := newClient(t)
	m := ctAuthServer(t)
	ctSandboxHome(t, c)
	gw := ctDiscordGateway(t)

	const api = "/discord.com/api/v10"
	const token = "ct-discord-token"
	m.json("GET", api+"/gateway/bot", 200, map[string]any{
		"url": gw.url, "shards": 1,
		"session_start_limit": map[string]any{"total": 1000, "remaining": 999, "reset_after": 14400000, "max_concurrency": 1},
	})
	var sendMu sync.Mutex
	sends := 0
	m.on("POST", api+"/channels/700/messages", func(w http.ResponseWriter, _ *http.Request, body string) {
		sendMu.Lock()
		sends++
		n := sends
		sendMu.Unlock()
		if n == 1 {
			// The first send meets a bucket that is used up.
			h := w.Header()
			h.Set("X-RateLimit-Limit", "5")
			h.Set("X-RateLimit-Remaining", "0")
			h.Set("X-RateLimit-Reset-After", "0.3")
			h.Set("X-RateLimit-Bucket", "ct-bucket")
			h.Set("X-RateLimit-Scope", "user")
			h.Set("Retry-After", "0.3")
			ctAuthWrite(w, 429, map[string]any{"message": "You are being rate limited.", "retry_after": 0.3, "global": false})
			return
		}
		var in struct {
			Content string `json:"content"`
		}
		json.Unmarshal([]byte(body), &in)
		h := w.Header()
		h.Set("X-RateLimit-Limit", "5")
		h.Set("X-RateLimit-Remaining", "4")
		h.Set("X-RateLimit-Reset-After", "5")
		h.Set("X-RateLimit-Bucket", "ct-bucket")
		ctAuthWrite(w, 200, ctDiscordMessage(fmt.Sprintf("2%02d", n), ctDiscordBot, in.Content))
	})
	m.json("GET", api+"/users/@me/guilds", 200, []any{map[string]any{"id": "800", "name": "CT Guild", "icon": nil, "owner": false, "permissions": "0", "features": []any{}}})
	m.json("GET", api+"/channels/700/messages", 200, []any{
		ctDiscordMessage("51", ctDiscordOwner, "second"),
		ctDiscordMessage("50", ctDiscordOwner, "first"),
	})
	// The mock keys handlers on the decoded path; the transcript keeps the escaped one.
	m.on("PUT", api+"/channels/700/messages/100/reactions/👍/@me", func(w http.ResponseWriter, _ *http.Request, _ string) {
		w.WriteHeader(204)
	})

	var lines []string
	record := func(label string, v any) { lines = append(lines, label+" "+ctDiscordNormalize(string(mustJSON(v)))) }
	recordReqs := func(label string) {
		for _, q := range m.take() {
			lines = append(lines, label+" > "+ctDiscordNormalize(q.String()))
		}
	}
	waitSends := func(n int) {
		deadline := time.Now().Add(30 * time.Second)
		for m.hitCount("POST", api+"/channels/700/messages") < n {
			if time.Now().After(deadline) {
				t.Fatalf("bot sent %d messages, want %d; gateway %v; requests %v", m.hitCount("POST", api+"/channels/700/messages"), n, gw.log(), m.take())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}

	// --- on: GET /gateway/bot, identify, READY + GUILD_CREATE, presence ---
	ctPatchSettingsUndo(t, c, map[string]any{"discord": map[string]any{"enabled": true, "botToken": token}})
	gw.waitFor(t, `"op":3,`)
	recordReqs("login")

	// --- a command in the guild: the reply meets a 429, then goes out ---
	gw.dispatch("MESSAGE_CREATE", ctDiscordMessage("100", ctDiscordOwner, "/help"))
	waitSends(2)
	recordReqs("help")

	// --- the routes, while the bot is connected ---
	// route: GET /api/discord/servers
	record("servers", c.get("/api/discord/servers").Want(200).Obj())
	recordReqs("servers")
	// route: POST /api/discord/channels/:channelId/send
	record("send", c.post("/api/discord/channels/700/send", map[string]any{"message": "hello from the route"}).Want(200).Obj())
	recordReqs("send")
	// route: GET /api/discord/channels/:channelId/messages
	record("messages", c.get("/api/discord/channels/700/messages?limit=2").Want(200).Obj())
	recordReqs("messages")
	// route: POST /api/discord/reaction
	record("reaction", c.post("/api/discord/reaction", map[string]any{"channelId": "700", "messageId": "100", "emoji": "👍"}).Want(200).Obj())
	recordReqs("reaction")

	// --- op 7: the shard closes with 4200 and resumes on resume_gateway_url;
	// the replayed 100 is dropped, the new /stop is answered ---
	gw.send(map[string]any{"op": 7, "d": nil})
	gw.waitFor(t, `"op":6`)
	gw.dispatch("MESSAGE_CREATE", ctDiscordMessage("101", ctDiscordOwner, "/stop"))
	waitSends(4)
	recordReqs("resume")

	// --- off: the shard closes with 1000 and does not come back ---
	c.put("/api/settings", map[string]any{"discord": map[string]any{"enabled": false, "botToken": token}}).Want(200)
	gw.waitFor(t, "gw 2 closed")
	time.Sleep(1500 * time.Millisecond)
	recordReqs("off")
	for _, l := range gw.log() {
		lines = append(lines, ctDiscordNormalize(l))
	}

	got := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "discord-b20.golden.txt")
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
			t.Errorf("line %d:\n got %.2000s\nwant %.2000s", i+1, g, w)
			break
		}
	}
	t.Fatalf("differs from %s; got:\n%s", golden, got)
}

var (
	ctDiscordBot   = map[string]any{"id": "900", "username": "ct_bot", "discriminator": "0", "global_name": nil, "avatar": nil, "bot": true}
	ctDiscordOwner = map[string]any{"id": "901", "username": "owner", "discriminator": "0", "global_name": "Owner", "avatar": nil}
)

func ctDiscordMessage(id string, author map[string]any, content string) map[string]any {
	msg := map[string]any{
		"id": id, "channel_id": "700", "guild_id": "800", "author": author, "content": content,
		"timestamp": "2026-01-01T00:00:00.000000+00:00", "edited_timestamp": nil, "tts": false,
		"mention_everyone": false, "mentions": []any{}, "mention_roles": []any{}, "attachments": []any{},
		"embeds": []any{}, "pinned": false, "type": 0,
	}
	if author["bot"] == nil {
		msg["member"] = map[string]any{"roles": []any{}, "joined_at": "2026-01-01T00:00:00.000000+00:00", "nick": nil, "deaf": false, "mute": false, "flags": 0}
	}
	return msg
}

var ctDiscordNorm = []struct {
	re  *regexp.Regexp
	rep string
}{
	{regexp.MustCompile(`Node\.js/v?[0-9.]+`), "Node.js/V"},
	{regexp.MustCompile(`"os":"[a-z0-9]+"`), `"os":"OS"`},
	{regexp.MustCompile(`127\.0\.0\.1:\d+`), "127.0.0.1:PORT"},
}

func ctDiscordNormalize(s string) string {
	s = ctAuthNormalize(s)
	for _, n := range ctDiscordNorm {
		s = n.re.ReplaceAllString(s, n.rep)
	}
	return s
}

// ctDiscordGW is a scripted Discord gateway: hello on connect, READY and
// GUILD_CREATE after identify, a replayed 100 and RESUMED after resume,
// and an ack for every heartbeat (heartbeats are not recorded: their timing
// is random).
type ctDiscordGW struct {
	url   string
	mu    sync.Mutex
	lines []string
	conn  *websocket.Conn
	n     int
	seq   int
}

func ctDiscordGateway(t *testing.T) *ctDiscordGW {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := &ctDiscordGW{url: "ws://" + ln.Addr().String()}
	srv := &http.Server{Handler: http.HandlerFunc(g.serve)}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return g
}

func (g *ctDiscordGW) add(l string) {
	g.mu.Lock()
	g.lines = append(g.lines, l)
	g.mu.Unlock()
}

func (g *ctDiscordGW) log() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.lines...)
}

func (g *ctDiscordGW) waitFor(t *testing.T, sub string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		for _, l := range g.log() {
			if strings.Contains(l, sub) {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("gateway never saw %s: %v", sub, g.log())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (g *ctDiscordGW) write(c *websocket.Conn, v any) {
	b, _ := json.Marshal(v)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c.Write(ctx, websocket.MessageText, b)
}

// send writes to the current connection.
func (g *ctDiscordGW) send(v any) {
	g.mu.Lock()
	c := g.conn
	g.mu.Unlock()
	if c != nil {
		g.write(c, v)
	}
}

func (g *ctDiscordGW) dispatch(typ string, d any) {
	g.mu.Lock()
	g.seq++
	s, c := g.seq, g.conn
	g.mu.Unlock()
	if c != nil {
		g.write(c, map[string]any{"op": 0, "t": typ, "s": s, "d": d})
	}
}

func (g *ctDiscordGW) serve(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	c.SetReadLimit(1 << 20)
	g.mu.Lock()
	g.n++
	n := g.n
	g.conn = c
	g.mu.Unlock()
	g.add(fmt.Sprintf("gw %d open %s", n, r.URL.RequestURI()))
	g.write(c, map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": 41250}})
	for {
		_, b, err := c.Read(context.Background())
		if err != nil {
			g.add(fmt.Sprintf("gw %d closed %d", n, websocket.CloseStatus(err)))
			return
		}
		var f struct {
			Op int `json:"op"`
		}
		json.Unmarshal(b, &f)
		if f.Op == 1 {
			g.write(c, map[string]any{"op": 11, "d": nil})
			continue
		}
		g.add(fmt.Sprintf("gw %d > %s", n, b))
		switch f.Op {
		case 2:
			g.dispatch("READY", map[string]any{
				"v": 10, "user": ctDiscordBot, "session_id": "ct-session", "resume_gateway_url": g.url + "/resume",
				"guilds": []any{map[string]any{"id": "800", "unavailable": true}}, "shard": []any{0, 1},
				"application": map[string]any{"id": "600", "flags": 0},
			})
			g.dispatch("GUILD_CREATE", map[string]any{
				"id": "800", "name": "CT Guild", "icon": nil, "owner_id": "901", "member_count": 2, "unavailable": false,
				"large": false, "joined_at": "2026-01-01T00:00:00.000000+00:00", "features": []any{},
				"channels": []any{map[string]any{"id": "700", "type": 0, "name": "general", "position": 0, "guild_id": "800", "permission_overwrites": []any{}}},
				"roles":    []any{map[string]any{"id": "800", "name": "@everyone", "permissions": "0", "position": 0, "color": 0, "hoist": false, "managed": false, "mentionable": false}},
				"members":  []any{}, "threads": []any{}, "presences": []any{}, "voice_states": []any{}, "emojis": []any{}, "stickers": []any{},
			})
		case 6:
			// The replay: 100 again (deduplicated by the bot), then RESUMED.
			g.dispatch("MESSAGE_CREATE", ctDiscordMessage("100", ctDiscordOwner, "/help"))
			g.dispatch("RESUMED", map[string]any{})
		}
	}
}
