package server

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func g50Parse(t *testing.T, s string) any {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestG50ReadAndDecide(t *testing.T) {
	const start = 1_800_000_000_000.0
	for _, c := range []struct {
		meta         string
		active, sure bool
	}{
		{`{}`, false, true},
		{`[]`, false, true},
		{`{"loop":null}`, false, true},
		{`{"loop":"x"}`, false, true},
		{`{"loop":{"intervalMs":60000}}`, false, true}, // no text prompt: getLoop null
		{`{"loop":{"prompt":"p","intervalMs":60000,"startedAt":1,"iterations":0,"stoppedAt":5}}`, false, true}, // stopped
		{`{"loop":{"prompt":"p","intervalMs":60000,"startedAt":1,"iterations":0,"stoppedAt":0}}`, true, true},
		{`{"loop":{"prompt":"p","intervalMs":60000,"startedAt":1,"iterations":0,"lastFiredAt":null}}`, true, true},
		{`{"loop":{"prompt":"p","intervalMs":"60000","startedAt":1,"iterations":0}}`, true, false},
		{`{"loop":{"prompt":"p","intervalMs":60000,"startedAt":1,"iterations":0,"lastFiredAt":"x"}}`, true, false},
	} {
		_, active, sure := readLoop(g50Parse(t, c.meta))
		if active != c.active || sure != c.sure {
			t.Errorf("%s: active %v sure %v", c.meta, active, sure)
		}
	}
	// restoreLoops' test takes any truthy loop not stopped.
	for meta, want := range map[string]bool{`{"loop":"x"}`: true, `{"loop":{"stoppedAt":1}}`: false, `{"loop":0}`: false, `[1]`: false} {
		if loopActiveIn(g50Parse(t, meta)) != want {
			t.Errorf("loopActiveIn %s", meta)
		}
	}

	l, _, _ := readLoop(g50Parse(t, `{"loop":{"prompt":"p","intervalMs":600000,"startedAt":1800000000000,"iterations":3}}`))
	for _, c := range []struct {
		now    float64
		busy   bool
		action string
		reason string
	}{
		{start + 599_999, false, "wait", ""},
		{start + 600_000, false, "fire", ""},
		{start + 600_000, true, "wait", ""},
		{start + loopExpiryMs, false, "stop", "Loop expired after 7 days (3 iterations)."},
	} {
		if a, r := l.decide(c.now, c.busy); a != c.action || r != c.reason {
			t.Errorf("%v %v: %s %q", c.now, c.busy, a, r)
		}
	}
	l.fired, l.lastFiredAt = true, start+1_000_000
	if l.nextAt() != start+1_600_000 {
		t.Errorf("nextAt %v", l.nextAt())
	}
	if a, _ := l.decide(start+1_599_999, false); a != "wait" {
		t.Errorf("after a fire: %s", a)
	}
	l.iterations = 200
	if a, r := l.decide(start+2_000_000, false); a != "stop" || r != "Loop stopped after 200 iterations." {
		t.Errorf("ceiling: %s %q", a, r)
	}
	for ms, want := range map[float64]string{60_000: "1m", 600_000: "10m", 3_600_000: "1h", 5_400_000: "90m", 86_400_000: "1d", 172_800_000: "2d"} {
		if got := describeLoopInterval(ms); got != want {
			t.Errorf("describe %v: %s", ms, got)
		}
	}
}

func g50Loop(t *testing.T, db *sql.DB, id, loop string) {
	t.Helper()
	if _, err := db.Exec(`UPDATE chat_threads SET metadata = ? WHERE id = ?`, `{"note":1,"loop":`+loop+`}`, id); err != nil {
		t.Fatal(err)
	}
}

func g50Read(t *testing.T, db *sql.DB, id string) (loop *jsonx.Object, updated string) {
	t.Helper()
	meta, _, updated := g49Meta(t, db, id)
	m, _ := jsonx.AsObject(g50Parse(t, meta))
	loop, _ = jsonx.AsObject(m.Val("loop"))
	return loop, updated
}

func TestG50Tick(t *testing.T) {
	db := routetest.DB(t, g49Schema)
	now := 1_800_000_000_000.0
	busy := map[string]bool{}
	var turns, sent, needs []string
	startBusy, startFail := false, false
	d := loopDeps{
		db:   func() *sql.DB { return db },
		busy: func(id string) bool { return busy[id] },
		startTurn: func(id string, frame []byte) (string, bool, bool) {
			if startBusy || startFail {
				return "", false, startBusy
			}
			turns = append(turns, string(frame))
			return "c1", true, false
		},
		broadcast: func(_ context.Context, id string, loop *jsonx.Object) {
			sent = append(sent, id+" "+loop.String())
		},
		need: func(r string) { needs = append(needs, r) },
		now:  func() float64 { return now },
	}
	ctx := context.Background()
	const loop = `{"prompt":"check the deploy","intervalMs":600000,"startedAt":1799999400000,"iterations":2}`
	g50Loop(t, db, "t1", loop)
	tm := newLoopTimer([]string{"t1"})

	// Not due yet: nothing written.
	now = 1_799_999_400_000 + 599_000
	if loopTick(ctx, tm, d) || len(turns) != 0 || len(sent) != 0 {
		t.Fatalf("early: %v %v", turns, sent)
	}

	// Due: marked fired (updatedAt bumped), loop_updated, the loop turn.
	now = 1_800_000_000_000
	if loopTick(ctx, tm, d) || len(turns) != 1 || len(sent) != 1 {
		t.Fatalf("due: %v %v", turns, sent)
	}
	want := `{"type":"generate_response","data":{"threadId":"t1","model":"openai:gpt","userMessage":{"role":"user","parts":[{"type":"text","text":"check the deploy"}]},"source":"loop","userMessageMetadata":{"almaLoopTurn":true}}}`
	if turns[0] != want {
		t.Fatalf("frame: %s", turns[0])
	}
	got, updated := g50Read(t, db, "t1")
	if got.String() != `{"prompt":"check the deploy","intervalMs":600000,"startedAt":1799999400000,"iterations":3,"lastFiredAt":1800000000000}` || updated == "2026-01-01T00:00:00.000Z" {
		t.Fatalf("marked: %s %s", got, updated)
	}
	if sent[0] != "t1 "+got.String() {
		t.Fatalf("broadcast: %v", sent)
	}

	// Busy: waits (the slot is skipped, not queued).
	now += 600_000
	busy["t1"] = true
	if loopTick(ctx, tm, d) || len(turns) != 1 {
		t.Fatalf("busy: %v", turns)
	}
	busy["t1"] = false

	// The claim lost to a turn starting meanwhile: put back as it was.
	startBusy = true
	sent = nil
	if loopTick(ctx, tm, d) || len(sent) != 2 {
		t.Fatalf("claim lost: %v", sent)
	}
	if got2, _ := g50Read(t, db, "t1"); got2.String() != got.String() {
		t.Fatalf("not put back: %s", got2)
	}

	// Not sent at all: put back, and Node has it.
	startBusy, startFail = false, true
	if !loopTick(ctx, tm, d) || len(needs) != 1 || needs[0] != "thread loop" {
		t.Fatalf("not sent: %v", needs)
	}
	if got2, _ := g50Read(t, db, "t1"); got2.String() != got.String() {
		t.Fatalf("not put back: %s", got2)
	}
	startFail = false

	// No model: stopped, out of the set.
	g50Loop(t, db, "t2", loop)
	tm = newLoopTimer([]string{"t2"})
	sent = nil
	if loopTick(ctx, tm, d) || tm.size() != 0 || len(sent) != 1 {
		t.Fatalf("no model: %v %v", tm.list(), sent)
	}
	if got, _ := g50Read(t, db, "t2"); !strings.HasSuffix(got.String(), `"iterations":2,"stoppedAt":1800000600000,"stoppedReason":"thread has no model"}`) {
		t.Fatalf("no model: %s", got)
	}

	// Expired: stopped with decideLoopTick's reason.
	g50Loop(t, db, "t1", `{"prompt":"p","intervalMs":60000,"startedAt":1,"iterations":4}`)
	tm = newLoopTimer([]string{"t1", "gone"})
	if loopTick(ctx, tm, d) || tm.size() != 0 {
		t.Fatalf("expired: %v", tm.list())
	}
	if got, _ := g50Read(t, db, "t1"); !strings.HasSuffix(got.String(), `"stoppedReason":"Loop expired after 7 days (4 iterations)."}`) {
		t.Fatalf("expired: %s", got)
	}

	// Stopped elsewhere: just leaves the set.
	sent = nil
	tm = newLoopTimer([]string{"t1"})
	if loopTick(ctx, tm, d) || tm.size() != 0 || len(sent) != 0 {
		t.Fatalf("stopped: %v %v", tm.list(), sent)
	}

	// An active loop Go cannot read: Node's.
	g50Loop(t, db, "t1", `{"prompt":"p","intervalMs":"1m","startedAt":1,"iterations":0}`)
	tm = newLoopTimer([]string{"t1"})
	needs = nil
	if !loopTick(ctx, tm, d) || len(needs) != 1 || needs[0] != "thread loops unreadable" {
		t.Fatalf("unreadable: %v", needs)
	}
}

func TestG50RestoreAndList(t *testing.T) {
	db := routetest.DB(t, g49Schema)
	db.Exec(`INSERT INTO chat_threads (id, title, model, metadata, created_at, updated_at, is_favorited, prompt_app_id) VALUES
	 ('t3', 'Three', 'm', '{"loop":{"prompt":"fav","intervalMs":60000,"startedAt":5,"iterations":0}}', 'x', '2026-01-02T00:00:00.000Z', 1, NULL),
	 ('t4', 'Four', 'm', '{"loop":{"prompt":"app","intervalMs":60000,"startedAt":5,"iterations":0}}', 'x', '2026-01-03T00:00:00.000Z', 0, 'app1'),
	 ('t5', 'Five', 'm', '{"loop":{"prompt":"done","stoppedAt":9}}', 'x', '2026-01-03T00:00:00.000Z', 0, NULL)`)
	g50Loop(t, db, "t1", `{"prompt":"a","intervalMs":60000,"startedAt":10,"iterations":1,"lastFiredAt":100}`)
	g50Loop(t, db, "t2", `{"prompt":"b","intervalMs":120000,"startedAt":10,"iterations":0}`)
	db.Exec(`UPDATE chat_threads SET updated_at = '2026-01-05T00:00:00.000Z' WHERE id = 't2'`)
	ids, err := restoreLoopIDs(context.Background(), db)
	if err != nil || strings.Join(ids, ",") != "t3,t2,t1" {
		t.Fatalf("restore: %v %v", ids, err)
	}
	list, ok := loopsList(context.Background(), db, append(ids, "t4", "t5", "gone"))
	if !ok {
		t.Fatal("list refused")
	}
	got := string(jsonx.Marshal(list))
	want := `[{"threadId":"t3","title":"Three","prompt":"fav","intervalMs":60000,"startedAt":5,"iterations":0,"nextAt":60005},` +
		`{"threadId":"t2","title":"Two","prompt":"b","intervalMs":120000,"startedAt":10,"iterations":0,"nextAt":120010},` +
		`{"threadId":"t1","title":"One","prompt":"a","intervalMs":60000,"startedAt":10,"iterations":1,"lastFiredAt":100,"nextAt":60100},` +
		`{"threadId":"t4","title":"Four","prompt":"app","intervalMs":60000,"startedAt":5,"iterations":0,"nextAt":60005}]`
	if got != want {
		t.Fatalf("list:\n%s\nwant\n%s", got, want)
	}
	db.Exec(`UPDATE chat_threads SET metadata = '{"loop":' WHERE id = 't1'`)
	if _, err := restoreLoopIDs(context.Background(), db); err == nil {
		t.Fatal("unreadable metadata restored")
	}
}

// The timer ticks only while the set has a thread; a written loop starts
// it, and nothing is taken once it has ended.
func TestG50Run(t *testing.T) {
	db := routetest.DB(t, g49Schema)
	ticks := make(chan struct{}, 8)
	d := loopDeps{
		db: func() *sql.DB {
			select {
			case ticks <- struct{}{}:
			default:
			}
			return db
		},
		busy:      func(string) bool { return false },
		startTurn: func(string, []byte) (string, bool, bool) { return "", true, false },
		broadcast: func(context.Context, string, *jsonx.Object) {},
		need:      func(string) {},
		now:       func() float64 { return float64(time.Now().UnixMilli()) },
	}
	g50Loop(t, db, "t1", `{"prompt":"p","intervalMs":60000,"startedAt":`+jsonx.FormatNumber(float64(time.Now().UnixMilli()))+`,"iterations":0}`)
	ctx, cancel := context.WithCancel(context.Background())
	tm := newLoopTimer(nil)
	done := make(chan struct{})
	go func() { loopRun(ctx, tm, d, 20*time.Millisecond); close(done) }()
	select {
	case <-ticks:
		t.Fatal("ticked with no loop")
	case <-time.After(150 * time.Millisecond):
	}
	if !tm.written("t1", true, true) {
		t.Fatal("write refused")
	}
	select {
	case <-ticks:
	case <-time.After(5 * time.Second):
		t.Fatal("no tick after a loop was written")
	}
	tm.written("t1", false, true)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timer did not end")
	}
	tm.stop()
	if tm.written("t2", true, true) || tm.size() != 0 {
		t.Fatal("written after stop")
	}
	s := &Server{}
	if s.loopsInGo() || s.loopWrittenGo("t1", true, true) {
		t.Fatal("no child, no threads: in Go")
	}
}
