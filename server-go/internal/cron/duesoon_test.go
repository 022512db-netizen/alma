package cron

import (
	"testing"
	"time"
)

// G182: the self-updater's cronSoon is cronDueSoon over the list's
// nextRunAt, within the margin on either side.
func TestG182DueSoon(t *testing.T) {
	h := newHarness(t)
	iso := func(ms int64) string { s, _ := isoString(float64(ms)); return s }
	if h.s.DueSoon(2 * time.Minute) {
		t.Fatal("no jobs: due soon")
	}
	later := h.reminder("main", iso(t0+3_600_000))
	if h.s.DueSoon(2 * time.Minute) {
		t.Fatal("a job an hour out: due soon")
	}
	h.advance(3_600_000 - 90_000) // 90s before it
	if !h.s.DueSoon(2 * time.Minute) {
		t.Fatal("a job 90s out: not due soon")
	}
	if h.s.DueSoon(time.Minute) {
		t.Fatal("90s out with a one-minute margin: due soon")
	}
	h.do(func(t *task) { h.s.toggleJob(t, later.Val("id"), false) })
	if h.s.DueSoon(2 * time.Minute) {
		t.Fatal("a paused job: due soon")
	}
	every := h.mustAdd(`{"name":"poll","scheduleType":"every","schedule":"1m","executionMode":"main","payload":{"threadId":"current-thread"}}`)
	if !h.s.DueSoon(2 * time.Minute) {
		t.Fatalf("an interval due in a minute: not due soon (%v)", every.Val("id"))
	}

	var nilStarted Service
	if nilStarted.DueSoon(2 * time.Minute) {
		t.Fatal("not started: due soon")
	}
}
