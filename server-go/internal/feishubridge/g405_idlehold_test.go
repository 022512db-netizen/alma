package feishubridge

import (
	"database/sql"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/routetest"
)

const g405Schema = `CREATE TABLE chat_messages (id TEXT PRIMARY KEY NOT NULL, thread_id TEXT NOT NULL, parent_id TEXT, slot_id TEXT,
 depth INTEGER NOT NULL DEFAULT 0, parent_tool_call_id TEXT, message TEXT NOT NULL, timestamp TEXT NOT NULL, metadata TEXT DEFAULT '{}',
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL);`

func g405Bot(t *testing.T) (*Bot, *fakeRT, *atomic.Bool, func(id, role, text, ts string)) {
	t.Helper()
	old := watchdogTick
	watchdogTick = 5 * time.Millisecond
	t.Cleanup(func() { watchdogTick = old })
	f := &fakeRT{}
	b := newTestBot(t, f)
	db := routetest.DB(t, g405Schema)
	running := &atomic.Bool{}
	b.s.cfg.DB = func() *sql.DB { return db }
	b.s.cfg.Generating = func(string) bool { return running.Load() }
	add := func(id, role, text, ts string) {
		t.Helper()
		msg := `{"id":"` + id + `","role":"` + role + `","parts":[{"type":"text","text":"` + text + `"}]}`
		if _, err := db.Exec(`INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES (?, 't1', ?, ?, ?, ?)`, id, msg, ts, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	return b, f, running, add
}

func g405Watch(t *testing.T, b *Bot) {
	t.Helper()
	g := &gen{channelID: "oc_1", threadID: "t1", lastActivity: nowMS() - 6*60*1000}
	b.mu.Lock()
	b.gens["t1"] = g
	b.mu.Unlock()
	b.startWatchdog(g)
}

func g405Ended(t *testing.T, b *Bot) {
	t.Helper()
	for i := 0; ; i++ {
		b.mu.Lock()
		_, live := b.gens["t1"]
		b.mu.Unlock()
		if !live {
			break
		}
		if i > 400 {
			t.Fatal("the watchdog never gave up")
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(30 * time.Millisecond) // the recovery send runs after
}

func g405Sent(f *fakeRT, text string) bool {
	for _, c := range f.take() {
		if strings.Contains(c, text) {
			return true
		}
	}
	return false
}

// A stalled turn the server is still retrying is waited for; once it is
// gone, the previous turn's reply is not sent again.
func TestG405WatchdogWaitsAndSkipsAnEarlierReply(t *testing.T) {
	b, f, running, add := g405Bot(t)
	add("u1", "user", "first", "2026-12-12T01:00:00.000Z")
	add("a1", "assistant", "Old answer", "2026-12-12T01:00:01.000Z")
	add("u2", "user", "second", "2026-12-12T01:05:00.000Z")
	running.Store(true)
	g405Watch(t, b)
	time.Sleep(80 * time.Millisecond)
	b.mu.Lock()
	_, live := b.gens["t1"]
	b.mu.Unlock()
	if !live {
		t.Fatal("gave up on a turn the server still runs")
	}
	if g405Sent(f, "Old answer") {
		t.Fatal("re-sent while the turn runs")
	}
	running.Store(false)
	g405Ended(t, b)
	if g405Sent(f, "Old answer") {
		t.Fatal("the previous turn's reply was sent again")
	}
}

// The turn's own reply, written before it went silent, is still recovered.
func TestG405WatchdogRecoversThisTurnsReply(t *testing.T) {
	b, f, _, add := g405Bot(t)
	add("u1", "user", "first", "2026-12-12T01:00:00.000Z")
	add("a1", "assistant", "Old answer", "2026-12-12T01:00:01.000Z")
	add("u2", "user", "second", "2026-12-12T01:05:00.000Z")
	add("a2", "assistant", "New answer", "2026-12-12T01:05:02.000Z")
	g405Watch(t, b)
	g405Ended(t, b)
	if !g405Sent(f, "New answer") {
		t.Fatal("this turn's reply was not recovered")
	}
}

// ALMA_NODE_BRIDGE_IDLE_RESEND=1: Node's watchdog, which fires and re-sends.
func TestG405KillSwitch(t *testing.T) {
	t.Setenv("ALMA_NODE_BRIDGE_IDLE_RESEND", "1")
	b, f, running, add := g405Bot(t)
	add("u1", "user", "first", "2026-12-12T01:00:00.000Z")
	add("a1", "assistant", "Old answer", "2026-12-12T01:00:01.000Z")
	add("u2", "user", "second", "2026-12-12T01:05:00.000Z")
	running.Store(true)
	g405Watch(t, b)
	g405Ended(t, b)
	if !g405Sent(f, "Old answer") {
		t.Fatal("kill switch: Node's re-send did not happen")
	}
}
