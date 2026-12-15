package app

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUx28Presets(t *testing.T) {
	loc := time.FixedZone("x", 8*3600)
	ids := func(now time.Time) (out []string) {
		for _, p := range ux28Presets(now) {
			out = append(out, p.id+"@"+p.at.Format("Mon 15:04"))
		}
		return
	}
	cases := []struct {
		now  time.Time
		want []string
	}{
		// Wednesday morning: everything, soonest first.
		{time.Date(2026, 11, 11, 10, 0, 0, 0, loc), []string{"1h@Wed 11:00", "3h@Wed 13:00", "evening@Wed 18:00", "tomorrow@Thu 09:00", "week@Mon 09:00"}},
		// 15:00: In 3 hours is 18:00, the evening's own minute — one row.
		{time.Date(2026, 11, 11, 15, 0, 0, 0, loc), []string{"1h@Wed 16:00", "3h@Wed 18:00", "tomorrow@Thu 09:00", "week@Mon 09:00"}},
		// Late: no evening.
		{time.Date(2026, 11, 11, 21, 30, 0, 0, loc), []string{"1h@Wed 22:30", "3h@Thu 00:30", "tomorrow@Thu 09:00", "week@Mon 09:00"}},
		// Sunday: Next week is tomorrow.
		{time.Date(2026, 11, 15, 20, 0, 0, 0, loc), []string{"1h@Sun 21:00", "3h@Sun 23:00", "tomorrow@Mon 09:00"}},
		// Monday morning: Next week is the Monday after.
		{time.Date(2026, 11, 16, 8, 0, 0, 0, loc), []string{"1h@Mon 09:00", "3h@Mon 11:00", "evening@Mon 18:00", "tomorrow@Tue 09:00", "week@Mon 09:00"}},
	}
	for _, c := range cases {
		got := ids(c.now)
		if len(got) != len(c.want) {
			t.Errorf("%v: got %v, want %v", c.now, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%v: got %v, want %v", c.now, got, c.want)
				break
			}
		}
	}
}

func TestUx28Snoozed(t *testing.T) {
	now := time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC)
	th := func(meta string) *api.Thread { return &api.Thread{ID: "t", Metadata: json.RawMessage(meta)} }
	for meta, want := range map[string]bool{
		``:   false,
		`{}`: false,
		`{"snoozedUntil":"2026-11-11T11:00:00Z"}`:      true,
		`{"snoozedUntil":"2026-11-11T09:00:00Z"}`:      false,
		`{"snoozedUntil":""}`:                          false,
		`{"snoozedUntil":"soon"}`:                      false,
		`{"snoozedUntil":"2026-11-11T19:00:00+08:00"}`: true,
	} {
		if got := ux28Snoozed(th(meta), now); got != want {
			t.Errorf("%s: %v, want %v", meta, got, want)
		}
	}
}

// A thread whose snooze came due wakes at the top of the list, once.
func TestUx28Wake(t *testing.T) {
	a, _ := liveApp()
	// The scan wakes from a goroutine through update: it is held here, so
	// the test's own wake doesn't race it.
	var mu sync.Mutex
	var posted []func()
	a.post = func(fn func()) { mu.Lock(); posted = append(posted, fn); mu.Unlock() }
	a.goneThreads = map[string]bool{}
	past := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	a.threads = []api.Thread{
		{ID: "a", Metadata: json.RawMessage(`{"snoozedUntil":"` + past + `","x":1}`), UpdatedAt: "2020-01-01T00:00:00Z"},
		{ID: "b", Metadata: json.RawMessage(`{"snoozedUntil":"` + future + `"}`)},
		{ID: "c"},
	}
	a.ux28Scan(time.Now())
	if !a.sb.sz.waking["a"] || len(a.sb.sz.ids) != 1 || a.sb.sz.ids[0] != "b" {
		t.Fatalf("scan: waking %v, ids %v", a.sb.sz.waking, a.sb.sz.ids)
	}
	a.ux28Scan(time.Now()) // a second scan doesn't wake it twice
	a.ux28Wake([]string{"a"})
	if !ux28Until(&a.threads[0]).IsZero() || a.threads[0].UpdatedAt == "2020-01-01T00:00:00Z" {
		t.Fatalf("a not woken: %s %s", a.threads[0].Metadata, a.threads[0].UpdatedAt)
	}
	var m map[string]any
	_ = json.Unmarshal(a.threads[0].Metadata, &m)
	if m["x"] != float64(1) {
		t.Fatalf("other metadata lost: %v", m)
	}
	if a.sb.sz.waking["a"] {
		t.Fatal("still waking")
	}
	// A list fetched before the unsnooze landed still carries the old
	// wake time: it must not wake (and toast) again, round after round.
	a.threads[0].Metadata = json.RawMessage(`{"snoozedUntil":"` + past + `","x":1}`)
	a.ux28Scan(time.Now())
	if a.sb.sz.waking["a"] {
		t.Fatalf("a stale copy woke the thread again: woke %v u %v", a.sb.sz.woke, ux28Until(&a.threads[0]))
	}
}

// The unsnooze clears the keys with null: the server merges a metadata
// patch over what it has, so a key merely left out would stay, and the
// thread would wake from the same snooze on every refetch.
func TestUx28UnsnoozeSendsNull(t *testing.T) {
	sent := ux28ClearPatch(map[string]any{"x": 1})
	if v, ok := sent["snoozedUntil"]; !ok || v != nil {
		t.Fatalf("snoozedUntil not cleared with null: %v", sent)
	}
	if v, ok := sent["snoozedAt"]; !ok || v != nil {
		t.Fatalf("snoozedAt not cleared with null: %v", sent)
	}
	if sent["x"] != 1 {
		t.Fatalf("other metadata lost: %v", sent)
	}
}

// Right-click → Snooze → In 1 hour takes the row out of the list and
// into the Snoozed pill; the pill's Wake now brings it back.
func TestUx28SnoozeUI(t *testing.T) {
	a, _ := liveApp()
	now := time.Now().UTC().Format(time.RFC3339)
	a.threads = append(a.threads, api.Thread{ID: "t2", Title: "Second thread", UpdatedAt: now})
	a.goneThreads = map[string]bool{}
	tt := ui.NewTester(a.View, 1100, 760)
	frames := func() {
		for i := 0; i < 20; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	if err := tt.RightClick("Second thread"); err != nil {
		t.Fatal(err)
	}
	frames()
	sn := tt.FindAll("Snooze") // the row's hover clock comes first; the menu's entry last
	if len(sn) == 0 {
		t.Fatalf("no Snooze: %v", tt.Texts())
	}
	m := sn[len(sn)-1]
	tt.ClickAt(m.X+m.W/2, m.Y+m.H/2)
	frames()
	if err := tt.Click("In 1 hour"); err != nil {
		t.Fatalf("In 1 hour: %v; texts %v", err, tt.Texts())
	}
	frames()
	if !ux28Snoozed(a.threadByID("t2"), time.Now()) {
		t.Fatal("t2 not snoozed")
	}
	frames() // the row's exit
	frames()
	if tt.HasText("Second thread") {
		t.Fatalf("snoozed thread still in the list: %v", tt.Texts())
	}
	if err := tt.Click("Snoozed 1"); err != nil {
		t.Fatalf("pill: %v; texts %v", err, tt.Texts())
	}
	frames()
	if !tt.HasText("Second thread") {
		t.Fatalf("pill list lacks the thread: %v", tt.Texts())
	}
	tt.Advance(6 * time.Second) // the Snoozed toast leaves, so only the banner says it
	frames()
	if err := tt.Click("Second thread"); err != nil { // opens it, still snoozed
		t.Fatal(err)
	}
	frames()
	if a.current != "t2" || !tt.HasText("Snoozed until "+ux28When(ux28Until(a.threadByID("t2")), time.Now())) {
		t.Fatalf("open snoozed thread: current %q, texts %v", a.current, tt.Texts())
	}
	if err := tt.Click("Wake now"); err != nil {
		t.Fatalf("Wake now: %v", err)
	}
	frames()
	if ux28Snoozed(a.threadByID("t2"), time.Now()) || tt.HasText("Snoozed 1") {
		t.Fatal("not woken")
	}
}

// A snoozed thread that fails, or stops on a question, wakes now.
func TestUx28RaiseHand(t *testing.T) {
	a, _ := liveApp()
	a.goneThreads = map[string]bool{}
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	meta := json.RawMessage(`{"snoozedUntil":"` + future + `"}`)
	a.threads = append(a.threads,
		api.Thread{ID: "f", Metadata: meta},
		api.Thread{ID: "q", Metadata: meta},
		api.Thread{ID: "z", Metadata: meta})
	prev := sbWaitingCounts
	defer func() { sbWaitingCounts = prev }()
	sbWaitingCounts = func(a *App, id string) (int, int) {
		if id == "q" {
			return 0, 1
		}
		return 0, 0
	}
	a.ux28Scan(time.Now())
	ev := func(typ, id string) api.Event {
		return api.Event{Type: typ, Data: json.RawMessage(`{"threadId":"` + id + `"}`)}
	}
	a.ux28OnEvent(ev("generation_error", "f"))
	a.ux28OnEvent(ev("message_updated", "q"))
	a.ux28OnEvent(ev("message_updated", "z"))
	for id, want := range map[string]bool{"f": false, "q": false, "z": true} {
		if got := ux28Snoozed(a.threadByID(id), time.Now()); got != want {
			t.Errorf("%s snoozed %v, want %v", id, got, want)
		}
	}
}

// TestUx28RowButton: the row's hover clock lists the times, and one snoozes.
func TestUx28RowButton(t *testing.T) {
	a, _ := liveApp()
	now := time.Now().UTC().Format(time.RFC3339)
	a.threads = append(a.threads, api.Thread{ID: "t2", Title: "Second thread", UpdatedAt: now})
	a.goneThreads = map[string]bool{}
	tt := ui.NewTester(a.View, 1100, 760)
	frames := func() {
		for i := 0; i < 20; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	r, ok := tt.Find("Second thread")
	if !ok {
		t.Fatalf("no row: %v", tt.Texts())
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	frames()
	if err := tt.Click("Snooze"); err != nil {
		t.Fatalf("clock: %v; texts %v", err, tt.Texts())
	}
	frames()
	if err := tt.Click("In 3 hours"); err != nil {
		t.Fatalf("In 3 hours: %v; texts %v", err, tt.Texts())
	}
	frames()
	if !ux28Snoozed(a.threadByID("t2"), time.Now()) {
		t.Fatal("t2 not snoozed")
	}
}

func TestUx28UsageLimitRespectsAutoResumeSetting(t *testing.T) {
	a, _ := liveApp()
	a.goneThreads = map[string]bool{}
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	meta := json.RawMessage(`{"snoozedUntil":"` + future + `","snoozeReason":"usage_limit"}`)
	a.threads = append(a.threads,
		api.Thread{ID: "lim-on", Metadata: meta},
		api.Thread{ID: "lim-off", Metadata: meta},
		api.Thread{ID: "err-500", Metadata: meta},
	)
	a.ux28Scan(time.Now())

	// Default (general.autoResumeUsageLimit enabled): 429 usage-limit error keeps thread snoozed.
	a.ux28OnEvent(api.Event{
		Type: "generation_error",
		Data: json.RawMessage(`{"threadId":"lim-on","details":{"statusCode":429,"type":"rate_limit_error"}}`),
	})
	if !ux28Snoozed(a.threadByID("lim-on"), time.Now()) {
		t.Fatalf("lim-on should remain snoozed when autoResumeUsageLimit is enabled")
	}

	// Non-limit 500 error still wakes early.
	a.ux28OnEvent(api.Event{
		Type: "generation_error",
		Data: json.RawMessage(`{"threadId":"err-500","details":{"statusCode":500,"type":"server_error"}}`),
	})
	if ux28Snoozed(a.threadByID("err-500"), time.Now()) {
		t.Fatalf("err-500 should wake early on non-limit error")
	}

	// When general.autoResumeUsageLimit is false, 429 wakes the snoozed thread early.
	a.settingsTree = map[string]any{"general": map[string]any{"autoResumeUsageLimit": false}}
	a.ux28OnEvent(api.Event{
		Type: "generation_error",
		Data: json.RawMessage(`{"threadId":"lim-off","details":{"statusCode":429,"type":"rate_limit_error"}}`),
	})
	if ux28Snoozed(a.threadByID("lim-off"), time.Now()) {
		t.Fatalf("lim-off should wake early when autoResumeUsageLimit is disabled")
	}
}
