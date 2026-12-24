package discordbridge

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// NO_REPLY is Alma choosing not to speak; the chat got it as a message.
func TestSilentReplyIsNotSent(t *testing.T) {
	f := &fakeRT{}
	db := routetest.DB(t, subagentTestSchema)
	b := newTestBot(t, f, Config{DB: func() *sql.DB { return db }})
	for _, r := range [][2]string{{"t1", "NO_REPLY"}, {"t2", "**NO_REPLY**"}, {"t3", "NO_REPLY is the word it uses."}} {
		msg := `{"id":"a-` + r[0] + `","role":"assistant","parts":[{"type":"text","text":"` + r[1] + `"}]}`
		if _, err := db.Exec(`INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES (?, ?, ?, 'c', 'c', 'c')`, "a-"+r[0], r[0], msg); err != nil {
			t.Fatal(err)
		}
		b.mu.Lock()
		b.gens[r[0]] = &gen{channelID: "c-" + r[0], threadID: r[0], lastActivity: 1000, stopWatchdog: func() {}}
		b.mu.Unlock()
		b.handleWsMessage(parseObj(t, `{"type":"generation_completed","data":{"threadId":"`+r[0]+`","assistantMessageId":"a-`+r[0]+`"}}`))
	}
	sent := func() string {
		f.mu.Lock()
		defer f.mu.Unlock()
		var out []string
		for i, c := range f.calls {
			if c == "send" && i < len(f.args) {
				out = append(out, jsonx.MarshalString(f.args[i]))
			}
		}
		return strings.Join(out, "\n")
	}
	for end := time.Now().Add(3 * time.Second); !strings.Contains(sent(), "the word it uses") && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if got := sent(); !strings.Contains(got, "the word it uses") || strings.Contains(got, "c-t1") || strings.Contains(got, "c-t2") {
		t.Fatalf("sent %s", got)
	}
}
