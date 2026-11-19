package telegrambridge

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

type rtLog struct {
	mu    sync.Mutex
	calls []string
}

func (r *rtLog) rt(_ context.Context, body *jsonx.Object) (*jsonx.Object, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	name := str(body.Val("call"))
	if name == "bot" {
		name += ":" + str(get(body.Val("args"), "method"))
	}
	r.calls = append(r.calls, name)
	return obj("ok", true, "result", nil), nil
}

func (r *rtLog) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

func TestClaimAndHandleCallbackQuery(t *testing.T) {
	rec := &rtLog{}
	s := New(Config{RT: rec.rt, Logf: func(string, ...any) {}})
	s.bots["b1"] = newBot(s, "b1")
	defer s.Close()
	up := func(js string) any {
		v, err := jsonx.Parse([]byte(js))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cb := up(`{"update_id":1,"callback_query":{"id":"q1","from":{"id":7},"data":"ms:none:0","message":{"message_id":9,"chat":{"id":7}}}}`)
	msg := up(`{"update_id":2,"message":{"message_id":3,"chat":{"id":7},"from":{"id":7},"text":"hi"}}`)

	if !s.Claim("b1", cb) {
		t.Fatal("callback_query not claimed")
	}
	if s.Claim("b1", msg) {
		t.Fatal("a message is still Node's")
	}
	if s.Claim("nope", cb) {
		t.Fatal("claimed for a brain Go does not hold")
	}
	t.Setenv(EnvNodeCallback, "1")
	if s.Claim("b1", cb) {
		t.Fatal("claimed under the kill switch")
	}

	// No data, no message, data "": dropped, as `cqChatId && cq.data`.
	for _, js := range []string{
		`{"update_id":3,"callback_query":{"id":"q2","from":{"id":7},"message":{"message_id":9,"chat":{"id":7}}}}`,
		`{"update_id":4,"callback_query":{"id":"q3","from":{"id":7},"data":"mb"}}`,
		`{"update_id":5,"callback_query":{"id":"q4","from":{"id":7},"data":"","message":{"message_id":9,"chat":{"id":7}}}}`,
	} {
		s.HandleUpdate("b1", up(js))
	}
	time.Sleep(50 * time.Millisecond)
	if c := rec.all(); len(c) != 0 {
		t.Fatalf("dropped presses called %v", c)
	}
	// An expired model choice: the brain's handleCallbackQuery answers it.
	s.HandleUpdate("b1", cb)
	deadline := time.Now().Add(2 * time.Second)
	for len(rec.all()) < 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if c := rec.all(); len(c) != 1 || c[0] != "bot:answerCallbackQuery" {
		t.Fatalf("called %v", c)
	}
}
