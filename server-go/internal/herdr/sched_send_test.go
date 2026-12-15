package herdr

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// ssTimers runs AfterFunc callbacks by hand.
type ssTimers struct {
	mu  sync.Mutex
	due []*ssTimer
}

type ssTimer struct {
	d       time.Duration
	f       func()
	stopped bool
}

func (ft *ssTimers) after(d time.Duration, f func()) func() {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	t := &ssTimer{d: d, f: f}
	ft.due = append(ft.due, t)
	return func() { ft.mu.Lock(); t.stopped = true; ft.mu.Unlock() }
}

// runLive fires every armed, unstopped timer once and returns their delays.
func (ft *ssTimers) runLive() []time.Duration {
	ft.mu.Lock()
	ts := ft.due
	ft.due = nil
	ft.mu.Unlock()
	var ds []time.Duration
	for _, t := range ts {
		ft.mu.Lock()
		stopped := t.stopped
		ft.mu.Unlock()
		if !stopped {
			ds = append(ds, t.d)
			t.f()
		}
	}
	return ds
}

func TestSendSchedulerHoldsWhileBusyThenSends(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	ft := &ssTimers{}
	busy := true
	var sent []string
	ss := &SendScheduler{
		Now:   func() time.Time { return now },
		After: ft.after,
		Hold:  func(string) bool { return busy },
		Send:  func(p, text string) error { sent = append(sent, p+":"+text); return nil },
	}
	info, err := ss.Set("hc:p1", "  run the tests  ", now.Add(10*time.Minute).UnixMilli())
	if err != nil || info.Text != "run the tests" || info.At != now.Add(10*time.Minute).UnixMilli() || info.CreatedAt != now.UnixMilli() {
		t.Fatalf("Set = %+v, %v", info, err)
	}
	if ds := ft.runLive(); len(ds) != 1 || ds[0] != 10*time.Minute {
		t.Fatalf("first timer delays = %v", ds)
	}
	// Busy: held, not dropped, looked at again soon.
	if len(sent) != 0 || ss.Get("hc:p1") == nil {
		t.Fatalf("a busy agent got the send: sent=%v", sent)
	}
	if ds := ft.runLive(); len(ds) != 1 || ds[0] != schedSendHold {
		t.Fatalf("hold delays = %v", ds)
	}
	busy = false
	ft.runLive()
	if len(sent) != 1 || sent[0] != "hc:p1:run the tests" || ss.Get("hc:p1") != nil {
		t.Fatalf("after idle: sent=%v left=%v", sent, ss.Get("hc:p1"))
	}
}

func TestSendSchedulerValidatesAndReplaces(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	ft := &ssTimers{}
	var sent []string
	ss := &SendScheduler{Now: func() time.Time { return now }, After: ft.after,
		Send: func(p, text string) error { sent = append(sent, text); return nil }}
	if _, err := ss.Set("hc:p1", "   ", now.UnixMilli()); err == nil {
		t.Fatal("blank text accepted")
	}
	if _, err := ss.Set("hc:p1", "x", now.Add(31*24*time.Hour).UnixMilli()); err == nil {
		t.Fatal("31 days ahead accepted")
	}
	long := make([]rune, SchedSendMaxText+1)
	for i := range long {
		long[i] = '字'
	}
	if _, err := ss.Set("hc:p1", string(long), now.UnixMilli()); err == nil {
		t.Fatal("over-long text accepted")
	}
	// Past is now.
	info, _ := ss.Set("hc:p1", "first", now.Add(-time.Hour).UnixMilli())
	if info.At != now.UnixMilli() {
		t.Fatalf("past at = %d", info.At)
	}
	ss.Set("hc:p1", "second", now.Add(time.Hour).UnixMilli())
	ft.runLive() // the replaced timer is stopped; only "second" fires
	if len(sent) != 1 || sent[0] != "second" {
		t.Fatalf("sent = %v", sent)
	}
	if ss.Cancel("hc:p1") {
		t.Fatal("cancel after send reported a send")
	}
	ss.Set("hc:p2", "third", now.Add(time.Hour).UnixMilli())
	if !ss.Cancel("hc:p2") || ss.Get("hc:p2") != nil {
		t.Fatal("cancel failed")
	}
	ft.runLive()
	if len(sent) != 1 {
		t.Fatalf("a cancelled send went out: %v", sent)
	}
}

func TestSendSchedulerRetriesThenGivesUp(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	ft := &ssTimers{}
	tries := 0
	ss := &SendScheduler{Now: func() time.Time { return now }, After: ft.after,
		Send: func(string, string) error { tries++; return errors.New("pane not found") }}
	ss.Set("hc:p1", "hello", now.UnixMilli())
	ft.runLive()
	if tries != 1 || ss.Get("hc:p1") == nil {
		t.Fatalf("a failed send was dropped at once: tries=%d", tries)
	}
	for i := 0; i < schedSendMaxTries+5 && ss.Get("hc:p1") != nil; i++ {
		if ds := ft.runLive(); len(ds) != 1 || ds[0] != schedSendRetry {
			t.Fatalf("retry delays = %v", ds)
		}
	}
	if tries != schedSendMaxTries || ss.Get("hc:p1") != nil {
		t.Fatalf("tries=%d left=%v", tries, ss.Get("hc:p1"))
	}
}

func TestSendSchedulerPersists(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	file := filepath.Join(t.TempDir(), "scheduled-sends.json")
	ft := &ssTimers{}
	ss := &SendScheduler{Now: func() time.Time { return now }, After: ft.after, File: file}
	ss.Set("hc:due", "due while off", now.Add(time.Minute).UnixMilli())
	ss.Set("hc:later", "later", now.Add(2*time.Hour).UnixMilli())
	ss.StopAll()

	later := now.Add(time.Hour) // Alma was off for an hour
	ft2 := &ssTimers{}
	var sent []string
	ss2 := &SendScheduler{Now: func() time.Time { return later }, After: ft2.after, File: file,
		Send: func(p, text string) error { sent = append(sent, p); return nil }}
	ss2.Load()
	if g := ss2.Get("hc:later"); g == nil || g.Text != "later" || g.CreatedAt != now.UnixMilli() {
		t.Fatalf("restored = %+v", g)
	}
	ds := ft2.runLive()
	want := map[time.Duration]bool{schedSendBootDelay: true, time.Hour: true}
	if len(ds) != 2 || !want[ds[0]] || !want[ds[1]] {
		t.Fatalf("restored delays = %v", ds)
	}
	if len(sent) != 2 {
		t.Fatalf("sent = %v", sent)
	}
}

func TestSchedSendRoutes(t *testing.T) {
	f := newHub()
	var sent []string
	ss := &SendScheduler{Send: func(p, text string) error { sent = append(sent, p+":"+text); return nil }}
	defer ss.StopAll()
	reg, svc := hubReg(f)
	svc.Runtime = &Runtime{SchedSends: ss}

	routetest.Obj(t, reg, "PUT", "/api/herdr/scheduled-send", `{"pane_id":"hc:p1","at":1}`, 400)
	routetest.Obj(t, reg, "PUT", "/api/herdr/scheduled-send", `{"pane_id":"hc:p1","text":"hi"}`, 400)
	routetest.Obj(t, reg, "PUT", "/api/herdr/scheduled-send", `{"text":"hi","at":1}`, 400)

	at := time.Now().Add(20 * time.Minute).UnixMilli()
	got := routetest.Obj(t, reg, "PUT", "/api/herdr/scheduled-send",
		`{"pane_id":"hc:p1","text":"keep going","at":`+jsonx.FormatNumber(float64(at))+`}`, 200)
	r := objOf(got.Val("result"))
	if r == nil || r.Val("text") != "keep going" || r.Val("at") != float64(at) {
		t.Fatalf("put = %v", got)
	}
	g := routetest.Obj(t, reg, "GET", "/api/herdr/scheduled-send?pane_id=hc:p1", "", 200)
	if objOf(g.Val("result")) == nil {
		t.Fatalf("get = %v", g)
	}
	// An ISO time works too.
	iso := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	routetest.Obj(t, reg, "PUT", "/api/herdr/scheduled-send", `{"pane_id":"hc:p1","text":"x","at":"`+iso+`"}`, 200)

	d := routetest.Obj(t, reg, "DELETE", "/api/herdr/scheduled-send?pane_id=hc:p1", "", 200)
	if d.Val("cancelled") != true {
		t.Fatalf("delete = %v", d)
	}
	g = routetest.Obj(t, reg, "GET", "/api/herdr/scheduled-send?pane=hc:p1", "", 200)
	if g.Val("result") != nil {
		t.Fatalf("get after delete = %v", g)
	}
	if len(sent) != 0 {
		t.Fatalf("sent = %v", sent)
	}
}

func TestPaneExtrasCarryScheduledSend(t *testing.T) {
	x := &PaneExtras{Asleep: NewHerdrSleep("", nil), ScheduledSend: func(id string) *ScheduledSend {
		if id == "hc:p1" {
			return &ScheduledSend{PaneID: id, Text: "hi", At: 5, CreatedAt: 1}
		}
		return nil
	}}
	out := x.Extras("hc:p1", jsonx.NewObject())
	s := objOf(out.Val("scheduled_send"))
	if s == nil || s.Val("text") != "hi" || s.Val("at") != float64(5) {
		t.Fatalf("extras = %v", out)
	}
	if o := x.Extras("hc:p2", jsonx.NewObject()); o != nil && o.Val("scheduled_send") != nil {
		t.Fatalf("p2 extras = %v", o)
	}
}
