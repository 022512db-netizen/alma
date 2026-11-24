package discord

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// simpleHash is discord-bridge.ts's (h*31 + c)|0 over UTF-16 units; the
// values are Java's String.hashCode, as unsigned hex.
func TestSimpleHashMatchesNode(t *testing.T) {
	for in, want := range map[string]string{
		"":                       "0",
		"hello":                  "5e918d2",
		"a b\nc":                 "566e53c",
		"你好 😀":                   "8752fe46",
		strings.Repeat("x", 100): "642d2e00",
	} {
		if got := simpleHash(in); got != want {
			t.Errorf("simpleHash(%q) = %s, want %s", in, got, want)
		}
	}
	// \r\n → \n, runs of spaces and tabs → one space, trimmed.
	if a, b := sendDedupKey("1", "  a \t b\r\nc ", ""), sendDedupKey("1", "a b\nc", ""); a != b {
		t.Errorf("%s != %s", a, b)
	}
	if k := sendDedupKey("7", "hello", "42"); k != "7:42:5e918d2" {
		t.Errorf("key %s", k)
	}
}

func TestSendDedupClaimRelease(t *testing.T) {
	now := 1000.0
	rt := New(Config{Now: func() float64 { return now }})
	defer rt.Close()
	c, ok := rt.ClaimSend("1", "hi", "")
	if !ok || c != 1000 {
		t.Fatal(c, ok)
	}
	if _, ok := rt.ClaimSend("1", " hi ", ""); ok {
		t.Fatal("the same send within 10 s was claimed again")
	}
	if _, ok := rt.ClaimSend("1", "hi", "9"); !ok {
		t.Fatal("another reply target is another send")
	}
	rt.ReleaseSend("1", "hi", "", 999) // not the key's claim
	if _, ok := rt.ClaimSend("1", "hi", ""); ok {
		t.Fatal("a stale release dropped the claim")
	}
	rt.ReleaseSend("1", "hi", "", c)
	if _, ok := rt.ClaimSend("1", "hi", ""); !ok {
		t.Fatal("a released claim still suppressed")
	}
	now += 10_000
	if _, ok := rt.ClaimSend("1", "hi", ""); !ok {
		t.Fatal("a claim 10 s old still suppressed")
	}
	if len(rt.sends.sent) != 2 {
		t.Fatalf("the cleanup kept %v", rt.sends.sent)
	}
}

// With the dedup in Go (state dedupGo), the send route claims from this
// package's table: a second identical send is suppressed with no request,
// and a deferred send gives its claim back here, not to Node.
func TestRouteSendDedupInGo(t *testing.T) {
	h := newHarness(t, map[string]any{"channel": textChannel, "dedupGo": true})
	h.api.on("POST /channels/700/messages", 200, `{"id":"501","channel_id":"700","content":"x"}`)
	h.want(t, "POST", "/api/discord/channels/700/send", `{"message":"hi"}`, 200, `{"ok":true,"messageId":"501","messageIds":["501"],"parts":1}`)
	h.want(t, "POST", "/api/discord/channels/700/send", `{"message":"hi"}`, 500, `{"error":"Failed to send message to channel"}`)
	eqPaths(t, h.api.paths(), "POST /channels/700/messages")

	h2 := newHarness(t, map[string]any{"channel": map[string]any{"type": 99, "partial": false}, "dedupGo": true})
	h2.wantDefer(t, "POST", "/api/discord/channels/700/send", `{"message":"hi"}`)
	if h2.node.op("release") != nil {
		t.Fatal("a Go claim was released to Node")
	}
	h2.node.state["channel"] = textChannel
	h2.api.on("POST /channels/700/messages", 200, `{"id":"5","channel_id":"700"}`)
	h2.want(t, "POST", "/api/discord/channels/700/send", `{"message":"hi"}`, 200, `{"ok":true,"messageId":"5","messageIds":["5"],"parts":1}`)
}

func brainRT(t *testing.T) (*Runtime, *fakeAPI, *fakeNode) {
	api := newFakeAPI(t)
	node := &fakeNode{state: map[string]any{}}
	rt := New(Config{
		HTTP:  &http.Client{Transport: rewrite{api.srv.URL}},
		Rand:  func() float64 { return 0.5 },
		Route: node.route,
		Logf:  t.Logf,
	})
	t.Cleanup(rt.Close)
	return rt, api, node
}

func brainState(ch any) BrainState {
	st := baseState()
	st["channel"] = ch
	b, _ := json.Marshal(st)
	return b
}

// The brain's send makes discord.js's requests for a cached channel, and
// defers to Node where discord.js would ask the API first.
func TestBrainSend(t *testing.T) {
	rt, api, node := brainRT(t)
	api.on("POST /channels/700/messages", 200, `{"id":"501","channel_id":"700"}`)
	text := strings.Repeat("word ", 500)
	ids, err := rt.BrainSend(context.Background(), brainState(textChannel), "700", text, "42")
	if err != nil || len(ids) != 2 || ids[0] != "501" {
		t.Fatal(ids, err)
	}
	eqPaths(t, api.paths(), "POST /channels/700/messages", "POST /channels/700/messages")
	if !strings.Contains(api.hits[0].body, `"message_reference":{"message_id":"42"`) || strings.Contains(api.hits[1].body, "message_reference") {
		t.Fatal(api.hits[0].body, api.hits[1].body)
	}
	if len(node.ops) != 0 {
		t.Fatalf("Node was asked %v", node.ops)
	}
	for _, st := range []BrainState{nil, brainState(nil), brainState(map[string]any{"type": 1, "partial": true}), brainState(map[string]any{"type": 99, "partial": false})} {
		if _, err := rt.BrainSend(context.Background(), st, "700", "x", ""); !errors.Is(err, ErrDefer) {
			t.Errorf("%s: %v, want defer", st, err)
		}
	}
	// A voice channel's category (no 'send'): null, no request.
	if ids, err := rt.BrainSend(context.Background(), brainState(map[string]any{"type": 4, "partial": false}), "700", "x", ""); ids != nil || err != nil {
		t.Fatal(ids, err)
	}
	// A 401 fails the send and tells Node the token is gone.
	api.on("POST /channels/9/messages", 401, `{"message":"401: Unauthorized","code":0}`)
	if ids, err := rt.BrainSend(context.Background(), brainState(textChannel), "9", "x", ""); ids != nil || err != nil {
		t.Fatal(ids, err)
	}
	if d := node.op("done"); d == nil || d["unauthorized"] != true {
		t.Fatalf("done %v", d)
	}
}

func TestBrainTyping(t *testing.T) {
	rt, api, _ := brainRT(t)
	api.replies["POST /channels/700/typing"] = apiReply{status: 204}
	if err := rt.BrainTyping(context.Background(), brainState(textChannel), "700"); err != nil {
		t.Fatal(err)
	}
	eqPaths(t, api.paths(), "POST /channels/700/typing")
	if api.hits[0].body != "" || api.hits[0].header.Get("Content-Type") != "" {
		t.Fatalf("typing body %q %v", api.hits[0].body, api.hits[0].header)
	}
	if err := rt.BrainTyping(context.Background(), brainState(nil), "700"); !errors.Is(err, ErrDefer) {
		t.Fatal(err)
	}
}
