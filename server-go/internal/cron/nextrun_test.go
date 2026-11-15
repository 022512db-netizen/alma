package cron

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// GET /api/cron/jobs carries nextRunAt (cronNextRun.ts): the cron pattern's
// next time in its timezone, a future one-shot's time, an interval's live
// phase; null when paused or past.
func TestListCarriesNextRunAt(t *testing.T) {
	h := newHarness(t)
	iso := func(ms int64) string { s, _ := isoString(float64(ms)); return s }
	cronJob := h.mustAdd(`{"name":"daily","scheduleType":"cron","schedule":"0 9 * * *","executionMode":"main","payload":{"threadId":"current-thread","timezone":"Asia/Shanghai"}}`)
	every := h.mustAdd(`{"name":"poll","scheduleType":"every","schedule":"5m","executionMode":"main","payload":{"threadId":"current-thread"}}`)
	future := h.reminder("main", iso(t0+3_600_000))
	paused := h.mustAdd(`{"name":"off","scheduleType":"every","schedule":"1h","executionMode":"main","payload":{"threadId":"current-thread"}}`)
	h.do(func(t *task) { h.s.toggleJob(t, paused.Val("id"), false) })
	h.advance(420_000) // 7 minutes: the interval ticked once and is due again at +10m

	list := func() map[any]any {
		w := httptest.NewRecorder()
		if err := h.s.routeList(w, httptest.NewRequest(http.MethodGet, "/api/cron/jobs", nil), nil, false); err != nil {
			t.Fatal(err)
		}
		v, err := jsonx.Parse(w.Body.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		out := map[any]any{}
		for _, j := range v.([]any) {
			o := j.(*jsonx.Object)
			if !o.Has("nextRunAt") {
				t.Fatalf("no nextRunAt: %s", jsonx.MarshalString(o))
			}
			out[o.Val("id")] = o.Val("nextRunAt")
		}
		return out
	}
	got := list()
	// 09:00 Asia/Shanghai is 01:00Z; the next one after t0+7m.
	c, _ := h.s.nextRunAt(cronJob, float64(t0+420_000)).(string)
	if got[cronJob.Val("id")] != c || c == "" || c[11:19] != "01:00:00" {
		t.Errorf("cron = %v (%q)", got[cronJob.Val("id")], c)
	}
	if want := iso(t0 + 600_000); got[every.Val("id")] != want {
		t.Errorf("every = %v, want %s", got[every.Val("id")], want)
	}
	if want := iso(t0 + 3_600_000); got[future.Val("id")] != want {
		t.Errorf("at = %v, want %s", got[future.Val("id")], want)
	}
	if got[paused.Val("id")] != nil {
		t.Errorf("paused = %v", got[paused.Val("id")])
	}
	// The stored jobs don't gain the field.
	h.do(func(*task) {
		for _, j := range h.s.jobs {
			if j.(*jsonx.Object).Has("nextRunAt") {
				t.Errorf("stored job mutated")
			}
		}
	})

	// A one-shot that is due, an unknown interval phase and a bad pattern have none.
	for _, raw := range []string{
		`{"id":"a","enabled":true,"scheduleType":"at","schedule":"` + iso(t0) + `"}`,
		`{"id":"b","enabled":true,"scheduleType":"every","schedule":"5m"}`,
		`{"id":"c","enabled":true,"scheduleType":"cron","schedule":"not a pattern","payload":{}}`,
		`{"id":"d","enabled":true,"scheduleType":"cron","schedule":"0 9 * * *","payload":{"timezone":"Not/AZone"}}`,
		`{"id":"e","enabled":true,"scheduleType":"weird","schedule":"5m"}`,
	} {
		job := mustParse(t, raw).(*jsonx.Object)
		var v any
		h.do(func(*task) { v = h.s.nextRunAt(job, float64(t0+420_000)) })
		if v != nil {
			t.Errorf("%s = %v", raw, v)
		}
	}
	// The schedule object form: schedule[scheduleType] first.
	job := mustParse(t, `{"id":"f","enabled":true,"scheduleType":"at","schedule":{"cron":"x","at":"`+iso(t0+3_600_000)+`"}}`).(*jsonx.Object)
	if v := h.s.nextRunAt(job, float64(t0)); v != iso(t0+3_600_000) {
		t.Errorf("object schedule = %v", v)
	}
}
