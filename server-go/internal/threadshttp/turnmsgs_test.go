package threadshttp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func turnObjs(t *testing.T, s string) []*jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	var out []*jsonx.Object
	for _, m := range v.([]any) {
		out = append(out, m.(*jsonx.Object))
	}
	return out
}

func asAny(ms []*jsonx.Object) []any {
	out := make([]any, len(ms))
	for i, m := range ms {
		out[i] = m
	}
	return out
}

const helloLine = `{"type":"text","text":"[Message sent-at: 2026-01-01 00:00:00 Thu (UTC, UTC+00:00) host local time; sender timezone not recorded (= 2026-01-01T00:00:00.000Z); message time is not event/due/completion time.]"}`

// TestG7cTurnMessages: the read, the sent-at stamps in Node's key order,
// the retry slice, the ephemeral context and QuickChat.
func TestG7cTurnMessages(t *testing.T) {
	db, _, _ := setupB26(t)
	settled(t, db)
	ctx := context.Background()
	got, err := TurnMessages(ctx, db, "t", TurnHistoryInput{HostZone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":"u","role":"user","parts":[` + helloLine + `,{"type":"text","text":"hello world"}],"metadata":{"sentAt":"2026-01-01T00:00:00.000Z"}},` +
		`{"id":"a","role":"assistant","parts":[{"type":"reasoning","text":"hm","state":"streaming"},{"type":"text","text":"hi"}],"metadata":{"sentAt":"2026-01-01T00:00:01.000Z"}}]`
	if s := string(jsonx.Marshal(got.Messages)); s != want {
		t.Fatalf("messages:\n%s\nwant\n%s", s, want)
	}
	if got.Thread.Val("id") != "t" {
		t.Fatalf("thread: %v", got.Thread.Val("id"))
	}

	got, err = TurnMessages(ctx, db, "t", TurnHistoryInput{HostZone: "UTC", RetryOf: "a", Ephemeral: "CTX"})
	if err != nil {
		t.Fatal(err)
	}
	want = `[{"id":"u","role":"user","parts":[{"type":"text","text":"CTX\n\n[Message sent-at: 2026-01-01 00:00:00 Thu (UTC, UTC+00:00) host local time; sender timezone not recorded (= 2026-01-01T00:00:00.000Z); message time is not event/due/completion time.]"},{"type":"text","text":"hello world"}],"metadata":{"sentAt":"2026-01-01T00:00:00.000Z"}}]`
	if s := string(jsonx.Marshal(got.Messages)); s != want {
		t.Fatalf("retry + ephemeral:\n%s", s)
	}
	// Retrying the first message keeps everything (sliceBeforeRetriedMessage).
	got, err = TurnMessages(ctx, db, "t", TurnHistoryInput{HostZone: "UTC", RetryOf: "u"})
	if err != nil || len(got.Messages) != 2 {
		t.Fatalf("retry of the first: %v %v", got, err)
	}

	// G27 slice 4: Go's QuickChat snippet goes before the ephemeral context.
	snip, none := "SNIP", ""
	got, err = TurnMessages(ctx, db, "t", TurnHistoryInput{HostZone: "UTC", RetryOf: "a", Ephemeral: "CTX", QuickChat: true, Snippet: &snip})
	if err != nil {
		t.Fatal(err)
	}
	if s := string(jsonx.Marshal(got.Messages)); !strings.Contains(s, `{"type":"text","text":"SNIP\n\nCTX\n\n[Message sent-at: `) {
		t.Fatalf("quick chat snippet:\n%s", s)
	}
	got, err = TurnMessages(ctx, db, "t", TurnHistoryInput{HostZone: "UTC", RetryOf: "a", QuickChat: true, Snippet: &none})
	if err != nil || !strings.Contains(string(jsonx.Marshal(got.Messages)), `{"type":"text","text":"[Message sent-at: `) {
		t.Fatalf("quick chat, no snippet: %v", err)
	}
	for name, in := range map[string]TurnHistoryInput{
		"quick chat": {HostZone: "UTC", QuickChat: true},
	} {
		if _, err := TurnMessages(ctx, db, "t", in); !errors.Is(err, ErrTurnMessagesNode) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := TurnMessages(ctx, db, "none", TurnHistoryInput{HostZone: "UTC"}); err == nil || err.Error() != "no thread" {
		t.Fatalf("no thread: %v", err)
	}
}

// TestG7cUIMessage: a split row's metadata, notes on a message without
// parts or metadata, a summary.
func TestG7cUIMessage(t *testing.T) {
	src := func(s string) *jsonx.Object { return turnObjs(t, "["+s+"]")[0] }
	m := &effMsg{role: "assistant", sentAt: "S", zone: "Asia/Tokyo", before: 1, parts: []any{textPart("kept")}, hasParts: true,
		src: src(`{"id":"x","role":"assistant","metadata":{"k":1},"parts":[{"type":"text","text":"gone"},{"type":"text","text":"kept"}]}`)}
	o, err := uiMessage(m)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(jsonx.Marshal(o)); s != `{"id":"x","role":"assistant","metadata":{"k":1,"compactedPartsBefore":1,"sentAt":"S","sentAtTimeZone":"Asia/Tokyo"},"parts":[{"type":"text","text":"kept"}]}` {
		t.Fatal(s)
	}
	m = &effMsg{role: "user", sentAt: "S", notes: true, parts: []any{textPart("line"), textPart("note")}, hasParts: true, src: src(`{"role":"user"}`)}
	if o, _ = uiMessage(m); string(jsonx.Marshal(o)) != `{"role":"user","parts":[{"type":"text","text":"line"},{"type":"text","text":"note"}],"metadata":{"sentAt":"S"}}` {
		t.Fatal(string(jsonx.Marshal(o)))
	}
	m.notes = false
	if o, _ = uiMessage(m); string(jsonx.Marshal(o)) != `{"role":"user","metadata":{"sentAt":"S"},"parts":[{"type":"text","text":"line"},{"type":"text","text":"note"}]}` {
		t.Fatal(string(jsonx.Marshal(o)))
	}
	m = &effMsg{role: "assistant", sentAt: "S", src: src(`{"role":"assistant","metadata":"str"}`)}
	if _, err := uiMessage(m); !errors.Is(err, ErrTurnMessagesNode) {
		t.Fatalf("string metadata: %v", err)
	}
	m = &effMsg{role: "user", summary: true, parts: []any{textPart("sum")}, src: src(`{"id":"i","role":"assistant","parts":[]}`)}
	if o, _ = uiMessage(m); string(jsonx.Marshal(o)) != `{"id":"i","role":"user","parts":[{"type":"text","text":"sum"}],"metadata":{"isCompactionSummary":true}}` {
		t.Fatal(string(jsonx.Marshal(o)))
	}
}

// TestG7cChannelStrip: every user message but the last loses its embedded
// context; the text part is rebuilt as {type, text}.
func TestG7cChannelStrip(t *testing.T) {
	msgs := turnObjs(t, `[
		{"role":"user","parts":[{"type":"file"},{"type":"text","text":"[System: hint [x]]\n\n[From: bob] hi","extra":1}]},
		{"role":"user","parts":[{"type":"text","text":"a ⚠️ RECENT GROUP CHAT HISTORY\nx\n---END HISTORY---  b [SENDER PROFILE — z][/SENDER PROFILE] "}]},
		{"role":"user","parts":[{"type":"text","text":"[System: a]\n\nPEOPLE x"}]},
		{"role":"assistant","parts":[{"type":"text","text":"RECENT CHAT HISTORY ---END HISTORY---"}]},
		{"role":"user","parts":[{"type":"text","text":"RECENT CHAT HISTORY ---END HISTORY--- last"}]}
	]`)
	out, err := stripChannelContext(msgs)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"role":"user","parts":[{"type":"file"},{"type":"text","text":"[From: bob] hi"}]},` +
		`{"role":"user","parts":[{"type":"text","text":"a b"}]},` +
		`{"role":"user","parts":[{"type":"text","text":"[System: a]\n\nPEOPLE x"}]},` +
		`{"role":"assistant","parts":[{"type":"text","text":"RECENT CHAT HISTORY ---END HISTORY---"}]},` +
		`{"role":"user","parts":[{"type":"text","text":"RECENT CHAT HISTORY ---END HISTORY--- last"}]}]`
	if s := string(jsonx.Marshal(asAny(out))); s != want {
		t.Fatalf("strip:\n%s", s)
	}
}

// TestG7cNotices: a marked notice becomes a user message of its own, or
// goes with noContext or no text.
func TestG7cNotices(t *testing.T) {
	msgs := turnObjs(t, `[
		{"id":"n1","role":"assistant","parts":[{"type":"text","text":"a"},{"type":"reasoning","text":"r"},{"type":"text","text":"b"}],"metadata":{"threadNotice":true,"sentAt":"S"}},
		{"id":"n2","role":"assistant","parts":[{"type":"text","text":"x"}],"metadata":{"threadNotice":true,"noContext":true}},
		{"id":"n3","role":"assistant","parts":[{"type":"text","text":""}],"metadata":{"threadNotice":true}},
		{"id":"n4","role":"user","parts":[],"metadata":{"threadNotice":true}}
	]`)
	out, err := noticesForModel(msgs)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":"n1","role":"user","parts":[{"type":"text","text":"` + ThreadNoticePrefix + `\n\na\n\nb"}]},{"id":"n4","role":"user","parts":[],"metadata":{"threadNotice":true}}]`
	if s := string(jsonx.Marshal(out)); s != want {
		t.Fatalf("notices:\n%s", s)
	}
}
