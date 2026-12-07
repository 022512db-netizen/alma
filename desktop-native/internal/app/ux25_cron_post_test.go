package app

import (
	"bytes"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// A main-session job's edit can stop posting its result in the
// conversation, and start again (Discord: QC).
func TestCronEditPostToThreadSwitch(t *testing.T) {
	now := time.Now()
	j := api.CronJob{Name: "check", ScheduleType: "every", ExecutionMode: "main"}
	j.Payload.SystemEvent, j.Payload.ThreadID = "check mail", "th1"
	j.Schedule = "30m"
	f := cronFormFor(j, now)
	if !f.switchable || !f.post {
		t.Fatalf("main job: switchable %v post %v", f.switchable, f.post)
	}
	f.post = false
	b, ok := f.patch(now)
	if !ok || b["executionMode"] != "isolated" {
		t.Fatalf("post off: %v %v", ok, b["executionMode"])
	}
	j.ExecutionMode = "isolated"
	f = cronFormFor(j, now)
	if !f.switchable || f.post {
		t.Fatalf("isolated job with a thread: switchable %v post %v", f.switchable, f.post)
	}
	f.post = true
	if b, _ := f.patch(now); b["executionMode"] != "main" {
		t.Fatalf("post on: %v", b["executionMode"])
	}
	j.Payload.ThreadID = ""
	f = cronFormFor(j, now)
	if b, _ := f.patch(now); f.switchable || b["executionMode"] != nil {
		t.Fatalf("plain isolated job: switchable %v mode %v", f.switchable, b["executionMode"])
	}
}

// With a heartbeat conversation every job can post in it, and a long
// prompt keeps the dialog inside the window: its fields scroll between
// the fixed title and buttons (Discord: QC).
func TestCronEditLongPromptAndHeartbeat(t *testing.T) {
	fxWithLang(t, "en")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	a := New()
	a.client = api.NewClient(srv.URL)
	a.settingsTree = map[string]any{"heartbeat": map[string]any{"threadId": "hb1"}}
	a.showSettings("cron", "")
	tt := ui.NewTester(a.SettingsView, 900, 420)
	frames := func() {
		for i := 0; i < 40; i++ {
			time.Sleep(5 * time.Millisecond)
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	st := pageState[cronState](&a.sw, "cron")
	j := api.CronJob{ID: "j1", Name: "digest", ScheduleType: "cron", Schedule: "0 9 * * *", ExecutionMode: "isolated"}
	j.Payload.AgentTurn = "检查 https://example.com/a/very/long/path/without/any/spaces/that/keeps/going/and/going/and/going/forever/and/ever/index.html 的更新" + strings.Repeat("每天读一遍未读邮件并写一份简短的摘要。", 40)
	a.cronEditOpen(st, &j)
	if !st.form.switchable {
		t.Fatal("a job without its own conversation cannot post in the heartbeat's")
	}
	frames()
	if dir := os.Getenv("ALMA_SHOTS"); dir != "" {
		var buf bytes.Buffer
		_ = png.Encode(&buf, tt.Image())
		_ = os.WriteFile(dir+"/cron-long.png", buf.Bytes(), 0o644)
	}
	for _, s := range []string{"Edit scheduled task", "Save", "Cancel"} {
		el, ok := tt.Find(s)
		if !ok {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
		if el.Y < 0 || el.Y+el.H > 420 {
			t.Fatalf("%q at y %v..%v, outside the 420px window", s, el.Y, el.Y+el.H)
		}
	}
}
