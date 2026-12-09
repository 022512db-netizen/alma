package cron

import (
	"math"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// DueSoon is the cronSoon of server.ts' self-updater busy check (G182):
// cronDueSoon over the listed jobs' cronNextRunAt, so whether an enabled
// job runs within margin of now, either side (one just due may be
// starting). False before the service started (its list is empty then).
func (s *Service) DueSoon(margin time.Duration) bool {
	soon := false
	s.run(func(*task) {
		if !s.started {
			return
		}
		now := float64(s.nowMS())
		m := float64(margin.Milliseconds())
		for _, j := range s.listJobs() {
			o, ok := j.(*jsonx.Object)
			if !ok || o.Val("enabled") == false {
				continue
			}
			iso, ok := s.nextRunAt(o, now).(string)
			if !ok || iso == "" {
				continue
			}
			if t := s.dateParse(iso); !math.IsNaN(t) && t-now > -m && t-now < m {
				soon = true
				return
			}
		}
	})
	return soon
}
