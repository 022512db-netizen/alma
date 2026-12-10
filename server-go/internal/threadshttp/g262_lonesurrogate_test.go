package threadshttp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// A row holding a lone surrogate reads in Go for GET /api/threads/:id: the
// half comes out as U+FFFD, as Node's wellFormedJsonStringify writes it, and
// the stored row keeps its escape. Readers whose text goes anywhere else
// still leave the row to Node.
func TestG262GetThreadLoneSurrogate(t *testing.T) {
	msgText := g259Esc(`{"id":"a","role":"assistant","parts":[{"type":"text","text":"%d83d x"}]}`)
	metaText := g259Esc(`{"note":"y%dc00"}`)
	setup := func(t *testing.T) (func() *jsonx.Object, func()) {
		db, reg, log := setupB22(t, nil)
		settled(t, db)
		exec(t, db, `UPDATE chat_messages SET message = ?, metadata = ? WHERE id = 'a'`, msgText, metaText)
		get := func() *jsonx.Object {
			rec, err := routetest.Do(t, reg, "GET", "/api/threads/t", "")
			if err != nil || rec.Code != 200 {
				t.Fatalf("GET: %v %d", err, rec.Code)
			}
			body := rec.Body.String()
			if strings.Contains(strings.ToLower(body), `\`+"ud") {
				t.Fatalf("body holds a surrogate escape: %s", body)
			}
			v, err := jsonx.Parse(rec.Body.Bytes())
			got, ok := v.(*jsonx.Object)
			if err != nil || !ok {
				t.Fatal(err)
			}
			if len(*log) != 0 {
				t.Fatalf("broadcasts = %v", *log)
			}
			var m, md string
			if err := db.QueryRow(`SELECT message, metadata FROM chat_messages WHERE id = 'a'`).Scan(&m, &md); err != nil || m != msgText || md != metaText {
				t.Fatalf("stored row changed: %s %s %v", m, md, err)
			}
			return got
		}
		other := func() {
			if _, err := ReadThreadRepaired(context.Background(), db, "t"); !errors.Is(err, errDefer) {
				t.Fatalf("ReadThreadRepaired: %v", err)
			}
		}
		return get, other
	}

	get, other := setup(t)
	a := get().Val("messages").([]any)[1].(*jsonx.Object)
	rep := string(rune(0xFFFD))
	if m := js(a.Val("message")); m != `{"id":"a","role":"assistant","parts":[{"type":"text","text":"`+rep+` x"}]}` {
		t.Fatalf("message = %s", m)
	}
	if m := js(a.Val("metadata")); m != `{"note":"y`+rep+`","slotId":"a","depth":0,"versionIndex":0,"versionCount":1}` {
		t.Fatalf("metadata = %s", m)
	}
	other()

	for _, kill := range []string{"ALMA_NODE_GET_LONE_SURROGATE", "ALMA_NODE_SURROGATE_PAIRS"} {
		t.Run(kill, func(t *testing.T) {
			t.Setenv(kill, "1")
			db, reg, _ := setupB22(t, nil)
			settled(t, db)
			exec(t, db, `UPDATE chat_messages SET message = ? WHERE id = 'a'`, msgText)
			isDefer(t, reg, "GET", "/api/threads/t", "")
		})
	}
}
