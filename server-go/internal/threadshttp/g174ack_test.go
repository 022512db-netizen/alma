package threadshttp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G174: the agent's ack reaction goes on a user message with no reaction
// yet, once; never on its own rows, never next to the user's own.
func TestG174NoticeAck(t *testing.T) {
	db, _, svc := setupB26(t)
	var log []string
	svc.ThreadSync = func(_ context.Context, typ string, data any) error {
		log = append(log, typ+" "+string(jsonx.Marshal(data)))
		return nil
	}
	thread(t, db, "t", "T", `{"activePath":["u1","a1","u2"]}`)
	message(t, db, "u1", "t", "", "2026-01-01T00:00:01.000Z", "2026-01-01T00:00:01.000Z")
	message(t, db, "a1", "t", "u1", "2026-01-01T00:00:02.000Z", "2026-01-01T00:00:02.000Z")
	message(t, db, "u2", "t", "a1", "2026-01-01T00:00:03.000Z", "2026-01-01T00:00:03.000Z")
	exec(t, db, `UPDATE chat_messages SET message = '{"id":"u1","role":"user","parts":[{"type":"text","text":"do it"}]}' WHERE id = 'u1'`)
	exec(t, db, `UPDATE chat_messages SET message = '{"id":"a1","role":"assistant","parts":[{"type":"text","text":"ok"}]}' WHERE id = 'a1'`)
	exec(t, db, `UPDATE chat_messages SET message = '{"id":"u2","role":"user","parts":[{"type":"text","text":"and this"}]}', metadata = '{"reactions":[{"emoji":"❤️","reactedAt":"x"}]}' WHERE id = 'u2'`)
	md := func(id string) (s string) {
		db.QueryRow(`SELECT metadata FROM chat_messages WHERE id = ?`, id).Scan(&s)
		return
	}
	ctx := context.Background()

	if ok, err := svc.NoticeAck(ctx, "u1", "👀"); !ok || err != nil || len(log) != 1 || !strings.HasPrefix(log[0], "message_updated ") {
		t.Fatalf("ack: %v %v %q", ok, err, log)
	}
	v, _ := jsonx.Parse([]byte(md("u1")))
	o, _ := jsonx.AsObject(v)
	list, _ := o.Val("reactions").([]any)
	r, _ := jsonx.AsObject(list[0])
	if len(list) != 1 || r.Val("emoji") != "👀" || r.Val("by") != "assistant" || len(r.Val("reactedAt").(string)) != 24 {
		t.Fatal(md("u1"))
	}
	for i, c := range []struct{ id, emoji string }{
		{"u1", "✅"},   // already acked
		{"u2", "👀"},   // the user's own reaction stays alone
		{"a1", "👀"},   // not a user message
		{"gone", "👀"}, // no row
		{"u1", "ok"},  // not an emoji
	} {
		if ok, err := svc.NoticeAck(ctx, c.id, c.emoji); ok || err != nil || len(log) != 1 {
			t.Fatalf("%d: %v %v %q", i, ok, err, log)
		}
	}
	if md("u2") != `{"reactions":[{"emoji":"❤️","reactedAt":"x"}]}` {
		t.Fatal(md("u2"))
	}
	exec(t, db, `UPDATE chat_messages SET message = 'not json' WHERE id = 'a1'`)
	if _, err := svc.NoticeAck(ctx, "a1", "👀"); !errors.Is(err, ErrCronPostDefer) {
		t.Fatalf("bad row: %v", err)
	}
}
