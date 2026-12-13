package herdrtranscript

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
)

// keep-going.test.ts, on the Go scan.

const kgHour = 3_600_000

var kgT0 = float64(time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC).UnixMilli())

func kgISO(ms float64) string {
	return time.UnixMilli(int64(ms)).UTC().Format("2006-01-02T15:04:05.000Z")
}

type kgMap = map[string]any

func kgGoal(at float64, a kgMap) kgMap {
	att := kgMap{"type": "goal_status"}
	for k, v := range a {
		att[k] = v
	}
	return kgMap{"type": "attachment", "timestamp": kgISO(at), "attachment": att}
}

func kgUse(at float64, id, name string, input kgMap) kgMap {
	return kgMap{"type": "assistant", "timestamp": kgISO(at), "message": kgMap{"role": "assistant", "content": []any{kgMap{"type": "tool_use", "id": id, "name": name, "input": input}}}}
}

func kgResult(at float64, id string, content any, isError bool) kgMap {
	b := kgMap{"type": "tool_result", "tool_use_id": id, "content": content}
	if isError {
		b["is_error"] = true
	}
	return kgMap{"type": "user", "timestamp": kgISO(at), "message": kgMap{"role": "user", "content": []any{b}}}
}

func kgText(lines ...any) string {
	var sb strings.Builder
	for _, l := range lines {
		b, err := json.Marshal(l)
		if err != nil {
			panic(err)
		}
		sb.Write(b)
		sb.WriteByte('\n')
	}
	return sb.String()
}

func kgWrite(t *testing.T, file string, lines ...any) {
	t.Helper()
	if err := os.WriteFile(file, []byte(kgText(lines...)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func kgAppend(t *testing.T, file string, lines ...any) {
	t.Helper()
	appendTo(t, file, kgText(lines...))
}

func kgScan() *OngoingScan { return NewOngoingScan(func() float64 { return kgT0 + 60_000 }) }

func kgWant(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("ongoing %q, want %q", got, want)
	}
}

func TestOngoingClaudeGoal(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.jsonl")
	scan := kgScan()
	of := func(now float64) string { return scan.Of("claude", file, "s", now) }
	kgWrite(t, file, kgGoal(kgT0, kgMap{"met": false, "sentinel": true, "condition": "全部做完"}))
	kgWant(t, of(kgT0+kgHour), "goal")
	kgAppend(t, file, kgGoal(kgT0+1, kgMap{"met": false, "condition": "全部做完", "reason": "PR still open"}))
	kgWant(t, of(kgT0+kgHour), "goal")
	// /goal clear writes a sentinel with met: true.
	kgAppend(t, file, kgGoal(kgT0+2, kgMap{"met": true, "sentinel": true, "condition": "全部做完"}))
	kgWant(t, of(kgT0+kgHour), "")
	kgAppend(t, file, kgGoal(kgT0+3, kgMap{"met": false, "sentinel": true, "condition": "next"}))
	kgWant(t, of(kgT0+60_000), "goal")
	// Left behind for a week: no longer kept awake.
	kgWant(t, of(kgT0+3+GoalStaleMs), "")
	kgAppend(t, file, kgGoal(kgT0+4, kgMap{"met": false, "failed": true, "condition": "next"}))
	kgWant(t, of(kgT0+60_000), "")
}

func TestOngoingClaudeWakeup(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.jsonl")
	scan := kgScan()
	of := func(now float64) string { return scan.Of("claude", file, "s", now) }
	mins := func(n float64) float64 { return kgT0 + n*60_000 }
	kgWrite(t, file, kgUse(kgT0, "w1", "ScheduleWakeup", kgMap{"delaySeconds": 1800, "prompt": "/loop check CI"}), kgResult(kgT0, "w1", "Scheduled", false))
	kgWant(t, of(mins(25)), "loop")
	kgWant(t, of(mins(39)), "loop")
	// Not called again by then: the loop is over.
	kgWant(t, of(mins(41)), "")
	kgAppend(t, file, kgUse(mins(30), "w2", "ScheduleWakeup", kgMap{"delaySeconds": 3600}))
	kgWant(t, of(mins(80)), "loop")
	kgAppend(t, file, kgUse(mins(31), "w3", "ScheduleWakeup", kgMap{"stop": true}))
	kgWant(t, of(mins(32)), "")
}

func TestOngoingClaudeCronCarry(t *testing.T) {
	// As Claude Code 2.1.327 wrote it: /loop scheduled a wakeup, then Esc cancelled it.
	file := filepath.Join(t.TempDir(), "s.jsonl")
	scan := kgScan()
	of := func(now float64) string { return scan.Of("claude", file, "s", now) }
	mins := func(n float64) float64 { return kgT0 + n*60_000 }
	carry := func(at float64, a kgMap) kgMap {
		att := kgMap{"type": "session_cron_carry", "tasks": []any{}}
		for k, v := range a {
			att[k] = v
		}
		return kgMap{"type": "attachment", "timestamp": kgISO(at), "attachment": att}
	}
	kgWrite(t, file, kgUse(kgT0, "w1", "ScheduleWakeup", kgMap{"delaySeconds": 1800}), kgResult(kgT0, "w1", "Next wakeup scheduled for 15:22:00 (in 1830s).", false))
	kgWant(t, of(mins(1)), "loop")
	kgAppend(t, file, carry(mins(1), kgMap{}), kgMap{"type": "user", "timestamp": kgISO(mins(1)), "message": kgMap{"role": "user", "content": []any{kgMap{"type": "text", "text": "[Request interrupted by user]"}}}})
	kgWant(t, of(mins(2)), "")
	// The note lists the crons and the wakeup still armed.
	kgAppend(t, file, carry(mins(3), kgMap{"tasks": []any{kgMap{"id": "ab12", "cron": "*/5 * * * *", "prompt": "p", "createdAt": kgT0, "recurring": true}}}))
	kgWant(t, of(mins(4)), "loop")
	kgAppend(t, file, carry(mins(5), kgMap{"wakeup": kgMap{"scheduledFor": kgISO(mins(50))}}))
	kgWant(t, of(mins(45)), "loop")
	kgWant(t, of(mins(61)), "")
}

func TestOngoingClaudeRefusedWakeup(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.jsonl")
	kgWrite(t, file, kgUse(kgT0, "w1", "ScheduleWakeup", kgMap{"delaySeconds": 600}), kgResult(kgT0, "w1", "not in /loop", true))
	kgWant(t, kgScan().Of("claude", file, "s", kgT0+60_000), "")
}

func TestOngoingClaudeCron(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.jsonl")
	scan := kgScan()
	of := func(now float64) string { return scan.Of("claude", file, "s", now) }
	kgWrite(t, file,
		kgUse(kgT0, "c1", "CronCreate", kgMap{"cron": "*/10 * * * *", "prompt": "check", "recurring": true}),
		kgResult(kgT0, "c1", []any{kgMap{"type": "text", "text": "Scheduled recurring job 3f2a91bc (every 10 minutes). Next run: 10:10. Session-only (not written to disk, dies when Claude exits). Auto-expires after 7 days. Use CronDelete to cancel sooner."}}, false),
	)
	kgWant(t, of(kgT0+48*kgHour), "loop")
	kgWant(t, of(kgT0+CronRecurringMaxMs+1), "")
	kgAppend(t, file, kgUse(kgT0+5, "d1", "CronDelete", kgMap{"id": "3f2a91bc"}), kgResult(kgT0+5, "d1", "Cancelled job 3f2a91bc.", false))
	kgWant(t, of(kgT0+60_000), "")

	// A one-time job counts for a while only, a failed create not at all.
	kgWrite(t, file,
		kgUse(kgT0, "c1", "CronCreate", kgMap{"cron": "30 14 30 11 *", "prompt": "remind", "recurring": false}),
		kgResult(kgT0, "c1", "Scheduled one-shot task 77aa01 (Nov 30 at 2:30pm). It will fire once then auto-delete.", false),
		kgUse(kgT0, "c2", "CronCreate", kgMap{"cron": "bad"}),
		kgResult(kgT0, "c2", "Invalid cron expression", true),
	)
	scan = kgScan()
	kgWant(t, of(kgT0+60_000), "loop")
	kgWant(t, of(kgT0+CronOneShotMs+1), "")
}

func TestOngoingReadsWhatWasAdded(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.jsonl")
	scan := kgScan()
	of := func() string { return scan.Of("claude", file, "s", kgT0) }
	kgWrite(t, file, kgUse(kgT0, "x", "Bash", kgMap{"command": "ls"}))
	kgWant(t, of(), "")
	line := []byte(kgText(kgGoal(kgT0, kgMap{"met": false, "condition": "目标：全部通过"})))
	cut := bytes.Index(line, []byte("标")) + 1 // inside a character
	appendTo(t, file, string(line[:cut]))
	kgWant(t, of(), "")
	appendTo(t, file, string(line[cut:]))
	kgWant(t, of(), "goal")
	kgWrite(t, file, kgUse(kgT0, "y", "Bash", kgMap{}))
	kgWant(t, of(), "")
}

func TestOngoingOtherAgentOrMissing(t *testing.T) {
	dir := t.TempDir()
	scan := kgScan()
	kgWant(t, scan.Of("claude", filepath.Join(dir, "gone.jsonl"), "s", kgT0), "")
	file := filepath.Join(dir, "p.jsonl")
	kgWrite(t, file, kgGoal(kgT0, kgMap{"met": false, "condition": "x"}))
	kgWant(t, scan.Of("pi", file, "s", kgT0), "")
	if d := scan.Detail("pi", file, "s", kgT0); d != nil {
		t.Fatal(d)
	}
}

func kgRollout(t *testing.T, home string) string {
	d := filepath.Join(home, "sessions", "2026", "11", "30")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(d, "rollout-2026-11-30T10-00-00-019a.jsonl")
}

const kgGoalsTable = "CREATE TABLE thread_goals (thread_id TEXT PRIMARY KEY NOT NULL, goal_id TEXT NOT NULL, objective TEXT NOT NULL, status TEXT NOT NULL, token_budget INTEGER, tokens_used INTEGER NOT NULL DEFAULT 0, time_used_seconds INTEGER NOT NULL DEFAULT 0, created_at_ms INTEGER NOT NULL, updated_at_ms INTEGER NOT NULL)"

func kgGoalsDB(t *testing.T, home string) *sql.DB {
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(home, "goals_1.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(kgGoalsTable); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestOngoingCodexHome(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, ".codex")
	if got := CodexHomeOf(kgRollout(t, home)); got != home {
		t.Fatal(got)
	}
	if got := CodexHomeOf(filepath.Join(dir, "elsewhere.jsonl")); got != "" {
		t.Fatal(got)
	}
}

func TestOngoingCodexGoalsDB(t *testing.T) {
	home := filepath.Join(t.TempDir(), ".codex")
	file := kgRollout(t, home)
	kgWrite(t, file, kgMap{"type": "session_meta", "payload": kgMap{"id": "t1"}})
	db := kgGoalsDB(t, home)
	if _, err := db.Exec("PRAGMA journal_mode = WAL"); err != nil {
		t.Fatal(err)
	}
	set := func(status string) {
		t.Helper()
		if _, err := db.Exec("INSERT OR REPLACE INTO thread_goals VALUES (?, 'g', 'ship it', ?, NULL, 0, 0, 0, ?)", "t1", status, int64(kgT0)); err != nil {
			t.Fatal(err)
		}
	}
	set("active")
	scan := kgScan()
	if st, at, found, ok := CodexGoalStatus(home, "t1"); st != "active" || at != kgT0 || !found || !ok {
		t.Fatal(st, at, found, ok)
	}
	kgWant(t, scan.Of("codex", file, "t1", kgT0+60_000), "goal")
	kgWant(t, scan.Of("codex", file, "other", kgT0+60_000), "")
	kgWant(t, scan.Of("codex", file, "t1", kgT0+GoalStaleMs), "")
	set("paused")
	kgWant(t, scan.Of("codex", file, "t1", kgT0+60_000), "")
	set("complete")
	kgWant(t, scan.Of("codex", file, "t1", kgT0+60_000), "")
	// No database here: none read, so the rollout says.
	if _, _, _, ok := CodexGoalStatus(t.TempDir(), "t1"); ok {
		t.Fatal("no database read as one")
	}
}

func TestOngoingCodexRollout(t *testing.T) {
	home := filepath.Join(t.TempDir(), ".codex")
	file := kgRollout(t, home)
	scan := kgScan()
	ev := func(status string) kgMap {
		return kgMap{"timestamp": kgISO(kgT0), "type": "event_msg", "payload": kgMap{"type": "thread_goal_updated", "thread_id": "t1", "goal": kgMap{"objective": "x", "status": status}}}
	}
	kgWrite(t, file, ev("active"))
	kgWant(t, scan.Of("codex", file, "t1", kgT0+60_000), "goal")
	kgEq(t, kgDetail(t, scan.Detail("codex", file, "t1", kgT0+60_000)), `{"goal":{"objective":"x","status":"active","since":`+kgJS(kgT0)+`,"at":`+kgJS(kgT0)+`,"checks":0,"last":null,"earlier":[]},"loop":null}`)
	kgAppend(t, file, ev("complete"))
	kgWant(t, scan.Of("codex", file, "t1", kgT0+60_000), "")
}

func kgDetail(t *testing.T, d *OngoingDetail) string {
	t.Helper()
	if d == nil {
		return "null"
	}
	return d.JS().String()
}

func TestOngoingDetailClaudeGoal(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.jsonl")
	scan := kgScan()
	detail := func(now float64) string { return kgDetail(t, scan.Detail("claude", file, "s", now)) }
	check := func(at float64, met bool, reason string) string {
		return `{"at":` + kgJS(at) + `,"met":` + kgJS(met) + `,"reason":` + kgJS(reason) + `}`
	}
	kgWrite(t, file, kgGoal(kgT0, kgMap{"met": false, "sentinel": true, "condition": "CI green"}))
	kgEq(t, detail(kgT0+1000), `{"goal":{"objective":"CI green","status":"active","since":`+kgJS(kgT0)+`,"at":`+kgJS(kgT0)+`,"checks":0,"last":null,"earlier":[]},"loop":null}`)
	kgAppend(t, file, kgGoal(kgT0+60_000, kgMap{"met": false, "condition": "CI green", "reason": "one job red"}), kgGoal(kgT0+120_000, kgMap{"met": false, "condition": "CI green", "reason": "still red"}))
	kgEq(t, detail(kgT0+130_000), `{"goal":{"objective":"CI green","status":"active","since":`+kgJS(kgT0)+`,"at":`+kgJS(kgT0+120_000)+`,"checks":2,"last":`+check(kgT0+120_000, false, "still red")+`,"earlier":[`+check(kgT0+60_000, false, "one job red")+`]},"loop":null}`)
	// Met: shown as met until the next prompt.
	kgAppend(t, file, kgGoal(kgT0+180_000, kgMap{"met": true, "condition": "CI green", "reason": "all green"}))
	kgEq(t, detail(kgT0+200_000), `{"goal":{"objective":"CI green","status":"met","since":`+kgJS(kgT0)+`,"at":`+kgJS(kgT0+180_000)+`,"checks":3,"last":`+check(kgT0+180_000, true, "all green")+`,"earlier":[`+check(kgT0+120_000, false, "still red")+`,`+check(kgT0+60_000, false, "one job red")+`]},"loop":null}`)
	kgEq(t, detail(kgT0+180_000+GoalEndedShownMs), "null")
	kgAppend(t, file, kgMap{"type": "user", "timestamp": kgISO(kgT0 + 240_000), "message": kgMap{"role": "user", "content": "thanks"}})
	kgEq(t, detail(kgT0+250_000), "null")

	// A goal cleared shows nothing, and a new condition starts over.
	kgWrite(t, file, kgGoal(kgT0, kgMap{"met": false, "condition": "a", "reason": "no"}), kgGoal(kgT0+1, kgMap{"met": true, "sentinel": true, "condition": "a"}))
	scan = kgScan()
	kgEq(t, detail(kgT0+10), "null")
	kgAppend(t, file, kgGoal(kgT0+2, kgMap{"met": false, "sentinel": true, "condition": "b"}))
	kgEq(t, detail(kgT0+10), `{"goal":{"objective":"b","status":"active","since":`+kgJS(kgT0+2)+`,"at":`+kgJS(kgT0+2)+`,"checks":0,"last":null,"earlier":[]},"loop":null}`)
}

func TestOngoingDetailLoop(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.jsonl")
	scan := kgScan()
	mins := func(n float64) float64 { return kgT0 + n*60_000 }
	loop := func(now float64) string {
		t.Helper()
		d := scan.Detail("claude", file, "s", now)
		if d == nil || d.Loop == nil {
			return "null"
		}
		return d.Loop.JS().String()
	}
	kgWrite(t, file, kgUse(kgT0, "w1", "ScheduleWakeup", kgMap{"delaySeconds": 1800, "prompt": "/babysit-prs"}), kgResult(kgT0, "w1", "Scheduled", false))
	kgEq(t, loop(mins(1)), `{"prompt":"/babysit-prs","every":1800,"cron":null,"next":`+kgJS(mins(30))+`,"runs":1,"since":`+kgJS(kgT0)+`,"last":`+kgJS(kgT0)+`}`)
	// The round it woke for ran long, then scheduled the next.
	kgAppend(t, file, kgUse(mins(50), "w2", "ScheduleWakeup", kgMap{"delaySeconds": 1800, "prompt": "/babysit-prs"}))
	kgEq(t, loop(mins(51)), `{"prompt":"/babysit-prs","every":1800,"cron":null,"next":`+kgJS(mins(80))+`,"runs":2,"since":`+kgJS(kgT0)+`,"last":`+kgJS(mins(50))+`}`)
	kgAppend(t, file, kgUse(mins(52), "w3", "ScheduleWakeup", kgMap{"stop": true}))
	if d := scan.Detail("claude", file, "s", mins(53)); d != nil {
		t.Fatal(kgDetail(t, d))
	}
	kgAppend(t, file, kgUse(mins(60), "w4", "ScheduleWakeup", kgMap{"delaySeconds": 600, "prompt": "again"}))
	kgEq(t, loop(mins(61)), `{"prompt":"again","every":600,"cron":null,"next":`+kgJS(mins(70))+`,"runs":1,"since":`+kgJS(mins(60))+`,"last":`+kgJS(mins(60))+`}`)

	// A cron job's expression, prompt and next time.
	kgWrite(t, file,
		kgUse(kgT0, "c1", "CronCreate", kgMap{"cron": "*/10 * * * *", "prompt": "check", "recurring": true}),
		kgResult(kgT0, "c1", "Scheduled recurring job 3f2a91bc (every 10 minutes).", false),
	)
	scan = kgScan()
	kgEq(t, loop(mins(3)), `{"prompt":"check","every":null,"cron":"*/10 * * * *","next":`+kgJS(mins(10))+`,"runs":0,"since":`+kgJS(kgT0)+`,"last":null}`)
}

func TestOngoingDetailCodexBudget(t *testing.T) {
	home := filepath.Join(t.TempDir(), ".codex")
	file := kgRollout(t, home)
	kgWrite(t, file, kgMap{"type": "session_meta", "payload": kgMap{"id": "t1"}})
	db := kgGoalsDB(t, home)
	set := func(status string) {
		t.Helper()
		if _, err := db.Exec("INSERT OR REPLACE INTO thread_goals VALUES ('t1', 'g', 'ship it', ?, 500000, 182000, 1920, ?, ?)", status, int64(kgT0-kgHour), int64(kgT0)); err != nil {
			t.Fatal(err)
		}
	}
	set("budget_limited")
	scan := kgScan()
	kgEq(t, kgDetail(t, scan.Detail("codex", file, "t1", kgT0+60_000)), `{"goal":{"objective":"ship it","status":"budget_limited","since":`+kgJS(kgT0-kgHour)+`,"at":`+kgJS(kgT0)+`,"checks":0,"last":null,"earlier":[],"tokenBudget":500000,"tokensUsed":182000,"timeUsedSeconds":1920},"loop":null}`)
	set("complete")
	if d := scan.Detail("codex", file, "t1", kgT0+60_000); d == nil || d.Goal.Status != "complete" {
		t.Fatal(kgDetail(t, d))
	}
	if d := scan.Detail("codex", file, "t1", kgT0+kgHour); d != nil {
		t.Fatal(kgDetail(t, d))
	}
}

// kgFiller is shaped like an agent's long tool output: nothing the scan keeps.
func kgFiller(at float64) kgMap {
	return kgMap{"type": "assistant", "timestamp": kgISO(at), "message": kgMap{"role": "assistant", "content": []any{kgMap{"type": "text", "text": strings.Repeat("x", 4000)}}}}
}

func TestOngoingLongTranscript(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.jsonl")
	lines := []any{kgGoal(kgT0, kgMap{"met": false, "sentinel": true, "condition": "ship it"})}
	for i := 0; i < 2600; i++ {
		lines = append(lines, kgFiller(kgT0+float64(i))) // ~10 MB, over what is read at once
	}
	kgWrite(t, file, lines...)
	scan := kgScan()
	kgWant(t, scan.Of("claude", file, "s", kgT0+60_000), "") // still reading
	kgWant(t, scan.OfWhole("claude", file, "s"), "goal")
	kgWant(t, scan.Of("claude", file, "s", kgT0+60_000), "goal")
	// What is written next is read at once again.
	kgAppend(t, file, kgGoal(kgT0+5000, kgMap{"met": true, "condition": "ship it"}))
	kgWant(t, scan.Of("claude", file, "s", kgT0+60_000), "")
	kgWant(t, scan.OfWhole("claude", file, "s"), "")
}

func TestOngoingRecentStart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.jsonl")
	// 48 hours of lines, ~100 KB an hour.
	var lines []any
	for i := 0; i < 48*25; i++ {
		lines = append(lines, kgFiller(kgT0+float64(i)*kgHour/25))
	}
	kgWrite(t, file, lines...)
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, _ := f.Stat()
	from := RecentStart(f, st.Size(), 12*kgHour)
	// The first line of the last 12 hours lies after from, and not much
	// more than the search's 1 MB step after it.
	since := kgT0 + 47.96*kgHour - 12*kgHour
	firstNew := 0
	for i := range lines {
		if kgT0+float64(i)*kgHour/25 >= since {
			firstNew = i
			break
		}
	}
	firstNewAt := int64(len(kgText(lines[:firstNew]...)))
	if from > firstNewAt || firstNewAt-from >= 1<<20+8192 || from <= 0 {
		t.Fatal(from, firstNewAt)
	}
	// Times that can't be read: from the start.
	os.WriteFile(file, []byte(strings.Repeat("{}\n", 1000)), 0o644)
	st, _ = f.Stat()
	if got := RecentStart(f, st.Size(), 12*kgHour); got != 0 {
		t.Fatal(got)
	}
}

func TestOngoingNodeSource(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "electron", "herdr", "keep-going.ts"))
	if err != nil {
		t.Skip("no Node source here:", err)
	}
	src := string(raw)
	for _, line := range []string{
		"export const GOAL_ENDED_SHOWN_MS = 24 * 60 * 60 * 1000;",
		"const CODEX_COMPLETE_SHOWN_MS = 30 * 60 * 1000;",
		"export const CRON_RECURRING_MAX_MS = 7 * 24 * 60 * 60 * 1000;",
		"export const GOAL_STALE_MS = CRON_RECURRING_MAX_MS;",
		"export const CRON_ONE_SHOT_MS = 6 * 60 * 60 * 1000;",
		"const WAKEUP_MAX_MS = 60 * 60 * 1000;",
		"const LOOP_ROUND_MAX_MS = 6 * 60 * 60 * 1000;",
		"const WAKEUP_SLACK_MS = 10 * 60 * 1000;",
		"const SKIP_OLD_OVER = 64 * 1024 * 1024;",
		"const LOOKBACK_MS = GOAL_STALE_MS + 24 * 60 * 60 * 1000;",
		"const buf = Buffer.alloc(Math.min(256 * 1024, size - pos));",
		"if (end < 0 || end - start > 40) return null;",
		"while (hi - lo > 1024 * 1024) {",
		"const CLAUDE_MARKS = ['goal_status', 'ScheduleWakeup', 'Cron', 'session_cron_carry'].map(m => Buffer.from(m));",
		"if (text && !text.startsWith('<')) s.promptAt = timeOf(line);",
		"const ended = a.met === true || a.failed === true || !condition;",
		"s.goalChecks = [...(s.goalChecks ?? []), { at, met: false, reason }].slice(-5);",
		"const wait = Math.min(Math.max(Number.isFinite(delay) ? delay : 0, 60) * 1000, WAKEUP_MAX_MS);",
		"if (s.wakeupDue === null || at > s.wakeupDue + LOOP_ROUND_MAX_MS || !s.wakeupRuns) {",
		"const m = failed ? null : /Scheduled (recurring job|one-shot task) ([^\\s(]+)/.exec(textOf(b.content));",
		"s.crons.set(m[2].replace(/\\.$/, ''), {",
		"} else if (s.goalEnded && now - s.goalEnded.at < GOAL_ENDED_SHOWN_MS && !((s.promptAt ?? 0) > s.goalEnded.at)) {",
		"if (now - job.at < (job.recurring ? CRON_RECURRING_MAX_MS : CRON_ONE_SHOT_MS) && (!newest || job.at > newest.at)) newest = job;",
		".prepare('SELECT objective, status, token_budget, tokens_used, time_used_seconds, created_at_ms, updated_at_ms FROM thread_goals WHERE thread_id = ?')",
		"return i > 0 && parts.length - i === 5 ? parts.slice(0, i).join(path.sep) || path.sep : null;",
		"}, { startAt: (fd, size) => (size > SKIP_OLD_OVER ? recentStart(fd, size) : 0) });",
		"export const PI_GOAL_GAP_MS = 30_000;",
		"return s.mode === 'goal' && s.goal?.status === 'active' && now - s.goal.at < GOAL_STALE_MS;",
		"s.goal = { ...s.goal, status: s.goal.status === 'active' ? 'paused' : s.goal.status, at };",
		"return agent === 'pi' || agent === 'omp' ? 'pi' : null;",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("keep-going.ts no longer has %q", line)
		}
	}
}

// kgJS is JSON.stringify of v.
func kgJS(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func kgEq(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// omp's goal mode (X: @Orz_C).

func kgMode(at float64, mode string, g kgMap) kgMap {
	line := kgMap{"type": "mode_change", "id": "m", "parentId": nil, "timestamp": kgISO(at), "mode": mode}
	if g != nil {
		goal := kgMap{"objective": "把测试全修好", "status": "active", "tokensUsed": 0, "timeUsedSeconds": 0, "createdAt": kgT0, "updatedAt": at}
		for k, v := range g {
			goal[k] = v
		}
		line["data"] = kgMap{"goal": goal}
	}
	return line
}

func kgSaid(at float64) kgMap {
	return kgMap{"type": "message", "id": "a", "timestamp": kgISO(at), "message": kgMap{"role": "assistant", "content": []any{kgMap{"type": "text", "text": "round done"}}}}
}

func TestOngoingKind(t *testing.T) {
	for agent, want := range map[string]string{"omp": "pi", "pi": "pi", "claude": "claude", "codex": "codex", "agy": "", "": ""} {
		if got := OngoingKind(agent); got != want {
			t.Errorf("OngoingKind(%q) = %q, want %q", agent, got, want)
		}
	}
}

func TestOngoingPiGoal(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.jsonl")
	scan := kgScan()
	of := func(agent string) string { return scan.Of(agent, file, "s", kgT0+60_000) }
	kgWrite(t, file, kgMap{"type": "session", "version": 3, "id": "s", "timestamp": kgISO(kgT0)}, kgMode(kgT0, "goal", kgMap{}))
	kgWant(t, of("omp"), "goal")
	// Rounds come and go without a word on the goal: it still goes on.
	kgAppend(t, file, kgSaid(kgT0+1000), kgSaid(kgT0+5000))
	kgWant(t, of("omp"), "goal")
	kgWant(t, of("pi"), "goal")
	kgAppend(t, file, kgMode(kgT0+6000, "goal_paused", kgMap{"status": "paused"}))
	kgWant(t, of("omp"), "")
	kgAppend(t, file, kgMode(kgT0+7000, "goal", kgMap{"status": "active"}))
	kgWant(t, of("omp"), "goal")
	kgAppend(t, file, kgMode(kgT0+8000, "goal", kgMap{"status": "budget-limited"}))
	kgWant(t, of("omp"), "")
	kgAppend(t, file, kgMode(kgT0+9000, "goal", kgMap{"status": "active"}))
	kgWant(t, of("omp"), "goal")
	kgAppend(t, file, kgMode(kgT0+10_000, "goal", kgMap{"status": "complete"}))
	kgWant(t, of("omp"), "")
}

func TestOngoingPiGoalLeft(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.jsonl")
	scan := kgScan()
	kgWrite(t, file, kgMode(kgT0, "goal", kgMap{}))
	kgWant(t, scan.Of("omp", file, "s", kgT0+GoalStaleMs+1), "")
	kgAppend(t, file, kgMode(kgT0+1000, "none", nil))
	kgWant(t, scan.Of("omp", file, "s", kgT0+60_000), "")
	if d := scan.Detail("omp", file, "s", kgT0+60_000); d == nil || d.Goal == nil || d.Goal.Status != "paused" {
		t.Fatal(kgDetail(t, d))
	}
}

func TestOngoingDetailPiBudget(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.jsonl")
	kgWrite(t, file, kgMode(kgT0+2000, "goal", kgMap{"tokenBudget": 200_000, "tokensUsed": 51_234, "timeUsedSeconds": 312}))
	scan := kgScan()
	kgEq(t, kgDetail(t, scan.Detail("omp", file, "s", kgT0+60_000)), `{"goal":{"objective":"把测试全修好","status":"active","since":`+kgJS(kgT0)+`,"at":`+kgJS(kgT0+2000)+`,"checks":0,"last":null,"earlier":[],"tokenBudget":200000,"tokensUsed":51234,"timeUsedSeconds":312},"loop":null}`)
	// No budget: null, as Node says.
	kgWrite(t, file, kgMode(kgT0+3000, "goal", kgMap{}))
	scan = kgScan()
	kgEq(t, kgDetail(t, scan.Detail("pi", file, "s", kgT0+60_000)), `{"goal":{"objective":"把测试全修好","status":"active","since":`+kgJS(kgT0)+`,"at":`+kgJS(kgT0+3000)+`,"checks":0,"last":null,"earlier":[],"tokenBudget":null,"tokensUsed":0,"timeUsedSeconds":0},"loop":null}`)
}

func TestPiGoalBetweenRounds(t *testing.T) {
	for _, c := range []struct {
		on    bool
		after float64
		want  bool
	}{{true, 900, true}, {true, PiGoalGapMs - 1, true}, {true, PiGoalGapMs, false}, {false, 900, false}} {
		if got := PiGoalBetweenRounds(c.on, kgT0, kgT0+c.after); got != c.want {
			t.Errorf("PiGoalBetweenRounds(%v, +%v) = %v, want %v", c.on, c.after, got, c.want)
		}
	}
}
