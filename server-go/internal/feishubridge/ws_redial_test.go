package feishubridge

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A /ws/threads socket the server drops is dialled again: the writer used
// to wait for a frame that never came once the socket was shut, the loop
// waited on the writer, and the bot stayed without its socket ("内部连接错误"
// in private chats, silence in groups) until a restart (Discord: 慕慕珍珍).
func TestDroppedSocketIsRedialled(t *testing.T) {
	var dials atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := dials.Add(1)
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		if n == 1 {
			time.Sleep(100 * time.Millisecond)
			return // dropped, as when the lazy Node parks or restarts
		}
		for {
			if _, _, err := c.Read(r.Context()); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	s := New(Config{Logf: func(string, ...any) {}, WSURL: func() string { return "ws" + strings.TrimPrefix(srv.URL, "http") }})
	defer s.Close()
	b := newBot(s, "t1", "feishu")
	b.start()
	defer b.stop()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if dials.Load() >= 2 && b.wsIsOpen() {
			return
		}
	}
	t.Fatalf("dials %d, open %v: the dropped socket was not dialled again", dials.Load(), b.wsIsOpen())
}
