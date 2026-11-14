package threadshttp

import (
	"context"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestB47ReactionEmoji(t *testing.T) {
	for _, c := range []struct {
		v  any
		ok bool
	}{
		{"👍", true}, {"❤️", true}, {"🇯🇵", true}, {"👩🏽‍💻", true}, {"©", true},
		{"", false}, {" 👍", false}, {"👍 ", false}, {"👍 👍", false}, {"a", false},
		{"1", false}, {"#", false}, {5, false}, {nil, false},
		{strings.Repeat("👍", 16), true}, {strings.Repeat("👍", 16) + "a", false},
	} {
		if _, ok := validReactionEmoji(c.v); ok != c.ok {
			t.Errorf("%q: %v, want %v", c.v, ok, c.ok)
		}
	}
}

// TestB47SetReaction: Node's checks in its order, the merge into the
// metadata, the enriched reply and broadcast, the time-clue op for a user
// row; anything Go does not read as Node does defers.
func TestB47SetReaction(t *testing.T) {
	db, reg, svc := setupB26(t)
	node := &b29Node{resp: func(*jsonx.Object) *jsonx.Object { return statusBody(200, map[string]any{"ok": true}) }}
	svc.Node = node.call
	var events []string
	svc.ThreadSync = func(_ context.Context, typ string, data any) error {
		events = append(events, typ+" "+string(jsonx.Marshal(data)))
		return nil
	}
	obj := func(target, body string, status int) string {
		return string(jsonx.Marshal(routetest.Obj(t, reg, "POST", target, body, status)))
	}
	def := func(target, body string) { isDefer(t, reg, "POST", target, body) }
	thread(t, db, "t", "T", `{}`)
	message(t, db, "a1", "t", "", "2026-01-01T00:00:01.000Z", "2026-01-01T00:00:01.000Z")
	message(t, db, "a2", "t", "a1", "2026-01-01T00:00:02.000Z", "2026-01-01T00:00:02.000Z")
	exec(t, db, `UPDATE chat_messages SET message = '{"role":"assistant","parts":[{"type":"text","text":"x"}]}', metadata = '{"model":"m","reactions":[{"emoji":"🎉","reactedAt":"r","by":"assistant"},{"emoji":"🎉"},"x",{"emoji":"no"}],"usage":{"inputTokens":1}}' WHERE id = 'a2'`)
	const p = "/api/messages/a2/reactions"

	for _, c := range []struct{ body, want string }{
		{``, `{"error":"Invalid emoji"}`},
		{`{"emoji":"x","op":"add"}`, `{"error":"Invalid emoji"}`},
		{`{"emoji":"👍"}`, `{"error":"op must be 'add' or 'remove'"}`},
		{`{"emoji":"👍","op":"toggle"}`, `{"error":"op must be 'add' or 'remove'"}`},
	} {
		if got := obj(p, c.body, 400); got != c.want {
			t.Errorf("%s: %s", c.body, got)
		}
	}
	if got := obj("/api/messages/none/reactions", `{"emoji":"👍","op":"add"}`, 404); got != `{"error":"Message not found"}` {
		t.Fatalf("missing: %s", got)
	}
	def(p, `[1]`)

	got := routetest.Obj(t, reg, "POST", p, `{"emoji":"👍","op":"add"}`, 200)
	meta := got.Val("metadata").(*jsonx.Object)
	rs := string(jsonx.Marshal(meta.Val("reactions")))
	if !strings.HasPrefix(rs, `[{"emoji":"🎉","reactedAt":"r","by":"assistant"},{"emoji":"👍","reactedAt":"20`) {
		t.Fatalf("reactions: %s", rs)
	}
	if meta.Val("slotId") != "a1" || meta.Val("versionIndex") != float64(1) || meta.Val("versionCount") != float64(2) || meta.Val("model") != "m" {
		t.Fatalf("metadata: %s", jsonx.Marshal(meta))
	}
	if len(events) != 1 || !strings.HasPrefix(events[0], `message_updated {"id":"a2"`) {
		t.Fatalf("events: %v", events)
	}
	var stored string
	_ = db.QueryRow(`SELECT metadata FROM chat_messages WHERE id = 'a2'`).Scan(&stored)
	if strings.Contains(stored, "versionIndex") || !strings.HasPrefix(stored, `{"model":"m","reactions":[{"emoji":"🎉"`) || !strings.HasSuffix(stored, `"usage":{"inputTokens":1}}`) {
		t.Fatalf("stored: %s", stored)
	}
	if node.count() != 0 {
		t.Fatalf("assistant row: Node called %d times", node.count())
	}
	if got := obj(p, `{"emoji":"🎉","op":"remove"}`, 200); !strings.Contains(got, `"reactions":[{"emoji":"👍"`) {
		t.Fatalf("remove: %s", got)
	}
	obj(p, `{"emoji":"🎉","op":"remove"}`, 200) // absent: unchanged

	// The cap: 12 distinct emoji.
	var list []string
	for i := 0; i < 12; i++ {
		list = append(list, `{"emoji":"`+string(rune(0x1F600+i))+`"}`)
	}
	exec(t, db, `UPDATE chat_messages SET metadata = ? WHERE id = 'a1'`, `{"reactions":[`+strings.Join(list, ",")+`]}`)
	if got := obj("/api/messages/a1/reactions", `{"emoji":"👍","op":"add"}`, 409); got != `{"error":"Too many reactions on this message"}` {
		t.Fatalf("cap: %s", got)
	}
	obj("/api/messages/a1/reactions", `{"emoji":"😀","op":"add"}`, 200) // present: unchanged
	if node.count() != 1 {                                             // a1 is a user row
		t.Fatalf("user row: Node called %d times", node.count())
	}
	if op := node.last(t); op.Val("op") != "time-clues" || op.Val("messageId") != "a1" {
		t.Fatalf("op: %s", jsonx.Marshal(op))
	}

	// Node's: an image-like message, a metadata Node would spread into
	// index keys, a usage that is not an object, a non-ISO sibling.
	exec(t, db, `UPDATE chat_messages SET message = '{"role":"user","parts":[{"type":"file","url":"u"}]}' WHERE id = 'a1'`)
	def("/api/messages/a1/reactions", `{"emoji":"👍","op":"remove"}`)
	exec(t, db, `UPDATE chat_messages SET message = '{"role":"user"}', metadata = '"str"' WHERE id = 'a1'`)
	def("/api/messages/a1/reactions", `{"emoji":"👍","op":"add"}`)
	exec(t, db, `UPDATE chat_messages SET metadata = '{"usage":"u"}' WHERE id = 'a1'`)
	def("/api/messages/a1/reactions", `{"emoji":"👍","op":"add"}`)
	exec(t, db, `UPDATE chat_messages SET metadata = NULL WHERE id = 'a1'`)
	exec(t, db, `UPDATE chat_messages SET created_at = 'Jan 1' WHERE id = 'a2'`)
	def("/api/messages/a1/reactions", `{"emoji":"👍","op":"add"}`)
	var still any
	_ = db.QueryRow(`SELECT metadata FROM chat_messages WHERE id = 'a1'`).Scan(&still)
	if still != nil {
		t.Fatalf("a deferred request wrote: %v", still)
	}
}
