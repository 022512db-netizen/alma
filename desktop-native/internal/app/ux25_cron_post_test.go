package app

import (
	"testing"
	"time"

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
