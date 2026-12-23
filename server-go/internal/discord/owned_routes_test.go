package discord

import (
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
)

// ownedHarness is the routes with the bot Go's: any call to Node fails.
func ownedHarness(t *testing.T) (*harness, *Owned) {
	t.Helper()
	api := newFakeAPI(t)
	rt := New(Config{
		HTTP: &http.Client{Transport: rewrite{api.srv.URL}},
		Rand: func() float64 { return 0.5 },
		Logf: t.Logf,
	})
	t.Cleanup(rt.Close)
	o := rt.NewOwned("t", OwnHooks{})
	rt.owned.Store(o)
	reg := router.New("")
	rt.Register(reg)
	return &harness{api: api, reg: reg}, o
}

// The channel's messages with an emoji in them, escaped as a pair: Go read
// any \ud8xx as one it could not answer and handed the request to Node,
// which has no bot and said "Discord bot not active" (Discord: tory).
func TestOwnedRouteMessagesWithEmoji(t *testing.T) {
	h, o := ownedHarness(t)
	h.api.on("GET /channels/700", 200, `{"id":"700","type":0,"guild_id":"800","name":"general"}`)
	h.api.on("GET /channels/700/messages", 200, `[
		{"id":"4194304","channel_id":"700","content":"\u597d \ud83d\ude00","author":{"id":"2","username":"b","global_name":"Bee \ud83d\udc1d"},"attachments":[]},
		{"id":"0","channel_id":"700","content":"half \ud83d","author":{"id":"1","username":"a","global_name":null},"attachments":[]}]`)
	o.guildIDs = append(o.guildIDs, "800")
	o.guilds["800"] = &ownGuild{id: "800"}
	h.want(t, "GET", "/api/discord/channels/700/messages?limit=5", "", 200,
		`{"ok":true,"messages":[{"id":"0","author":"a","authorId":"1","content":"half `+"\ufffd"+`","timestamp":"2015-01-01T00:00:00.000Z","attachments":[]},`+
			`{"id":"4194304","author":"Bee 🐝","authorId":"2","content":"好 😀","timestamp":"2015-01-01T00:00:00.001Z","attachments":[]}]}`)
}

// What Go cannot read is not Node's either while the bot is Go's: the
// answer says so, and never that the bot is not active.
func TestOwnedRoutesNeverReachNode(t *testing.T) {
	h, _ := ownedHarness(t)
	h.api.on("GET /channels/700", 200, `{"id":"700","type":1,"recipients":[{"id":"9","username":"u"}]}`)
	h.api.on("GET /channels/700/messages", 200, `[{"id":"1","content":"no author","attachments":[]}]`)
	h.api.on("POST /channels/700/messages", 400, `{"message":"Invalid Form Body","code":50035,"errors":{"content":{"_errors":[{"code":"BASE_TYPE_MAX_LENGTH","message":"Must be 2000 or fewer in length."}]}}}`)
	for _, c := range [][3]string{
		{"GET", "/api/discord/channels/700/messages", ""},
		{"GET", "/api/discord/channels/700/messages?limit[a]=1", ""},
		{"POST", "/api/discord/channels/700/send", `{"message":5}`},
		{"POST", "/api/discord/channels/700/send", `{"message":"hi"}`},
	} {
		w, err := h.do(t, c[0], c[1], c[2])
		if err != nil {
			t.Fatalf("%v: %v", c, err)
		}
		if w.Code != 500 || strings.Contains(w.Body.String(), "not active") {
			t.Errorf("%v: %d %s", c, w.Code, w.Body)
		}
	}
}

func TestHasLoneSurrogate(t *testing.T) {
	for s, want := range map[string]bool{
		`"plain"`:                false,
		`"\ud83d\ude00"`:         false,
		`"\uD83D\uDE00\n\u597d"`: false,
		`"\ud83d"`:               true,
		`"\ude00\ud83d"`:         true,
		`"\ud83d\ud83d\ude00"`:   true,
		`"\\ud83d"`:              false, // a backslash, then the letters
		`"\ud83d\\ude00"`:        true,
		`"\ud83`:                 false,
	} {
		if got := hasLoneSurrogate([]byte(s)); got != want {
			t.Errorf("%s: %v", s, got)
		}
	}
}
