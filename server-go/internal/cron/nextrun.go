package cron

import (
	"math"

	"github.com/yetone/alma/server-go/internal/cron/croner"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// livePhase is liveIntervalPhases' entry: when an interval ticks next, as
// this process's timer last armed it.
type livePhase struct {
	schedule   string
	intervalMs float64
	nextTickAt float64
}

// scheduleString is cronNextRun.ts scheduleString.
func scheduleString(job *jsonx.Object) string {
	sch := job.Val("schedule")
	if v, ok := sch.(string); ok {
		return v
	}
	var v any
	for _, k := range []string{toStr(job.Val("scheduleType")), "every", "cron", "at"} {
		if v = get(sch, k); !nullish(v) {
			break
		}
	}
	str, _ := v.(string)
	return str
}

// nextRunAt is cronNextRunAt: when a job runs next, as an ISO time, or nil
// (JSON null) when it won't — paused, a one-shot already due, an interval
// whose live phase isn't known, a bad pattern. Read-only.
func (s *Service) nextRunAt(job *jsonx.Object, now float64) any {
	if !truthy(job.Val("enabled")) {
		return nil
	}
	schedule := scheduleString(job)
	at := func(ms float64) any {
		if v, err := isoString(ms); err == nil {
			return v
		}
		return nil
	}
	switch job.Val("scheduleType") {
	case "at":
		if t := s.dateParse(schedule); !math.IsNaN(t) && t > now {
			return at(t)
		}
	case "cron":
		tz, _ := get(job.Val("payload"), "timezone").(string)
		c, err := croner.Parse(schedule, tz)
		if err != nil {
			return nil
		}
		if next, ok := c.Next(s.now()); ok {
			return at(float64(next.UnixMilli()))
		}
	case "every":
		p, ok := s.live[mapKey(job.Val("id"))]
		if !ok || p.schedule != schedule || !(p.intervalMs > 0) {
			return nil
		}
		t := p.nextTickAt
		if t < now {
			t += math.Ceil((now-t)/p.intervalMs) * p.intervalMs
		}
		return at(t)
	}
	return nil
}
