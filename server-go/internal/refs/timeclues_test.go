package refs

import (
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestParseRangeID(t *testing.T) {
	for _, c := range []struct {
		id              string
		valid, deferred bool
		startAt, endAt  string // UTC instants of the local midnights
	}{
		{"2031-07-01..2031-07-08~Asia/Shanghai", true, false, "2031-06-30T16:00:00Z", "2031-07-07T16:00:00Z"},
		{"2026-03-08..2026-03-09~America/New_York", true, false, "2026-03-08T05:00:00Z", "2026-03-09T04:00:00Z"},
		{"2026-01-01..2026-01-02~UTC", true, false, "2026-01-01T00:00:00Z", "2026-01-02T00:00:00Z"},
		{"2026-01-02..2026-01-01~UTC", false, false, "", ""},
		{"2026-01-01..2026-01-01~UTC", false, false, "", ""},
		{"2026-02-30..2026-03-01~UTC", false, false, "", ""},
		{"nope", false, false, "", ""},
		{"2026-01-01..2026-01-02~EST", false, true, "", ""},
		{"2026-01-01..2026-01-02~asia/shanghai", false, true, "", ""},
		{"2026-01-01..2026-01-02~Mars/Base", false, true, "", ""},
		{"2040-01-01..2040-01-02~UTC", false, true, "", ""},
	} {
		rng, valid, deferred := parseRangeID(c.id)
		if valid != c.valid || deferred != c.deferred {
			t.Errorf("%s: valid=%v deferred=%v", c.id, valid, deferred)
			continue
		}
		if !valid {
			continue
		}
		if got := time.UnixMilli(rng.startAt).UTC().Format(time.RFC3339); got != c.startAt {
			t.Errorf("%s: startAt %s, want %s", c.id, got, c.startAt)
		}
		if got := time.UnixMilli(rng.endAt).UTC().Format(time.RFC3339); got != c.endAt {
			t.Errorf("%s: endAt %s, want %s", c.id, got, c.endAt)
		}
	}
}

func TestToday(t *testing.T) {
	sh := zone("Asia/Shanghai")
	now := time.Date(2026, 11, 10, 17, 30, 0, 0, time.UTC) // 01:30 on the 11th in Shanghai
	if s, e, ok := today(now, sh); !ok || s != "2026-11-11" || e != "2026-11-12" {
		t.Fatalf("today = %s %s %v", s, e, ok)
	}
	rng, _, _ := parseRangeID("2026-11-01..2026-11-02~Asia/Shanghai")
	if got := todayOr(now, rng); got != "2026-11-11" {
		t.Fatalf("todayOr = %s", got)
	}
	if got := todayOr(time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC), rng); got != "2026-11-01" {
		t.Fatalf("todayOr outside the years = %s", got)
	}
}

func jobs(t *testing.T, raw string) []*jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	var out []*jsonx.Object
	for _, x := range v.([]any) {
		o, _ := jsonx.AsObject(x)
		out = append(out, o)
	}
	return out
}

func TestOneShots(t *testing.T) {
	rng, _, _ := parseRangeID("2031-07-01..2031-07-08~UTC")
	js := jobs(t, `[
		{"id":"b","scheduleType":"at","schedule":"2031-07-05T00:00:00.000Z","enabled":true,"payload":{"threadId":"t1"}},
		{"id":"a","scheduleType":"at","schedule":"2031-07-02T00:00:00.000Z","enabled":true},
		{"id":"ran","scheduleType":"at","schedule":"2031-07-03T00:00:00.000Z","enabled":false,"runCount":1},
		{"id":"off","scheduleType":"at","schedule":"2031-07-03T00:00:00.000Z","enabled":false},
		{"id":"out","scheduleType":"at","schedule":"2031-07-08T00:00:00.000Z","enabled":true},
		{"id":"every","scheduleType":"every","schedule":"1h","enabled":true}
	]`)
	occ, ok := oneShots(js, rng, 10)
	if !ok {
		t.Fatal("deferred")
	}
	var got []string
	for _, o := range occ {
		got = append(got, o.id)
	}
	if strings.Join(got, ",") != "a,ran,b" || !occ[1].previouslyRun || occ[2].threadID != "t1" || occ[0].threadID != nil {
		t.Fatalf("oneShots = %v %+v", got, occ)
	}
	// The cap stops the read in file order, before sorting.
	if occ, _ := oneShots(js, rng, 1); len(occ) != 1 || occ[0].id != "b" {
		t.Fatalf("capped = %+v", occ)
	}
	for _, raw := range []string{
		`[{"id":1,"scheduleType":"at","schedule":"2031-07-02T00:00:00.000Z","enabled":true}]`,
		`[{"id":"x","scheduleType":"at","schedule":"tomorrow","enabled":true}]`,
		`[{"id":"x","scheduleType":"at","schedule":"2031-07-02T00:00:00.000Z","enabled":false,"runCount":"1"}]`,
	} {
		if _, ok := oneShots(jobs(t, raw), rng, 10); ok {
			t.Errorf("%s: not deferred", raw)
		}
	}
}

func timeCluesService(t *testing.T) (*Service, func(method, path, body string) (int, string, error)) {
	t.Helper()
	s, g, db := testService(t)
	for _, q := range []string{
		`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT NOT NULL, is_incognito INTEGER NOT NULL DEFAULT 0, metadata TEXT)`,
		`CREATE TABLE chat_messages (id TEXT PRIMARY KEY, thread_id TEXT NOT NULL, slot_id TEXT, created_at TEXT NOT NULL, metadata TEXT)`,
		`CREATE TABLE message_time_clues (id TEXT PRIMARY KEY, message_id TEXT NOT NULL, thread_id TEXT NOT NULL, date TEXT, clue TEXT NOT NULL, end_date TEXT, ignored INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE team_time_clues (id TEXT PRIMARY KEY, message_id TEXT NOT NULL, thread_id TEXT NOT NULL, slot_id TEXT, channel_title TEXT NOT NULL, author TEXT NOT NULL, sent_at TEXT NOT NULL, time_zone TEXT, date TEXT, clue TEXT NOT NULL, end_date TEXT, ignored INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE time_clue_seen (day TEXT NOT NULL, clue_id TEXT NOT NULL, PRIMARY KEY(day, clue_id))`,
		`CREATE TABLE time_clue_repairs (name TEXT PRIMARY KEY)`,
		`INSERT INTO time_clue_repairs VALUES ('chips')`,
		`INSERT INTO chat_threads VALUES ('t1','Plan',0,'{"activePath":["m1"]}'),('t2','Secret',1,'{"activePath":["m2"]}'),
			('lane','Room lane',0,'{"botLane":{"botId":"alma","roomThreadId":"t1"},"activePath":["m9"]}')`,
		`INSERT INTO chat_messages VALUES ('m1','t1','s1','2026-11-10T00:00:00.000Z','{"sentAtTimeZone":"Asia/Shanghai"}'),('m2','t2',NULL,'2026-11-10T00:00:00.000Z',NULL),('m9','lane',NULL,'2026-11-10T00:00:00.000Z',NULL)`,
		`INSERT INTO message_time_clues VALUES
			('l1','m9','lane','2031-07-05','{"expression":"lane","date":"2031-07-05","endDate":null}',NULL,0),
			('l2','m9','lane','2026-11-11','{"expression":"lane","date":"2026-11-11","endDate":null}',NULL,0),
			('c1','m1','t1','2031-07-03','{"expression":"2031-07-03","date":"2031-07-03","endDate":null}',NULL,0),
			('c2','m1','t1','2026-11-11','{"expression":"today","date":"2026-11-11","endDate":null}',NULL,0),
			('c3','m2','t2','2031-07-03','{"expression":"hidden","date":"2031-07-03","endDate":null}',NULL,0)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "jobs.json"), []byte(`[{"id":"j1","name":"Ping","scheduleType":"at","schedule":"2031-07-04T02:30:00.000Z","enabled":true,"payload":{"threadId":"t1"}}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	s.CronDir = func() string { return dir }
	s.Now = func() time.Time { return time.Date(2026, 11, 11, 3, 0, 0, 0, time.UTC) }
	return s, func(method, path, body string) (int, string, error) { return call(t, g, method, path, body) }
}

func TestTimeCluesRoutes(t *testing.T) {
	_, do := timeCluesService(t)
	for _, c := range []struct{ m, p, body, want string }{
		{"GET", "/api/refs/time-clues?rangeId=2031-07-01..2031-07-08~Asia%2FShanghai", "",
			`{"clues":[{"expression":"2031-07-03","date":"2031-07-03","endDate":null,"id":"c1","threadId":"t1","threadTitle":"Plan","sourceUri":"alma://thread/t1/message/s1","threadUri":"alma://thread/t1","originalSentAt":"2026-11-10T00:00:00.000Z","originalTimeZone":"Asia/Shanghai","seen":false}],"unread":0,"hasMore":false,"nextOffset":null,"coverage":"new-original-user-messages-tool-model-or-grammar","allHistoryIndexed":false,"scheduled":[{"id":"cron:j1","jobId":"j1","uri":"alma://cron/j1","name":"Ping","dueAt":"2031-07-04T02:30:00.000Z","date":"2031-07-04","endDate":null,"time":"10:30","fired":false,"threadId":"t1","threadTitle":"Plan","threadUri":"alma://thread/t1"}]}`},
		{"GET", "/api/refs/time-clues?rangeId=2026-11-11..2026-11-12~UTC", "",
			`{"clues":[{"expression":"today","date":"2026-11-11","endDate":null,"id":"c2","threadId":"t1","threadTitle":"Plan","sourceUri":"alma://thread/t1/message/s1","threadUri":"alma://thread/t1","originalSentAt":"2026-11-10T00:00:00.000Z","originalTimeZone":"Asia/Shanghai","seen":false}],"unread":1,"hasMore":false,"nextOffset":null,"coverage":"new-original-user-messages-tool-model-or-grammar","allHistoryIndexed":false,"scheduled":[]}`},
		{"GET", "/api/refs/time-clues?rangeId=2031-07-01..2031-07-08~UTC&offset=1.5", "", `{"error":"Valid range and offset required"}`},
		{"GET", "/api/refs/time-clues/days?rangeId=2031-07-01..2031-08-01~Asia%2FShanghai", "", `{"clueDays":["2031-07-03"],"cronDays":["2031-07-04"]}`},
		{"GET", "/api/refs/time-clues/days?rangeId=2031-07-01..2031-09-15~UTC", "", `{"error":"Valid range of at most 62 days required"}`},
		{"POST", "/api/refs/time-clues/seen", `{"rangeId":"2031-07-01..2031-07-02~UTC","ids":[]}`, `{"error":"Seen receipts require the current local day, not past or future dates"}`},
		{"POST", "/api/refs/time-clues/seen", `{"rangeId":"2026-11-11..2026-11-12~UTC","ids":["` + strings.Repeat("x", 65) + `"]}`, `{"error":"Valid range and up to 50 clue IDs required"}`},
	} {
		code, got, err := do(c.m, c.p, c.body)
		if err != nil || got != c.want {
			t.Errorf("%s %s: %d %s (%v)\nwant %s", c.m, c.p, code, got, err, c.want)
		}
	}

	// The receipt is written; the broadcast (no bridge here) only logs.
	if code, got, err := do("POST", "/api/refs/time-clues/seen", `{"rangeId":"2026-11-11..2026-11-12~UTC","ids":["c2","nope"]}`); err != nil || code != 200 || got != `{"ok":true}` {
		t.Fatalf("seen: %d %s %v", code, got, err)
	}
	if _, got, _ := do("GET", "/api/refs/time-clues?rangeId=2026-11-11..2026-11-12~UTC", ""); !strings.Contains(got, `"seen":true`) || !strings.Contains(got, `"unread":0`) {
		t.Fatalf("after seen: %s", got)
	}

	// Ranges Go can't stand in for go to Node.
	for _, p := range []string{
		"/api/refs/time-clues?rangeId=2026-01-01..2026-01-02~EST",
		"/api/refs/time-clues/days?rangeId=2040-01-01..2040-01-02~UTC",
	} {
		if _, _, err := do("GET", p, ""); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s: %v, want defer", p, err)
		}
	}
}

func TestTimeCluesDefers(t *testing.T) {
	s, do := timeCluesService(t)
	const p = "/api/refs/time-clues?rangeId=2031-07-01..2031-07-08~UTC"
	s.CronDir = func() string { return "" }
	if _, _, err := do("GET", p, ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("no cron dir: %v", err)
	}
	s.CronDir = nil
	if _, _, err := do("GET", p, ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("nil cron dir: %v", err)
	}
	// A missing jobs.json is an empty list, as readCronJobs has it.
	s.CronDir = func() string { return t.TempDir() }
	if code, got, err := do("GET", p, ""); err != nil || code != 200 || !strings.Contains(got, `"scheduled":[]`) {
		t.Fatalf("no jobs.json: %d %s %v", code, got, err)
	}
	// Before the chips repair: no chip rows, so Go repairs (the receipt).
	if _, err := s.DB().Exec(`DELETE FROM time_clue_repairs`); err != nil {
		t.Fatal(err)
	}
	if code, _, err := do("GET", p, ""); err != nil || code != 200 {
		t.Fatalf("before the chips repair: %d %v", code, err)
	}
	var n int
	if err := s.DB().QueryRow(`SELECT COUNT(*) FROM time_clue_repairs WHERE name='chips'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("receipt: %d %v", n, err)
	}
	// A chip row on a message Go cannot read (this table has no message
	// column) leaves the repair, and the read, to Node.
	for _, q := range []string{
		`DELETE FROM time_clue_repairs`,
		`INSERT INTO message_time_clues VALUES ('c4','m1','t1','2031-07-03','{"expression":"[Jul 3](alma://date/2031-07-03)"}',NULL,0)`,
	} {
		if _, err := s.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := do("GET", p, ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("chip row Go cannot read: %v", err)
	}
	if err := s.DB().QueryRow(`SELECT COUNT(*) FROM time_clue_repairs`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("receipt written: %d %v", n, err)
	}
	if err := s.DB().QueryRow(`SELECT COUNT(*) FROM message_time_clues WHERE id='c4'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("chip row lost: %d %v", n, err)
	}
}

// TestRepairChipClues: a message whose clues quote a chip is read again
// through the grammar; receipts go with the clues that went, and the
// repair's receipt is written once.
func TestRepairChipClues(t *testing.T) {
	_, _, db := testService(t)
	for _, q := range []string{
		`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT NOT NULL, is_incognito INTEGER NOT NULL DEFAULT 0, metadata TEXT)`,
		`CREATE TABLE chat_messages (id TEXT PRIMARY KEY, thread_id TEXT NOT NULL, slot_id TEXT, created_at TEXT NOT NULL, message TEXT NOT NULL, metadata TEXT, parent_tool_call_id TEXT)`,
		`CREATE TABLE message_time_clues (id TEXT PRIMARY KEY, message_id TEXT NOT NULL, thread_id TEXT NOT NULL, date TEXT, clue TEXT NOT NULL, end_date TEXT, ignored INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE time_clue_seen (day TEXT NOT NULL, clue_id TEXT NOT NULL, PRIMARY KEY(day, clue_id))`,
		`CREATE TABLE time_clue_index_state (message_id TEXT PRIMARY KEY, source_hash TEXT NOT NULL, parser TEXT NOT NULL)`,
		`CREATE TABLE time_clue_repairs (name TEXT PRIMARY KEY)`,
		`INSERT INTO chat_threads VALUES ('t1','Plan',0,NULL),('t2','Secret',1,NULL)`,
		`INSERT INTO chat_messages VALUES
			('m1','t1',NULL,'2031-07-02T04:00:00.000Z','{"id":"m1","role":"user","parts":[{"type":"text","text":"出差 2031-07-03 至 2031-07-05"}]}','{"sentAtTimeZone":"Asia/Shanghai"}',NULL),
			('m2','t2',NULL,'2031-07-02T04:00:00.000Z','{"id":"m2","role":"user","parts":[{"type":"text","text":"后天"}]}',NULL,NULL),
			('m3','t1',NULL,'2031-07-02T04:00:00.000Z','{"id":"m3","role":"user","parts":[{"type":"text","text":"后天"}]}',NULL,NULL)`,
		`INSERT INTO message_time_clues VALUES
			('old1','m1','t1','2031-07-03','{"expression":"[Jul 3](alma://date/2031-07-03)"}',NULL,0),
			('old2','m1','t1','2031-07-03','{"expression":"Jul 3"}',NULL,0),
			('old3','m2','t2','2031-07-04','{"expression":"[x](alma://date/2031-07-04)"}',NULL,0),
			('keep','m3','t1','2031-07-04','{"expression":"后天"}',NULL,0)`,
		`INSERT INTO time_clue_seen VALUES ('2031-07-02','old1'),('2031-07-02','keep')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	if !repairChipClues(ctx, db) {
		t.Fatal("repair deferred")
	}
	rows, err := db.Query(`SELECT message_id, clue FROM message_time_clues ORDER BY message_id, date, clue`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var m, c string
		if err := rows.Scan(&m, &c); err != nil {
			t.Fatal(err)
		}
		got = append(got, m+" "+c)
	}
	rows.Close()
	want := []string{
		`m1 {"expression":"2031-07-03 至 2031-07-05","date":"2031-07-03","endDate":"2031-07-05","time":null,"offset":3,"quote":"出差 2031-07-03 至 2031-07-05"}`,
		`m3 {"expression":"后天"}`, // no chip: untouched
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("clues:\n%s", strings.Join(got, "\n"))
	}
	var seen, receipts, states int
	db.QueryRow(`SELECT COUNT(*) FROM time_clue_seen WHERE clue_id='keep'`).Scan(&seen)
	db.QueryRow(`SELECT COUNT(*) FROM time_clue_repairs WHERE name='chips'`).Scan(&receipts)
	db.QueryRow(`SELECT COUNT(*) FROM time_clue_index_state WHERE message_id='m1' AND parser='grammar'`).Scan(&states)
	if n := 0; db.QueryRow(`SELECT COUNT(*) FROM time_clue_seen`).Scan(&n) != nil || n != 1 || seen != 1 || receipts != 1 || states != 1 {
		t.Fatalf("seen %d (keep %d), receipts %d, states %d", n, seen, receipts, states)
	}
	// Done once: a second run sees the receipt.
	if !repairChipClues(ctx, db) {
		t.Fatal("second run")
	}
	// An anchor that is not an ISO instant is Node's: nothing is written.
	for _, q := range []string{
		`DELETE FROM time_clue_repairs`,
		`UPDATE chat_messages SET created_at='2031-07-02 04:00:00' WHERE id='m3'`,
		`UPDATE message_time_clues SET clue='{"expression":"[d](alma://date/2031-07-04)"}' WHERE id='keep'`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if repairChipClues(ctx, db) {
		t.Fatal("non-ISO anchor: want Node")
	}
	db.QueryRow(`SELECT COUNT(*) FROM time_clue_repairs`).Scan(&receipts)
	var kept int
	db.QueryRow(`SELECT COUNT(*) FROM message_time_clues WHERE id='keep'`).Scan(&kept)
	if receipts != 0 || kept != 1 {
		t.Fatalf("rolled back: receipts %d, keep %d", receipts, kept)
	}
}

func TestTodayCluePrompt(t *testing.T) {
	s, _ := timeCluesService(t)
	r := httptest.NewRequest("POST", "/", nil)
	now := time.Date(2026, 11, 11, 3, 0, 0, 0, time.UTC)
	got, ok := s.TodayCluePrompt(r, "UTC", now)
	want := "\n\nTODAY'S TIME-CLUE REFERENCES (temporary, not this user's current message): " +
		`[{"expression":"today","date":"2026-11-11","endDate":null,"id":"c2","threadId":"t1","threadTitle":"Plan","sourceUri":"alma://thread/t1/message/s1","threadUri":"alma://thread/t1","originalSentAt":"2026-11-10T00:00:00.000Z","originalTimeZone":"Asia/Shanghai","seen":false}]` +
		"\nOriginal-human date-expression candidates only, not proof of incomplete work, overdue status, completion or reminder creation. Inspect original sources and later context before use. Unsupported expressions and unindexed history are not covered; this is not all history. Use only relevant sources within the user's requested scope. More candidates: resolve date 2026-11-11 in UTC."
	if !ok || got != want {
		t.Fatalf("%v %q", ok, got)
	}
	// No clue today: nothing, from Go.
	if got, ok := s.TodayCluePrompt(r, "UTC", now.Add(48*time.Hour)); !ok || got != "" {
		t.Fatalf("empty day: %v %q", ok, got)
	}
	// A zone Intl reads by its own rules, and years outside the zone files, are Node's.
	for _, c := range []struct {
		zone string
		at   time.Time
	}{{"EST", now}, {"", now}, {"UTC", time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC)}} {
		if _, ok := s.TodayCluePrompt(r, c.zone, c.at); ok {
			t.Errorf("%q %v: want Node", c.zone, c.at)
		}
	}
	// Before the chips repair, Go repairs (no chip rows here).
	if _, err := s.DB().Exec(`DELETE FROM time_clue_repairs`); err != nil {
		t.Fatal(err)
	}
	if got2, ok := s.TodayCluePrompt(r, "UTC", now); !ok || got2 != want {
		t.Fatalf("before the chips repair: %v %q", ok, got2)
	}
}
