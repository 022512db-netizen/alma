package threadshttp

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

var aaNow = time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

func aaAgo(days float64) string {
	return aaISO(aaNow.Add(-time.Duration(days * float64(24*time.Hour))))
}

func aaSetup(t *testing.T) (*sql.DB, *Service, *[]sent) {
	t.Helper()
	db := routetest.DB(t, schema)
	var log []sent
	s := &Service{DB: func() *sql.DB { return db }, ThreadSync: func(_ context.Context, typ string, data any) error {
		log = append(log, sent{typ, string(jsonx.Marshal(data))})
		return nil
	}}
	return db, s, &log
}

// aaThread inserts a thread last touched updated days ago.
func aaThread(t *testing.T, db *sql.DB, id, title, meta string, updated float64, extra string) {
	t.Helper()
	exec(t, db, `INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`, id, title, meta, aaAgo(400), aaAgo(updated))
	if extra != "" {
		exec(t, db, `UPDATE chat_threads SET `+extra+` WHERE id = ?`, id)
	}
}

func aaMeta(t *testing.T, db *sql.DB, id string) map[string]any {
	t.Helper()
	var raw, updated string
	if err := db.QueryRow(`SELECT metadata, updated_at FROM chat_threads WHERE id = ?`, id).Scan(&raw, &updated); err != nil {
		t.Fatal(err)
	}
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	o, _ := jsonx.AsObject(v)
	out := map[string]any{"_updated": updated}
	if o != nil {
		for _, k := range o.Keys() {
			out[k] = o.Val(k)
		}
	}
	return out
}

func TestAutoArchiveDays(t *testing.T) {
	for raw, want := range map[string]float64{
		`{}`: 0, `{"chat":{}}`: 0, `{"chat":{"autoArchiveInactiveDays":0}}`: 0,
		`{"chat":{"autoArchiveInactiveDays":-2}}`: 0, `{"chat":{"autoArchiveInactiveDays":"off"}}`: 0,
		`{"chat":{"autoArchiveInactiveDays":null}}`: 0, `{"chat":{"autoArchiveInactiveDays":7}}`: 7,
		`{"chat":{"autoArchiveInactiveDays":"3"}}`: 3, `{"chat":{"autoArchiveInactiveDays":99999}}`: 3650,
	} {
		v, _ := jsonx.Parse([]byte(raw))
		o, _ := jsonx.AsObject(v)
		if got := AutoArchiveDays(o); got != want {
			t.Errorf("%s: %v, want %v", raw, got, want)
		}
	}
	if AutoArchiveDays(nil) != 0 {
		t.Error("nil settings")
	}
}

func TestSweepInactiveArchives(t *testing.T) {
	db, s, log := aaSetup(t)
	aaThread(t, db, "old", "old", `{"activePath":["m1"]}`, 10, "")
	message(t, db, "m1", "old", "", aaAgo(11), aaAgo(11))
	aaThread(t, db, "done", "done", `{"gtdStatus":"done"}`, 10, "")
	aaThread(t, db, "fresh", "fresh", `{}`, 1, "")
	// updated_at is old but a message is recent: still active.
	aaThread(t, db, "msg", "msg", `{}`, 30, "")
	message(t, db, "m9", "msg", "", aaAgo(2), aaAgo(2))

	ids, err := s.SweepInactive(context.Background(), 7, aaNow)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(ids)
	if strings.Join(ids, ",") != "done,old" {
		t.Fatalf("archived %v", ids)
	}
	old := aaMeta(t, db, "old")
	if old["gtdStatus"] != "archived" || old["archivedFrom"] != "inbox" || old["autoArchivedAt"] != aaISO(aaNow) {
		t.Fatalf("old = %v", old)
	}
	if old["_updated"] != aaAgo(10) {
		t.Fatalf("updated_at moved: %v", old["_updated"])
	}
	if ap := string(jsonx.Marshal(old["activePath"])); ap != `["m1"]` {
		t.Fatalf("activePath touched: %v", old["activePath"])
	}
	if aaMeta(t, db, "done")["archivedFrom"] != "done" {
		t.Fatal("archivedFrom not kept")
	}
	if aaMeta(t, db, "fresh")["gtdStatus"] != nil || aaMeta(t, db, "msg")["gtdStatus"] != nil {
		t.Fatal("an active chat was archived")
	}
	if len(*log) != 2 || (*log)[0].typ != "thread_updated" || !strings.Contains((*log)[0].data, `"gtdStatus":"archived"`) {
		t.Fatalf("broadcasts %v", *log)
	}
	for _, e := range *log {
		if strings.Contains(e.data, `"messages"`) {
			t.Fatalf("broadcast carried messages: %s", e.data)
		}
	}

	// The last message is the clock: with 1 day, msg goes too.
	ids, _ = s.SweepInactive(context.Background(), 1, aaNow)
	if strings.Join(ids, ",") != "msg" {
		t.Fatalf("second pass %v", ids)
	}
}

func TestSweepInactiveOff(t *testing.T) {
	db, s, log := aaSetup(t)
	aaThread(t, db, "old", "old", `{}`, 400, "")
	for _, d := range []float64{0, -1} {
		if ids, _ := s.SweepInactive(context.Background(), d, aaNow); len(ids) != 0 {
			t.Fatalf("days %v archived %v", d, ids)
		}
	}
	if aaMeta(t, db, "old")["gtdStatus"] != nil || len(*log) != 0 {
		t.Fatal("off changed something")
	}
}

func TestSweepInactiveExempt(t *testing.T) {
	db, s, _ := aaSetup(t)
	aaThread(t, db, "fav", "x", `{}`, 10, "is_favorited = 1")
	aaThread(t, db, "favpin", "x", `{}`, 10, "is_favorite_pinned = 1")
	aaThread(t, db, "pinned", "x", `{}`, 10, "sidebar_pin_slot = 0")
	aaThread(t, db, "generating", "x", `{}`, 10, "is_generating = 1")
	aaThread(t, db, "busy", "x", `{}`, 10, "")
	aaThread(t, db, "todo", "x", `{"gtdStatus":"todo"}`, 10, "")
	aaThread(t, db, "doing", "x", `{"gtdStatus":"in_progress"}`, 10, "")
	aaThread(t, db, "already", "x", `{"gtdStatus":"archived","archivedFrom":"inbox"}`, 10, "")
	aaThread(t, db, "cron", "x", `{"isCron":true}`, 10, "")
	aaThread(t, db, "cronTitle", "⏰ Cron: digest", `{}`, 10, "")
	aaThread(t, db, "app", "x", `{}`, 10, "prompt_app_id = 'pa'")
	aaThread(t, db, "team", "x", `{"teamChannel":{"id":"c"}}`, 10, "")
	aaThread(t, db, "badMeta", "x", `[1]`, 10, "")
	// Brought back by hand after an auto-archive, nothing new since.
	aaThread(t, db, "back", "x", `{"gtdStatus":"inbox","autoArchivedAt":"`+aaAgo(3)+`"}`, 10, "")
	s.Busy = func(id string) bool { return id == "busy" }
	ids, err := s.SweepInactive(context.Background(), 7, aaNow)
	if err != nil || len(ids) != 0 {
		t.Fatalf("archived %v (%v)", ids, err)
	}
	if aaMeta(t, db, "already")["autoArchivedAt"] != nil {
		t.Fatal("an archived chat was rewritten")
	}
}

func TestSweepInactiveAfterUnarchiveAndNewMessage(t *testing.T) {
	db, s, _ := aaSetup(t)
	// Auto-archived 20 days ago, brought back, a message 9 days ago: stale again.
	aaThread(t, db, "back", "x", `{"gtdStatus":"inbox","autoArchivedAt":"`+aaAgo(20)+`"}`, 9, "")
	ids, _ := s.SweepInactive(context.Background(), 7, aaNow)
	if strings.Join(ids, ",") != "back" {
		t.Fatalf("archived %v", ids)
	}
}

func TestAutoArchivePatchMatchesNode(t *testing.T) {
	c := aaCandidate{id: "a", title: "t", metadata: "", updatedAt: aaAgo(10)}
	p := autoArchivePatch(c, aaAgo(7), aaISO(aaNow), nil)
	if p == nil || p.Val("archivedFrom") != "inbox" {
		t.Fatalf("empty metadata: %v", p)
	}
	c.metadata = "null"
	if autoArchivePatch(c, aaAgo(7), aaISO(aaNow), nil) == nil {
		t.Fatal("null metadata is {}")
	}
}

func TestRunAutoArchiveKick(t *testing.T) {
	db, s, _ := aaSetup(t)
	aaThread(t, db, "old", "old", `{}`, 400, "")
	days := make(chan float64, 4)
	days <- 0 // the first pass: off
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		s.RunAutoArchive(ctx, nil, func(context.Context) (float64, error) {
			select {
			case d := <-days:
				return d, nil
			default:
				return 0, nil
			}
		})
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for len(days) > 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if aaMeta(t, db, "old")["gtdStatus"] != nil {
		t.Fatal("archived while off")
	}
	days <- 30
	s.KickAutoArchive()
	for aaMeta(t, db, "old")["gtdStatus"] != "archived" {
		if time.Now().After(deadline) {
			t.Fatal("kick did not run a pass")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
}

func TestSweepInactiveFallbackAndEmptyPromptApp(t *testing.T) {
	db, s, log := aaSetup(t)
	exec(t, db, `INSERT INTO workspaces (id, name, path) VALUES ('ws1', 'Workspace 1', '/tmp/ws1')`)
	// Empty-string prompt_app_id is not a prompt app.
	aaThread(t, db, "emptyApp", "emptyApp", `{}`, 10, `prompt_app_id = ''`)
	// Empty-string metadata fails dbrow JSON parse in updateRow; fallback archives it.
	aaThread(t, db, "emptyMeta", "emptyMeta", ``, 10, ``)
	// Surrogate escape in metadata makes rawMetadataOK return false; fallback keeps fields & archives it.
	aaThread(t, db, "surr", "surr", `{"note":"\uD83D\uDE00","activePath":["m1"]}`, 10, ``)
	message(t, db, "m1", "surr", "", aaAgo(11), aaAgo(11))
	// Malformed unrelated JSON column (tools) makes threadsTable.One defer; fallback still archives and broadcasts.
	aaThread(t, db, "badTools", "badTools", `{"gtdStatus":"inbox"}`, 10, `tools = 'not-json', workspace_id = 'ws1'`)

	ids, err := s.SweepInactive(context.Background(), 3, aaNow)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(ids)
	if got := strings.Join(ids, ","); got != "badTools,emptyApp,emptyMeta,surr" {
		t.Fatalf("archived %q, want badTools,emptyApp,emptyMeta,surr", got)
	}
	for _, id := range ids {
		m := aaMeta(t, db, id)
		if m["gtdStatus"] != "archived" || m["archivedFrom"] != "inbox" || m["autoArchivedAt"] != aaISO(aaNow) {
			t.Fatalf("%s meta = %v", id, m)
		}
		if m["_updated"] != aaAgo(10) {
			t.Fatalf("%s updated_at moved: %v", id, m["_updated"])
		}
	}
	surr := aaMeta(t, db, "surr")
	if ap := string(jsonx.Marshal(surr["activePath"])); ap != `["m1"]` {
		t.Fatalf("surr activePath = %s", ap)
	}
	if len(*log) != 4 {
		t.Fatalf("broadcasts = %d, want 4", len(*log))
	}
	var badToolsBroadcast string
	for _, e := range *log {
		if strings.Contains(e.data, `"id":"badTools"`) {
			badToolsBroadcast = e.data
		}
		if strings.Contains(e.data, `"messages"`) {
			t.Fatalf("broadcast carried messages: %s", e.data)
		}
	}
	if !strings.Contains(badToolsBroadcast, `"workspaceId":"ws1"`) || !strings.Contains(badToolsBroadcast, `"gtdStatus":"archived"`) {
		t.Fatalf("badTools broadcast = %s", badToolsBroadcast)
	}
}

func TestRunAutoArchiveWallClockAcrossSleep(t *testing.T) {
	db, s, _ := aaSetup(t)
	// Thread idle for 2 days at startup (not yet past 3-day threshold).
	aaThread(t, db, "sleepy", "sleepy", `{}`, 2, "")

	var mu sync.Mutex
	cur := aaNow
	s.aa.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return cur
	}
	s.aa.interval = time.Hour
	s.aa.pollInterval = 5 * time.Millisecond
	s.aa.retryInterval = 5 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		s.RunAutoArchive(ctx, nil, func(context.Context) (float64, error) { return 3, nil })
		close(done)
	}()

	time.Sleep(30 * time.Millisecond)
	if aaMeta(t, db, "sleepy")["gtdStatus"] != nil {
		t.Fatal("archived before 3 days elapsed")
	}

	// Simulate waking from laptop sleep 2 days later: wall clock advances
	// even though only a few milliseconds of monotonic time passed.
	mu.Lock()
	cur = aaNow.Add(2 * 24 * time.Hour)
	mu.Unlock()

	deadline := time.Now().Add(3 * time.Second)
	for aaMeta(t, db, "sleepy")["gtdStatus"] != "archived" {
		if time.Now().After(deadline) {
			t.Fatal("wall-clock jump across sleep did not trigger sweep")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
}

func TestRunAutoArchiveRetriesOnStartupDefer(t *testing.T) {
	db, s, _ := aaSetup(t)
	aaThread(t, db, "old", "old", `{}`, 10, "")

	s.aa.now = func() time.Time { return aaNow }
	s.aa.interval = time.Hour
	s.aa.pollInterval = time.Hour // ensure the fast retry timer drives recovery, not poll
	s.aa.retryInterval = 10 * time.Millisecond

	var calls atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		s.RunAutoArchive(ctx, nil, func(context.Context) (float64, error) {
			if calls.Add(1) <= 2 {
				return 0, httpx.ErrDefer
			}
			return 3, nil
		})
		close(done)
	}()

	deadline := time.Now().Add(3 * time.Second)
	for aaMeta(t, db, "old")["gtdStatus"] != "archived" {
		if time.Now().After(deadline) {
			t.Fatalf("did not recover from startup ErrDefer (calls=%d)", calls.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
}

// A bot's own chat is never archived: by bots.dm_thread_id (Alma's main
// one carries no marker) or metadata.botDm (Discord: cheng).
func TestSweepInactiveKeepsBotDMs(t *testing.T) {
	db, s, _ := aaSetup(t)
	exec(t, db, `CREATE TABLE bots (id TEXT PRIMARY KEY, dm_thread_id TEXT)`)
	exec(t, db, `INSERT INTO bots (id, dm_thread_id) VALUES ('alma', 'main'), ('other', NULL)`)
	aaThread(t, db, "main", "Alma", `{}`, 30, "")
	aaThread(t, db, "dm", "Bot", `{"botDm":{"botId":"b"}}`, 30, "")
	aaThread(t, db, "old", "old", `{}`, 30, "")
	ids, err := s.SweepInactive(context.Background(), 7, aaNow)
	if err != nil || strings.Join(ids, ",") != "old" {
		t.Fatalf("archived %v %v", ids, err)
	}
}
