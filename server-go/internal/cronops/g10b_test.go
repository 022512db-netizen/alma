package cronops

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

func TestConversationTranscript(t *testing.T) {
	msgs := parse(t, `[
		{"createdAt":"2026-01-01T00:00:00.000Z","message":{"role":"user","parts":[{"type":"text","text":"  hello "},{"type":"reasoning","text":"x"},{"type":"text","text":" "},{"type":"text","text":"again"}]}},
		{"createdAt":"","message":{"role":"assistant","parts":[{"type":"text","text":"hi"}]}},
		{"message":{"role":"system","parts":[{"type":"text","text":"sys"}]}},
		{"message":null},
		{"message":{"role":"user","parts":[{"type":"text","text":"[System Event - CronJob \"x\"]"}]}},
		{"message":{"role":"user","parts":[]}}
	]`).([]any)
	got, ok := ConversationTranscript(msgs)
	want := "## user · 2026-01-01T00:00:00.000Z\n\nhello\n\nagain\n\n## assistant\n\nhi"
	if !ok || got != want {
		t.Fatalf("got %q %v\nwant %q", got, ok, want)
	}
	if _, ok := ConversationTranscript(parse(t, `[{"message":{"role":"user","parts":[{"type":"text","text":"my api_key: abc"}]}}]`).([]any)); ok {
		t.Fatal("a keyed secret is Node's to mask")
	}
	if _, ok := ConversationTranscript(parse(t, `[null]`).([]any)); ok {
		t.Fatal("a null row throws in Node")
	}
	// The last 400 blocks.
	var many []any
	for i := 0; i < 405; i++ {
		many = append(many, parse(t, `{"message":{"role":"user","parts":[{"type":"text","text":"m`+string(rune('a'+i%26))+`"}]}}`))
	}
	got, _ = ConversationTranscript(many)
	if n := strings.Count(got, "## user"); n != 400 || !strings.HasPrefix(got, "## user\n\nmf") {
		t.Fatalf("%d blocks, starts %q", n, got[:12])
	}
}

func TestMayHoldSecret(t *testing.T) {
	for s, want := range map[string]bool{
		"plain words":                          false,
		"the token is good":                    false,
		"token: x":                             true,
		`"apiKey" = 1`:                         true,
		"PASSWORD =":                           true,
		"Authorization: Bearer abc":            true,
		"ghp_abcdefghijklmnop1234":             true,
		"sk-ant-abcdefghijklmnopqrstu":         true,
		"AKIA0123456789ABCDEF":                 true,
		"AKIA0123456789ABCDEFG":                false,
		"eyJhbGciOiJI.eyJzdWIiOiIx.SflKxwRJSM": true,
	} {
		if got := MayHoldSecret(s); got != want {
			t.Errorf("MayHoldSecret(%q) = %v", s, got)
		}
	}
}

func TestWriteConversationFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "conversation-snapshots")
	now := time.UnixMilli(1767225600123)
	if err := os.MkdirAll(filepath.Join(dir, "old-dir"), 0o777); err != nil {
		t.Fatal(err)
	}
	old, fresh := filepath.Join(dir, "old.md"), filepath.Join(dir, "fresh.md")
	for _, p := range []string{old, fresh} {
		os.WriteFile(p, []byte("x"), 0o666)
	}
	os.Chtimes(old, now.Add(-8*24*time.Hour), now.Add(-8*24*time.Hour))
	os.Chtimes(filepath.Join(dir, "old-dir"), now.Add(-8*24*time.Hour), now.Add(-8*24*time.Hour))
	os.Chtimes(fresh, now.Add(-6*24*time.Hour), now.Add(-6*24*time.Hour))
	file, err := WriteConversationFile(dir, "th/é😀", "body", now)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "th____-1767225600123.md"); file != want {
		t.Fatalf("file %s, want %s", file, want)
	}
	b, _ := os.ReadFile(file)
	if string(b) != "# Conversation th/é😀\n\nOldest first; the latest message is at the end.\n\nbody\n" {
		t.Fatalf("content %q", b)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("a week-old snapshot is swept")
	}
	for _, p := range []string{fresh, filepath.Join(dir, "old-dir")} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
}

func TestSnapshotName(t *testing.T) {
	if got := snapshotName("a.b-c_D9 é/😀"); got != "a.b-c_D9_____" {
		t.Fatalf("%q", got)
	}
}

func TestDeliveryChunks(t *testing.T) {
	if got := DeliveryChunks("", 4); got != nil {
		t.Fatalf("%q", got)
	}
	if got := strings.Join(DeliveryChunks("abcdefghij", 4), "|"); got != "abcd|efgh|ij" {
		t.Fatalf("%q", got)
	}
	// "abc😀" is 5 UTF-16 units; the pair is not split at 4.
	if got := strings.Join(DeliveryChunks("abc😀de", 4), "|"); got != "abc|😀de" {
		t.Fatalf("%q", got)
	}
}

type tgCall struct{ method, url, ctype, body string }

func tgOps(t *testing.T, token string, answer func(i int) (*providers.FetchResult, error)) (*Ops, *[]tgCall) {
	var calls []tgCall
	o := &Ops{
		Settings: func(context.Context) (*jsonx.Object, error) {
			v, _ := jsonx.Parse([]byte(`{"telegram":{"botToken":` + token + `}}`))
			s, _ := jsonx.AsObject(v)
			return s, nil
		},
		Telegram: func(_ context.Context, method, url string, h []providers.Header, body []byte) (*providers.FetchResult, error) {
			ct := ""
			for _, x := range h {
				if x.Name == "Content-Type" {
					ct = x.Value
				}
			}
			calls = append(calls, tgCall{method, url, ct, string(body)})
			return answer(len(calls) - 1)
		},
	}
	return o, &calls
}

func receipt(status int, body string) *providers.FetchResult {
	return &providers.FetchResult{Status: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: []byte(body)}
}

func TestDeliverTelegram(t *testing.T) {
	ok := func(int) (*providers.FetchResult, error) {
		return receipt(200, `{"ok":true,"result":{"message_id":7}}`), nil
	}
	o, calls := tgOps(t, `"T0K"`, ok)
	text := strings.Repeat("x", 4001)
	out, handled, err := o.Handle("deliver", obj("platform", "telegram", "target", float64(-100123), "text", text))
	if err != nil || !handled || string(jsonx.Marshal(out)) != "{}" {
		t.Fatalf("%v %v %v", out, handled, err)
	}
	if len(*calls) != 2 {
		t.Fatalf("%d calls", len(*calls))
	}
	c := (*calls)[0]
	if c.method != "POST" || c.url != "https://api.telegram.org/botT0K/sendMessage" || c.ctype != "application/json" ||
		c.body != `{"chat_id":-100123,"text":"`+strings.Repeat("x", 4000)+`"}` || (*calls)[1].body != `{"chat_id":-100123,"text":"x"}` {
		t.Fatalf("call %+v", c)
	}

	for _, tc := range []struct {
		name, token string
		res         *providers.FetchResult
		want        string
	}{
		{"no token", `""`, nil, "Telegram bot token not configured (Settings → Telegram)"},
		{"http", `"t"`, receipt(401, `{"ok":false}`), "Telegram delivery HTTP 401"},
		{"not json", `"t"`, receipt(200, `<html>`), "Telegram delivery: the receipt is not JSON"},
		{"not ok", `"t"`, receipt(200, `{"ok":false,"result":{}}`), "Telegram did not acknowledge message delivery"},
		{"no result", `"t"`, receipt(200, `{"ok":true}`), "Telegram did not acknowledge message delivery"},
		{"bad id", `"t"`, receipt(200, `{"ok":true,"result":{"message_id":1.5}}`), "Telegram delivery has no valid message receipt"},
	} {
		o, _ := tgOps(t, tc.token, func(int) (*providers.FetchResult, error) { return tc.res, nil })
		_, handled, err := o.Handle("deliver", obj("platform", "telegram", "target", "@c", "text", "hi"))
		if !handled || err == nil || err.Error() != tc.want {
			t.Errorf("%s: %v %v", tc.name, handled, err)
		}
	}

	// A fetch the wire leaves to Node: the unsent chunks go to Node.
	o, _ = tgOps(t, `"t"`, func(i int) (*providers.FetchResult, error) {
		if i == 1 {
			return nil, providers.ErrUnportedFetch
		}
		return ok(i)
	})
	b := obj("target", "@c", "text", strings.Repeat("a", 4000)+"bc")
	if _, handled, err := o.Handle("deliver", b); handled || err != nil || b.Val("text") != "bc" {
		t.Fatalf("deferred rest: %v %v %v", handled, err, b.Val("text"))
	}
	// Discord, WeChat, and a Node-owned telegram group are Node's.
	for _, b := range []*jsonx.Object{obj("platform", "discord", "target", "1", "text", "x"), obj("platform", "weixin", "target", "1", "text", "x")} {
		if _, handled, _ := o.Handle("deliver", b); handled {
			t.Fatalf("%v handled", b.Val("platform"))
		}
	}
	o.Telegram = nil
	if _, handled, _ := o.Handle("deliver", obj("target", "1", "text", "x")); handled {
		t.Fatal("no Go telegram")
	}
	o, _ = tgOps(t, `"t"`, func(int) (*providers.FetchResult, error) { return nil, errors.New("boom") })
	if _, _, err := o.Handle("deliver", obj("target", "1", "text", "x")); err == nil || err.Error() != "boom" {
		t.Fatalf("network error: %v", err)
	}
}
