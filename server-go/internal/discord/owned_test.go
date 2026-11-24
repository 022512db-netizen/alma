package discord

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// fakeDiscordAll is the whole of Discord on one local server: the REST
// routes the owned bot uses and the gateway (an Upgrade request). Every
// request reaches it through rewrite — nothing leaves the machine.
type fakeDiscordAll struct {
	t     *testing.T
	srv   *httptest.Server
	conns chan *gwConn

	mu   sync.Mutex
	hits []string
}

func newFakeDiscordAll(t *testing.T) *fakeDiscordAll {
	f := &fakeDiscordAll{t: t, conns: make(chan *gwConn, 4)}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			ws, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			c := &gwConn{t: t, ws: ws, path: r.URL.RequestURI(), msgs: make(chan map[string]any, 64), closed: make(chan websocket.StatusCode, 1)}
			f.conns <- c
			for {
				_, data, err := ws.Read(context.Background())
				if err != nil {
					c.closed <- websocket.CloseStatus(err)
					return
				}
				var m map[string]any
				json.Unmarshal(data, &m)
				c.msgs <- m
			}
		}
		body, _ := io.ReadAll(r.Body)
		_ = body
		route := strings.TrimPrefix(r.URL.Path, "/api/v10")
		f.mu.Lock()
		f.hits = append(f.hits, r.Method+" "+route)
		f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bot test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"message":"401: Unauthorized","code":0}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && route == "/gateway/bot":
			fmt.Fprint(w, `{"url":"wss://gateway.invalid","shards":1,"session_start_limit":{"total":1000,"remaining":999,"reset_after":0,"max_concurrency":1}}`)
		case r.Method == http.MethodGet && strings.HasPrefix(route, "/channels/") && strings.Count(route, "/") == 2:
			id := strings.TrimPrefix(route, "/channels/")
			fmt.Fprintf(w, `{"id":%q,"type":1,"recipients":[{"id":"200","username":"u"}]}`, id)
		case r.Method == http.MethodGet && strings.Contains(route, "/messages/"):
			parts := strings.Split(route, "/")
			fmt.Fprintf(w, `{"id":%q,"channel_id":%q,"content":"x","author":{"id":"200","username":"u"},"attachments":[],"embeds":[],"mentions":[]}`, parts[4], parts[2])
		case r.Method == http.MethodPost && strings.HasSuffix(route, "/messages"):
			ch := strings.Split(route, "/")[2]
			fmt.Fprintf(w, `{"id":"900","channel_id":%q,"content":"ok","author":{"id":"100","username":"alma","bot":true},"attachments":[],"embeds":[],"mentions":[]}`, ch)
		case r.Method == http.MethodPost && strings.HasSuffix(route, "/typing"),
			r.Method == http.MethodPut && strings.Contains(route, "/reactions/"):
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"message":"Unknown","code":10003}`)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeDiscordAll) accept() *gwConn {
	f.t.Helper()
	select {
	case c := <-f.conns:
		return c
	case <-time.After(5 * time.Second):
		f.t.Fatal("the shard did not connect")
	}
	return nil
}

func (f *fakeDiscordAll) took() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	h := f.hits
	f.hits = nil
	return h
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// The bot Go owns logs in (GET /gateway/bot, identify), becomes ready,
// hands each new message to its hook once (a resent MESSAGE_CREATE is
// dropped), and its sends, typing and reactions are REST calls of its
// own — no Node anywhere (Config.RT fails the test if it is used).
func TestOwnedBotInGo(t *testing.T) {
	f := newFakeDiscordAll(t)
	rt := New(Config{
		HTTP: &http.Client{Transport: rewrite{f.srv.URL}},
		RT: func(context.Context, []byte) error {
			t.Error("the owned bot reached Node")
			return nil
		},
		Rand:           func() float64 { return 0 },
		ReconnectDelay: 10 * time.Millisecond,
		IdentifyWindow: 100 * time.Millisecond,
		Logf:           t.Logf,
	})
	t.Cleanup(rt.Close)

	var mu sync.Mutex
	var readies int
	var msgs []*jsonx.Object
	var records []string
	o := rt.NewOwned("Bot test-token", OwnHooks{
		Ready: func() { mu.Lock(); readies++; mu.Unlock() },
		Message: func(m *jsonx.Object) {
			mu.Lock()
			msgs = append(msgs, m)
			mu.Unlock()
		},
		Record: func(kind, ch, text, first, user string) {
			mu.Lock()
			records = append(records, kind+" "+ch+" "+text+" "+first)
			mu.Unlock()
		},
	})
	if err := o.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(o.Stop)
	if got := rt.Owned(); got != o {
		t.Fatalf("Owned() = %v", got)
	}
	c := f.accept()
	c.send(fmt.Sprintf(hello, 40000))
	id := c.recvOp(2)
	d, _ := id["d"].(map[string]any)
	if d["token"] != "test-token" || d["intents"] != float64(38401) {
		t.Fatalf("identify = %v", d)
	}
	c.send(`{"op":0,"t":"READY","s":1,"d":{"session_id":"s","resume_gateway_url":"wss://gateway.invalid","user":{"id":"100","username":"alma","bot":true},"guilds":[]}}`)
	waitFor(t, "ready", func() bool { mu.Lock(); defer mu.Unlock(); return readies == 1 })
	if !o.IsReady() || o.BotID() != "100" || o.BotUsername() != "alma" {
		t.Fatalf("ready=%v id=%q name=%q", o.IsReady(), o.BotID(), o.BotUsername())
	}
	if p := c.recvOp(3); p == nil {
		t.Fatal("no presence update")
	}

	dm := `{"op":0,"t":"MESSAGE_CREATE","s":%d,"d":{"id":"300","channel_id":"400","content":"hello","author":{"id":"200","username":"u"},"attachments":[],"embeds":[],"mentions":[]}}`
	c.send(fmt.Sprintf(dm, 2))
	c.send(fmt.Sprintf(dm, 3)) // the same message again
	waitFor(t, "the message", func() bool { mu.Lock(); defer mu.Unlock(); return len(msgs) >= 1 })
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	if len(msgs) != 1 || str(msgs[0].Val("content")) != "hello" {
		t.Fatalf("messages = %v", msgs)
	}
	mu.Unlock()
	if o.IsGuild(msgs[0]) || o.ChannelType("400") != 1 {
		t.Fatalf("DM read as guild / type %d", o.ChannelType("400"))
	}

	f.took()
	ctx := context.Background()
	ids := o.SendParts(ctx, "400", "hi there", "300")
	if len(ids) != 1 || ids[0] != "900" {
		t.Fatalf("SendParts = %v", ids)
	}
	o.Typing(ctx, "400")
	if !o.React(ctx, "400", "300", "👀") {
		t.Fatal("React failed")
	}
	hits := strings.Join(f.took(), "\n")
	for _, want := range []string{"POST /channels/400/messages", "POST /channels/400/typing", "PUT /channels/400/messages/300/reactions/"} {
		if !strings.Contains(hits, want) {
			t.Errorf("no %q in\n%s", want, hits)
		}
	}
	for _, h := range strings.Split(hits, "\n") {
		if strings.Contains(h, "gateway") {
			t.Errorf("unexpected %s", h)
		}
	}

	o.Stop()
	if rt.Owned() != nil {
		t.Fatal("Owned() after Stop")
	}
}

// A guild fetched without member_count (GET /guilds/:id) has no
// memberCount in the routes' state: undefined, not null (B91's
// servers-again line).
func TestOwnedStateLeavesUndefinedOut(t *testing.T) {
	rt := New(Config{HTTP: http.DefaultClient, Logf: t.Logf})
	t.Cleanup(rt.Close)
	o := rt.NewOwned("t", OwnHooks{})
	o.applyAdd(map[string]any{"t": "guild", "data": json.RawMessage(`{"id":"801","name":"Second"}`)}, map[string]any{})
	b, err := o.op(map[string]any{"op": "state", "route": "servers"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"name":"Second"`) || strings.Contains(string(b), "memberCount") {
		t.Fatalf("state %s", b)
	}
}
