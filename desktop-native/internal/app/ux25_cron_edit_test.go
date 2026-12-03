package app

import (
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A task made or edited by hand (Discord: SongRenShuo): each shape the
// dialog offers turns into the schedule the server takes, and a job's
// schedule reads back into the shape that made it.
func TestCronFormSchedule(t *testing.T) {
	now := time.Date(2026, 12, 3, 13, 20, 0, 0, time.Local)
	cases := []struct {
		f         cronForm
		typ, want string
		bad       bool
	}{
		{cronForm{kind: "daily", clock: "9:05"}, "cron", "5 9 * * *", false},
		{cronForm{kind: "weekdays", clock: "18:30"}, "cron", "30 18 * * 1-5", false},
		{cronForm{kind: "daily", clock: "25:00"}, "", "", true},
		{cronForm{kind: "daily", clock: ""}, "", "", false},
		{cronForm{kind: "every", n: "45", unit: "m"}, "every", "45m", false},
		{cronForm{kind: "every", n: "2", unit: "h"}, "every", "2h", false},
		{cronForm{kind: "every", n: "0", unit: "h"}, "", "", true},
		{cronForm{kind: "cron", expr: " 0  9 * * 1 "}, "cron", "0 9 * * 1", false},
		{cronForm{kind: "cron", expr: "0 9 *"}, "", "", true},
		{cronForm{kind: "at", at: "2026-12-03 13:00"}, "", "", true}, // passed
	}
	for _, c := range cases {
		typ, got, bad := c.f.schedule(now)
		if typ != c.typ || got != c.want || (bad != "") != c.bad {
			t.Errorf("%+v: got %q %q bad=%q, want %q %q bad=%v", c.f, typ, got, bad, c.typ, c.want, c.bad)
		}
	}
	typ, at, _ := cronForm{kind: "at", at: "2026-12-04 09:00"}.schedule(now)
	if want := time.Date(2026, 12, 4, 9, 0, 0, 0, time.Local).UTC().Format("2006-01-02T15:04:05.000Z"); typ != "at" || at != want {
		t.Errorf("once: got %q %q, want at %q", typ, at, want)
	}
}

func TestCronFormBody(t *testing.T) {
	now := time.Now()
	f := cronNewForm(now)
	if _, ok := f.body(now); ok {
		t.Fatal("a task with nothing to do saved")
	}
	f.prompt = "  Summarize my unread email\nthen file it  "
	b, ok := f.body(now)
	if !ok {
		t.Fatal("a daily task at 09:00 did not save")
	}
	if b["name"] != "Summarize my unread email" || b["scheduleType"] != "cron" || b["schedule"] != "0 9 * * *" || b["executionMode"] != "isolated" {
		t.Errorf("body = %v", b)
	}
	if pl := b["payload"].(map[string]any); pl["agentTurn"] != "Summarize my unread email\nthen file it" {
		t.Errorf("payload = %v", pl)
	}

	// An edit keeps a main job's mode and writes the field its prompt is.
	j := api.CronJob{ID: "j1", Name: "status", ScheduleType: "every", Schedule: "2h", ExecutionMode: "main",
		Payload: api.CronJobPayload{SystemEvent: "check status"}}
	f = cronFormFor(j, now)
	if f.kind != "every" || f.n != "2" || f.unit != "h" || f.prompt != "check status" {
		t.Fatalf("form for %+v = %+v", j, f)
	}
	f.n = "3"
	p, ok := f.patch(now)
	if !ok {
		t.Fatal("edit did not save")
	}
	if _, has := p["executionMode"]; has || p["schedule"] != "3h" || p["name"] != "status" {
		t.Errorf("patch = %v", p)
	}
	if pl := p["payload"].(map[string]any); pl["systemEvent"] != "check status" || pl["agentTurn"] != nil {
		t.Errorf("patch payload = %v", pl)
	}
}

func TestCronFormFor(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		typ, sched string
		kind       string
	}{
		{"cron", "0 9 * * *", "daily"},
		{"cron", "30 18 * * 1-5", "weekdays"},
		{"cron", "0 9 * * 1", "cron"},
		{"cron", "*/15 * * * *", "cron"},
		{"every", "30m", "every"},
		{"at", "2026-12-25T01:00:00.000Z", "at"},
	} {
		f := cronFormFor(api.CronJob{ScheduleType: c.typ, Schedule: c.sched}, now)
		if f.kind != c.kind {
			t.Errorf("%s %q read as %q, want %q", c.typ, c.sched, f.kind, c.kind)
		}
		if typ, got, _ := f.schedule(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); c.kind != "at" && (typ != c.typ || got != c.sched) {
			t.Errorf("%s %q round-trips to %s %q", c.typ, c.sched, typ, got)
		}
	}
	if f := cronFormFor(api.CronJob{ScheduleType: "cron", Schedule: "0 9 * * *"}, now); f.clock != "09:00" {
		t.Errorf("clock = %q", f.clock)
	}
}

// New task makes one by hand: the empty page offers it, the prompt takes
// focus, and Save posts a daily isolated task; the pencil on a card edits
// one's schedule in place.
func TestCronEditDialog(t *testing.T) {
	fxWithLang(t, "en")
	var mu sync.Mutex
	var posted, put map[string]any
	jobs := `[]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/cron/jobs":
			w.Write([]byte(jobs))
		case r.Method == "POST" && r.URL.Path == "/api/cron/jobs":
			json.Unmarshal(b, &posted)
			jobs = `[{"id":"j1","name":"Inbox digest","scheduleType":"cron","schedule":"0 9 * * *","executionMode":"isolated","payload":{"agentTurn":"Summarize my inbox"},"enabled":true,"runCount":0}]`
			w.Write([]byte(`{"id":"j1"}`))
		case r.Method == "PUT" && r.URL.Path == "/api/cron/jobs/j1":
			json.Unmarshal(b, &put)
			w.Write([]byte(`{}`))
		default:
			w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer srv.Close()
	a := New()
	a.client = api.NewClient(srv.URL)
	a.settingsTree = map[string]any{}
	a.showSettings("cron", "")
	tt := ui.NewTester(a.SettingsView, 1000, 900)
	frames := func() {
		for i := 0; i < 30; i++ {
			time.Sleep(5 * time.Millisecond)
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
	}
	shot := func(name string) {
		if dir := os.Getenv("ALMA_SHOTS"); dir != "" {
			var buf bytes.Buffer
			_ = png.Encode(&buf, tt.Image())
			_ = os.WriteFile(dir+"/"+name+".png", buf.Bytes(), 0o644)
		}
	}
	frames()
	shot("cron-empty")
	if err := tt.Click("New task"); err != nil {
		t.Fatalf("the empty page offers no New task: %v %q", err, tt.Texts())
	}
	frames()
	if !tt.HasText("New scheduled task") || !tt.HasText("Every day") {
		t.Fatalf("no dialog: %q", tt.Texts())
	}
	tt.Type("Summarize my inbox")
	frames()
	shot("cron-new")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	frames()
	mu.Lock()
	if posted["scheduleType"] != "cron" || posted["schedule"] != "0 9 * * *" || posted["name"] != "Summarize my inbox" || posted["executionMode"] != "isolated" {
		mu.Unlock()
		t.Fatalf("POST %v", posted)
	}
	mu.Unlock()
	frames()
	if !tt.HasText("Inbox digest") {
		t.Fatalf("the new task is not listed: %q", tt.Texts())
	}
	edits := tt.FindAll("Edit")
	if len(edits) != 1 {
		t.Fatalf("want an Edit button on the card, got %d", len(edits))
	}
	e := edits[0]
	tt.ClickAt(e.X+e.W/2, e.Y+e.H/2)
	frames()
	if !tt.HasText("Edit scheduled task") {
		t.Fatalf("no edit dialog: %q", tt.Texts())
	}
	st := pageState[cronState](&a.sw, "cron")
	if st.form.kind != "daily" || st.form.clock != "09:00" || st.form.prompt != "Summarize my inbox" {
		t.Fatalf("edit form = %+v", st.form)
	}
	st.form.kind, st.form.clock = "weekdays", "08:30"
	frames()
	shot("cron-edit")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	frames()
	mu.Lock()
	defer mu.Unlock()
	if put["schedule"] != "30 8 * * 1-5" || put["scheduleType"] != "cron" || put["name"] != "Inbox digest" {
		t.Fatalf("PUT %v", put)
	}
}
