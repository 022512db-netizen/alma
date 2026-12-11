package discord

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
)

// --- a fake Discord API and a fake Node ---

type apiHit struct {
	method, path, query string
	header              http.Header
	body                string
}

type apiReply struct {
	status int
	body   string
	ctype  string // "" = application/json
}

type fakeAPI struct {
	mu      sync.Mutex
	replies map[string]apiReply // "METHOD /path" under /api/v10
	hits    []apiHit
	srv     *httptest.Server
}

func newFakeAPI(t *testing.T) *fakeAPI {
	f := &fakeAPI{replies: map[string]apiReply{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		p := strings.TrimPrefix(r.URL.EscapedPath(), "/api/v10")
		f.mu.Lock()
		f.hits = append(f.hits, apiHit{r.Method, p, r.URL.RawQuery, r.Header.Clone(), string(b)})
		rep, ok := f.replies[r.Method+" "+p]
		f.mu.Unlock()
		if !ok {
			rep = apiReply{status: 404, body: `{"message":"Unknown","code":10003}`}
		}
		if rep.status == 204 {
			w.WriteHeader(204)
			return
		}
		ct := rep.ctype
		if ct == "" {
			ct = "application/json"
		}
		w.Header().Set("Content-Type", ct)
		w.WriteHeader(rep.status)
		io.WriteString(w, rep.body)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAPI) on(key string, status int, body string) {
	f.replies[key] = apiReply{status: status, body: body}
}

func (f *fakeAPI) paths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, h := range f.hits {
		s := h.method + " " + h.path
		if h.query != "" {
			s += "?" + h.query
		}
		out = append(out, s)
	}
	return out
}

type fakeNode struct {
	mu      sync.Mutex
	state   map[string]any
	ops     []map[string]any
	authors []any
}

func baseState() map[string]any {
	return map[string]any{
		"restId": "t", "api": "https://discord.com/api", "version": "10", "timeout": 15000,
		"headers":  [][2]string{{"User-Agent", "DiscordBot (test)"}, {"Authorization", "Bot fake-token"}},
		"guildIds": []string{"800"},
	}
}

func (n *fakeNode) route(_ context.Context, body []byte) ([]byte, error) {
	var op map[string]any
	if err := json.Unmarshal(body, &op); err != nil {
		return nil, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.ops = append(n.ops, op)
	switch op["op"] {
	case "state":
		return json.Marshal(n.state)
	case "done":
		return json.Marshal(map[string]any{"authors": n.authors})
	}
	return []byte(`{}`), nil
}

func (n *fakeNode) op(name string) map[string]any {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, o := range n.ops {
		if o["op"] == name {
			return o
		}
	}
	return nil
}

type harness struct {
	api  *fakeAPI
	node *fakeNode
	reg  *router.Registry
}

func newHarness(t *testing.T, state map[string]any) *harness {
	api := newFakeAPI(t)
	node := &fakeNode{state: baseState()}
	for k, v := range state {
		node.state[k] = v
	}
	rt := New(Config{
		HTTP:  &http.Client{Transport: rewrite{api.srv.URL}},
		Rand:  func() float64 { return 0.5 },
		Route: node.route,
		Logf:  t.Logf,
	})
	t.Cleanup(rt.Close)
	reg := router.New("")
	rt.Register(reg)
	return &harness{api, node, reg}
}

func (h *harness) do(t *testing.T, method, target, body string) (*httptest.ResponseRecorder, error) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	route := h.reg.Lookup(req)
	if route == nil {
		t.Fatalf("no route for %s %s", method, target)
	}
	return w, route.Handler(w, req, []byte(body), false)
}

func (h *harness) want(t *testing.T, method, target, body string, code int, answer string) {
	t.Helper()
	w, err := h.do(t, method, target, body)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	if w.Code != code || w.Body.String() != answer {
		t.Fatalf("%s %s: %d %s, want %d %s", method, target, w.Code, w.Body, code, answer)
	}
}

func (h *harness) wantDefer(t *testing.T, method, target, body string) {
	t.Helper()
	if _, err := h.do(t, method, target, body); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("%s %s: %v, want defer", method, target, err)
	}
}

func eqPaths(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("requests:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

var textChannel = map[string]any{"type": 0, "partial": false}

// --- the routes ---

func TestRouteInactiveAndValidation(t *testing.T) {
	h := newHarness(t, map[string]any{"inactive": true})
	h.want(t, "GET", "/api/discord/servers", "", 200, `{"servers":[]}`)
	h.want(t, "POST", "/api/discord/channels/1/send", `{}`, 400, `{"error":"Message required"}`)
	h.want(t, "POST", "/api/discord/channels/1/send", `{"message":"hi"}`, 400, `{"error":"Discord bot not active"}`)
	h.want(t, "POST", "/api/discord/channels/1/send-photo", `{"caption":"x"}`, 400, `{"error":"filePath required"}`)
	h.want(t, "POST", "/api/discord/channels/1/sticker", `{}`, 400, `{"error":"stickerId required"}`)
	h.want(t, "POST", "/api/discord/dm", `{"message":"x"}`, 400, `{"error":"userId required"}`)
	h.want(t, "POST", "/api/discord/dm", `{"userId":"5"}`, 400, `{"error":"Message required"}`)
	h.want(t, "POST", "/api/discord/reaction", `{"channelId":"1","messageId":"2"}`, 400, `{"error":"channelId, messageId, emoji required"}`)
	h.want(t, "DELETE", "/api/discord/channels/1/messages/2", "", 400, `{"error":"Discord bot not active"}`)
	h.want(t, "GET", "/api/discord/stickers", "", 400, `{"error":"Discord bot not active"}`)
	// Shapes Go does not read as Express does go to Node.
	h.wantDefer(t, "POST", "/api/discord/channels/1/send", `{"message":5}`)
	h.wantDefer(t, "POST", "/api/discord/channels/1/send", `{"message":"\ud800"}`)
	h.wantDefer(t, "POST", "/api/discord/channels/1/send-photo", `{"filePath":"relative.png"}`)
	h.wantDefer(t, "GET", "/api/discord/channels/1/messages?limit[a]=1", "")
	eqPaths(t, h.api.paths())
}

func TestRouteNoBot(t *testing.T) {
	h := newHarness(t, map[string]any{"noBot": true})
	h.want(t, "GET", "/api/discord/servers", "", 200, `{"servers":[]}`)
	h.want(t, "POST", "/api/discord/channels/1/send", `{"message":"hi"}`, 500, `{"error":"Failed to send message to channel"}`)
	h.want(t, "POST", "/api/discord/dm", `{"userId":"5","message":"x"}`, 500, `{"error":"Failed to send DM — user may not share a server with the bot or has DMs disabled"}`)
	h.want(t, "GET", "/api/discord/channels/1/messages", "", 200, `{"ok":true,"messages":[]}`)
	h.want(t, "GET", "/api/discord/stickers", "", 200, `{"ok":true,"stickers":[]}`)
	h.want(t, "POST", "/api/discord/reaction", `{"channelId":"1","messageId":"2","emoji":"x"}`, 200, `{"ok":false}`)
	h.want(t, "DELETE", "/api/discord/channels/1/messages/2", "", 500, `{"error":"Failed to delete message"}`)
	eqPaths(t, h.api.paths())
}

func TestRouteSendSplitsAndReplies(t *testing.T) {
	h := newHarness(t, map[string]any{"channel": textChannel, "claim": 123})
	h.api.on("POST /channels/700/messages", 200, `{"id":"501","channel_id":"700","content":"x"}`)
	text := strings.Repeat("word ", 500) // 2500 units: two parts
	body, _ := json.Marshal(map[string]any{"message": text, "replyTo": "42"})
	h.want(t, "POST", "/api/discord/channels/700/send", string(body), 200, `{"ok":true,"messageId":"501","messageIds":["501","501"],"parts":2}`)
	eqPaths(t, h.api.paths(), "POST /channels/700/messages", "POST /channels/700/messages")
	parts := splitDiscordMessage(text)
	first, _ := json.Marshal(parts[0])
	if got, want := h.api.hits[0].body, `{"content":`+string(first)+`,"tts":false,"enforce_nonce":false,"message_reference":{"message_id":"42","fail_if_not_exists":true}}`; got != want {
		t.Fatalf("first part:\n%s\nwant\n%s", got, want)
	}
	if strings.Contains(h.api.hits[1].body, "message_reference") {
		t.Fatal("only the first part replies")
	}
	hd := h.api.hits[0].header
	if hd.Get("Authorization") != "Bot fake-token" || hd.Get("Content-Type") != "application/json" || hd.Get("User-Agent") != "DiscordBot (test)" {
		t.Fatal(hd)
	}
	st := h.node.op("state")
	if st["route"] != "send" || st["text"] != text || st["replyTo"] != "42" {
		t.Fatal(st)
	}
	done := h.node.op("done")
	rec, _ := done["record"].(map[string]any)
	if rec["kind"] != "send" || rec["channelId"] != "700" || len(done["adds"].([]any)) != 2 {
		t.Fatal(done)
	}
	if h.node.op("release") != nil {
		t.Fatal("a send Go made keeps its claim")
	}
}

func TestRouteSendSuppressed(t *testing.T) {
	h := newHarness(t, map[string]any{"suppressed": true})
	h.want(t, "POST", "/api/discord/channels/700/send", `{"message":"hi"}`, 500, `{"error":"Failed to send message to channel"}`)
	eqPaths(t, h.api.paths())
}

func TestRouteSendFetchesChannel(t *testing.T) {
	h := newHarness(t, map[string]any{"channel": nil, "claim": 7})
	h.api.on("GET /channels/700", 200, `{"id":"700","type":0,"guild_id":"800","name":"general"}`)
	h.api.on("POST /channels/700/messages", 200, `{"id":"9","channel_id":"700"}`)
	h.want(t, "POST", "/api/discord/channels/700/send", `{"message":"hi"}`, 200, `{"ok":true,"messageId":"9","messageIds":["9"],"parts":1}`)
	eqPaths(t, h.api.paths(), "GET /channels/700", "POST /channels/700/messages")
	adds := h.node.op("done")["adds"].([]any)
	if adds[0].(map[string]any)["t"] != "channel" || adds[1].(map[string]any)["t"] != "sent" {
		t.Fatal(adds)
	}

	// A category has no send: the route fails without posting.
	h2 := newHarness(t, map[string]any{"channel": nil})
	h2.api.on("GET /channels/700", 200, `{"id":"700","type":4,"guild_id":"800"}`)
	h2.want(t, "POST", "/api/discord/channels/700/send", `{"message":"hi"}`, 500, `{"error":"Failed to send message to channel"}`)
	eqPaths(t, h2.api.paths(), "GET /channels/700")

	// A guild not cached: createChannel makes nothing.
	h3 := newHarness(t, map[string]any{"channel": nil})
	h3.api.on("GET /channels/700", 200, `{"id":"700","type":0,"guild_id":"999"}`)
	h3.want(t, "POST", "/api/discord/channels/700/send", `{"message":"hi"}`, 500, `{"error":"Failed to send message to channel"}`)

	// An answer for another channel goes to Node, and the claim comes back.
	h4 := newHarness(t, map[string]any{"channel": nil, "claim": 7})
	h4.api.on("GET /channels/700", 200, `{"id":"701","type":0}`)
	h4.wantDefer(t, "POST", "/api/discord/channels/700/send", `{"message":"hi"}`)
	if rel := h4.node.op("release"); rel == nil || rel["claim"] != float64(7) || rel["text"] != "hi" {
		t.Fatal(rel)
	}

	// A 403 on the post: the failure answer, the token kept.
	h5 := newHarness(t, map[string]any{"channel": textChannel})
	h5.api.on("POST /channels/700/messages", 403, `{"message":"Missing Permissions","code":50013}`)
	h5.want(t, "POST", "/api/discord/channels/700/send", `{"message":"hi"}`, 500, `{"error":"Failed to send message to channel"}`)
	if h5.node.op("done") != nil {
		t.Fatal("nothing to hand back")
	}
	// A 401 clears it.
	h6 := newHarness(t, map[string]any{"channel": textChannel})
	h6.api.on("POST /channels/700/messages", 401, `{"message":"401: Unauthorized","code":0}`)
	h6.want(t, "POST", "/api/discord/channels/700/send", `{"message":"hi"}`, 500, `{"error":"Failed to send message to channel"}`)
	if d := h6.node.op("done"); d == nil || d["unauthorized"] != true {
		t.Fatal(d)
	}
}

func TestRouteSendPhotoMultipart(t *testing.T) {
	dir := t.TempDir()
	name, sent := `a "b".png`, `a %22b%22.png`
	if runtime.GOOS == "windows" { // no quotes in NTFS names; "/" is a separator too
		name, sent = "a b.png", "a b.png"
	}
	png := filepath.Join(dir, name)
	os.WriteFile(png, []byte("\x89PNG\r\n\x1a\nrest"), 0o644)
	if runtime.GOOS == "windows" {
		png = filepath.ToSlash(png)
	}
	h := newHarness(t, map[string]any{"channel": textChannel})
	h.api.on("POST /channels/700/messages", 200, `{"id":"77","channel_id":"700"}`)
	body, _ := json.Marshal(map[string]any{"filePath": png, "caption": "look"})
	h.want(t, "POST", "/api/discord/channels/700/send-photo", string(body), 200, `{"ok":true,"messageId":"77"}`)
	hit := h.api.hits[0]
	const b = "----formdata-undici-050000000000"
	if hit.header.Get("Content-Type") != "multipart/form-data; boundary="+b {
		t.Fatal(hit.header)
	}
	want := "--" + b + "\r\nContent-Disposition: form-data; name=\"files[0]\"; filename=\"" + sent + "\"\r\nContent-Type: image/png\r\n\r\n\x89PNG\r\n\x1a\nrest\r\n" +
		"--" + b + "\r\nContent-Disposition: form-data; name=\"payload_json\"\r\n\r\n" +
		`{"content":"look","tts":false,"enforce_nonce":false,"attachments":[{"id":"0"}]}` + "\r\n--" + b + "--\r\n"
	if hit.body != want {
		t.Fatalf("body:\n%q\nwant\n%q", hit.body, want)
	}
	if rec := h.node.op("done")["record"].(map[string]any); rec["kind"] != "photo" || rec["text"] != "look" {
		t.Fatal(rec)
	}

	// A file that is not there fails after the channel lookup.
	h2 := newHarness(t, map[string]any{"channel": textChannel})
	h2.want(t, "POST", "/api/discord/channels/700/send-file", `{"filePath":"`+filepath.ToSlash(dir)+`/missing.txt"}`, 500, `{"error":"Failed to send file to channel"}`)
	eqPaths(t, h2.api.paths())
}

func TestRouteSticker(t *testing.T) {
	h := newHarness(t, map[string]any{"channel": textChannel})
	h.api.on("POST /channels/700/messages", 200, `{"id":"88"}`)
	h.want(t, "POST", "/api/discord/channels/700/sticker", `{"stickerId":"555"}`, 200, `{"ok":true,"messageId":"88"}`)
	if got := h.api.hits[0].body; got != `{"tts":false,"enforce_nonce":false,"sticker_ids":["555"]}` {
		t.Fatal(got)
	}
}

func TestRouteDM(t *testing.T) {
	h := newHarness(t, map[string]any{"user": false, "dmChannel": nil, "channelIds": []string{"700"}})
	h.api.on("GET /users/42", 200, `{"id":"42","username":"u"}`)
	h.api.on("POST /users/@me/channels", 200, `{"id":"600","type":1,"recipients":[{"id":"42"}]}`)
	h.api.on("POST /channels/600/messages", 200, `{"id":"61","channel_id":"600"}`)
	h.want(t, "POST", "/api/discord/dm", `{"userId":"42","message":"hello"}`, 200, `{"ok":true,"messageId":"61"}`)
	eqPaths(t, h.api.paths(), "GET /users/42", "POST /users/@me/channels", "POST /channels/600/messages")
	if h.api.hits[1].body != `{"recipient_id":"42"}` {
		t.Fatal(h.api.hits[1].body)
	}
	rec := h.node.op("done")["record"].(map[string]any)
	if rec["kind"] != "dm" || rec["channelId"] != "600" || rec["userId"] != "42" {
		t.Fatal(rec)
	}

	// A cached DM channel: no lookups.
	h2 := newHarness(t, map[string]any{"user": true, "dmChannel": map[string]any{"id": "600", "partial": false}})
	h2.api.on("POST /channels/600/messages", 200, `{"id":"62"}`)
	h2.want(t, "POST", "/api/discord/dm", `{"userId":"42","message":"hello"}`, 200, `{"ok":true,"messageId":"62"}`)
	eqPaths(t, h2.api.paths(), "POST /channels/600/messages")

	// An unknown user.
	h3 := newHarness(t, map[string]any{"user": false})
	h3.want(t, "POST", "/api/discord/dm", `{"userId":"42","message":"hello"}`, 500, `{"error":"Failed to send DM — user may not share a server with the bot or has DMs disabled"}`)
}

func TestRouteDeleteAndReaction(t *testing.T) {
	h := newHarness(t, map[string]any{"channel": textChannel, "message": false})
	h.api.on("GET /channels/700/messages/100", 200, `{"id":"100","channel_id":"700","content":"x","author":{"id":"1","username":"a"}}`)
	h.api.replies["DELETE /channels/700/messages/100"] = apiReply{status: 204}
	h.want(t, "DELETE", "/api/discord/channels/700/messages/100", "", 200, `{"ok":true}`)
	eqPaths(t, h.api.paths(), "GET /channels/700/messages/100", "DELETE /channels/700/messages/100")

	h2 := newHarness(t, map[string]any{"channel": textChannel, "message": true})
	h2.api.replies["PUT /channels/700/messages/100/reactions/%F0%9F%91%8D/@me"] = apiReply{status: 204}
	h2.api.replies["PUT /channels/700/messages/100/reactions/a%3Aparty%3A123456789012345678/@me"] = apiReply{status: 204}
	h2.want(t, "POST", "/api/discord/reaction", `{"channelId":"700","messageId":"100","emoji":"👍"}`, 200, `{"ok":true}`)
	h2.want(t, "POST", "/api/discord/reaction", `{"channelId":"700","messageId":"100","emoji":"<a:party:123456789012345678>"}`, 200, `{"ok":true}`)
	// A broken escape: resolvePartialEmoji throws before any request.
	h2.want(t, "POST", "/api/discord/reaction", `{"channelId":"700","messageId":"100","emoji":"%E4"}`, 200, `{"ok":false}`)
	eqPaths(t, h2.api.paths(),
		"PUT /channels/700/messages/100/reactions/%F0%9F%91%8D/@me",
		"PUT /channels/700/messages/100/reactions/a%3Aparty%3A123456789012345678/@me")
	if add := h2.node.op("done")["adds"].([]any)[0].(map[string]any); add["t"] != "react" || add["emoji"] != "👍" {
		t.Fatal(add)
	}

	// The message is gone: false, no PUT.
	h3 := newHarness(t, map[string]any{"channel": textChannel, "message": false})
	h3.want(t, "POST", "/api/discord/reaction", `{"channelId":"700","messageId":"100","emoji":"👍"}`, 200, `{"ok":false}`)
	eqPaths(t, h3.api.paths(), "GET /channels/700/messages/100")
}

func TestRouteMessages(t *testing.T) {
	h := newHarness(t, map[string]any{"channel": textChannel})
	h.api.on("GET /channels/700/messages", 200, `[
		{"id":"4194304","content":"second","author":{"id":"2","username":"b"},"attachments":[{"id":"1","url":"https://cdn/x.png"}]},
		{"id":"0","content":"first","author":{"id":"1","username":"a"},"attachments":[]}]`)
	h.node.authors = []any{
		map[string]any{"id": "2", "username": "b", "globalName": "Bee"},
		map[string]any{"id": "1", "username": "a", "globalName": nil},
	}
	h.want(t, "GET", "/api/discord/channels/700/messages?limit=abc&around=55", "", 200,
		`{"ok":true,"messages":[{"id":"0","author":"a","authorId":"1","content":"first","timestamp":"2015-01-01T00:00:00.000Z","attachments":[]},`+
			`{"id":"4194304","author":"Bee","authorId":"2","content":"second","timestamp":"2015-01-01T00:00:00.001Z","attachments":["https://cdn/x.png"]}]}`)
	eqPaths(t, h.api.paths(), "GET /channels/700/messages?limit=20&around=55")

	// Failures answer [].
	h2 := newHarness(t, map[string]any{"channel": textChannel})
	h2.api.on("GET /channels/700/messages", 403, `{"message":"Missing Access","code":50001}`)
	h2.want(t, "GET", "/api/discord/channels/700/messages?limit=5", "", 200, `{"ok":true,"messages":[]}`)
	eqPaths(t, h2.api.paths(), "GET /channels/700/messages?limit=5")
}

func TestRouteServers(t *testing.T) {
	h := newHarness(t, map[string]any{
		"guilds": []any{map[string]any{"id": "800", "name": "Cached", "memberCount": 3, "channels": []any{
			map[string]any{"id": "1", "name": "zeta", "type": 0},
			map[string]any{"id": "2", "name": "Alpha", "type": 2},
			map[string]any{"id": "3", "name": "cat", "type": 4},
			map[string]any{"id": "4", "name": "thread", "type": 11},
		}}},
		"channelIds": []string{"1", "2", "3", "4"},
		"locale":     "en-US",
	})
	h.api.on("GET /users/@me/guilds", 200, `[{"id":"800"},{"id":"801"},{"id":"800"}]`)
	h.api.on("GET /guilds/801", 200, `{"id":"801","name":"Fetched","member_count":9}`)
	h.api.on("GET /guilds/801/channels", 200, `[{"id":"20","name":"news","type":5,"guild_id":"801"},{"id":"21","name":"forum","type":15,"guild_id":"801"}]`)
	h.want(t, "GET", "/api/discord/servers", "", 200,
		`{"servers":[{"id":"800","name":"Cached","memberCount":3,"channels":[{"id":"2","name":"Alpha","type":"voice"},{"id":"1","name":"zeta","type":"text"}]},`+
			`{"id":"801","name":"Fetched","memberCount":9,"channels":[{"id":"20","name":"news","type":"5"}]}]}`)
	eqPaths(t, h.api.paths(), "GET /users/@me/guilds", "GET /guilds/801?with_counts=true", "GET /guilds/801/channels")

	h2 := newHarness(t, nil)
	h2.api.on("GET /users/@me/guilds", 403, `{"message":"Missing Access","code":50001}`)
	h2.want(t, "GET", "/api/discord/servers", "", 500, `{"error":"DiscordAPIError[50001]: Missing Access"}`)
}

func TestRouteStickers(t *testing.T) {
	h := newHarness(t, map[string]any{"guilds": []any{map[string]any{"id": "800", "name": "G", "channels": []any{}}}})
	h.api.on("GET /users/@me/guilds", 200, `[{"id":"800"},{"id":"802"}]`)
	h.api.on("GET /guilds/800/stickers", 200, `[{"id":"5","name":"wave"}]`)
	h.want(t, "GET", "/api/discord/stickers", "", 200, `{"ok":true,"stickers":[{"id":"5","name":"wave","guildId":"800","guildName":"G"}]}`)
	eqPaths(t, h.api.paths(), "GET /users/@me/guilds", "GET /guilds/800/stickers")

	h2 := newHarness(t, map[string]any{"guilds": []any{}})
	h2.api.on("GET /guilds/803", 200, `{"id":"803","name":"Other"}`)
	h2.api.on("GET /guilds/803/stickers", 200, `[]`)
	h2.want(t, "GET", "/api/discord/stickers?guildId=803", "", 200, `{"ok":true,"stickers":[]}`)
	eqPaths(t, h2.api.paths(), "GET /guilds/803?with_counts=true", "GET /guilds/803/stickers")
}

// --- the pieces ---

func TestReactionEmoji(t *testing.T) {
	for in, want := range map[string]string{
		"👍":                             "%F0%9F%91%8D",
		"123456789012345678":            "undefined:123456789012345678",
		"<:smile:123456789012345678>":   "smile:123456789012345678",
		"<a:dance:123456789012345678>":  "a:dance:123456789012345678",
		"%F0%9F%91%8D":                  "%F0%9F%91%8D",
		"a b(c)!*'~":                    "a%20b(c)!*'~",
		"<:ok:1>":                       "ok",
		"prefix :ab:123456789012345678": "ab:123456789012345678",
	} {
		got, ok := reactionEmoji(in)
		if !ok || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"%E4", "%E4%B8", "%zz", "%"} {
		if _, ok := reactionEmoji(bad); ok {
			t.Errorf("%q should be a URIError", bad)
		}
	}
}

func TestDiscordAPIErrorString(t *testing.T) {
	mk := func(status int, ct, body string) string {
		h := http.Header{}
		h.Set("Content-Type", ct)
		err := discordAPIError(&restResult{status: status, header: h, body: []byte(body)})
		var ce *callErr
		if !errors.As(err, &ce) {
			t.Fatal(err)
		}
		if ce.deferred {
			return "<defer>"
		}
		return ce.msg
	}
	for _, c := range []struct{ ct, body, want string }{
		{"application/json", `{"message":"Missing Access","code":50001}`, "DiscordAPIError[50001]: Missing Access"},
		{"application/json", `{"code":0}`, "DiscordAPIError[0]: Unknown Error"},
		{"application/json", `{"error":"invalid_grant","error_description":"bad"}`, "DiscordAPIError[invalid_grant]: bad"},
		{"application/json", `{}`, "DiscordAPIError[undefined]: No Description"},
		{"text/plain", `nope`, "DiscordAPIError[undefined]: No Description"},
		{"application/json", `{"code":50035,"message":"Invalid Form Body","errors":{"a":1}}`, "<defer>"},
		{"application/json", `[1]`, "<defer>"},
	} {
		if got := mk(400, c.ct, c.body); got != c.want {
			t.Errorf("%s: %q, want %q", c.body, got, c.want)
		}
	}
}

func TestSplitDiscordMessageMatchesNode(t *testing.T) {
	raw, err := os.ReadFile("testdata/chunks.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Text  string   `json:"text"`
		Parts []string `json:"parts"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		got := splitDiscordMessage(c.Text)
		if strings.Join(got, "\x00") != strings.Join(c.Parts, "\x00") || len(got) != len(c.Parts) {
			t.Errorf("case %d (%d chars): %d parts, want %d", i, len(c.Text), len(got), len(c.Parts))
		}
	}
}

func TestFileContentType(t *testing.T) {
	for in, want := range map[string]string{
		"\x89PNG\r\n\x1a\n":         "image/png",
		"GIF89a....":                "image/gif",
		"\xff\xd8\xff\xe0":          "image/jpeg",
		"hello":                     "application/octet-stream",
		"%PDF-1.4":                  "application/pdf",
		"PK\x03\x04":                "application/zip",
		"RIFF\x00\x00\x00\x00WEBPV": "image/webp",
		"\x00\x00\x00\x20ftypisom":  "video/mp4",
		"":                          "application/octet-stream",
	} {
		if got := fileContentType([]byte(in)); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}

func TestRouteArg(t *testing.T) {
	for in, want := range map[string]string{
		"%F0%9F%91%8D":             "%F0%9F%91%8D",
		"smile:123456789012345678": "smile%3A123456789012345678",
		"undefined:1":              "undefined%3A1",
		"a%20b(c)!*'~":             "a%2520b(c)!*'~",
		"plain_name-1":             "plain_name-1",
	} {
		if got := routeArg(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestDecodeURIComponent(t *testing.T) {
	for in, want := range map[string]string{"%41b": "Ab", "%E4%B8%AD": "中", "中%20": "中 ", "%25": "%"} {
		if got, ok := decodeURIComponent(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"%ED%A0%80", "%C0%80", "%E4%B8", "%E4中", "%4"} {
		if _, ok := decodeURIComponent(bad); ok {
			t.Errorf("%q decoded", bad)
		}
	}
}
