package server

// G22: the schedulers of a lazy launch, Node idle. Node starts both at
// boot: initializeGoCron sends the Go scheduler op start, and
// initializeHeartbeatService sends the Go timer op start. A launch with a
// cron job or the heartbeat on used to start Node for that alone; now Go
// starts them itself, and what needs Node (a tick's turn, an op Go does
// not answer) starts it when it comes:
//
//   - cron: Cron.SelfStart with CRON_DIR and the zone Node would send
//     (getLocalTimezone(), hostTimeZone); the jobs, phases and runs are
//     Go's. Node's op start once woken adopts it (no reset).
//   - heartbeat: Heartbeat.SelfStart, the interval only; a tick wakes Node
//     and is sent once Node's HeartbeatService started.
//
// Kill switches: ALMA_NODE_GEN_LAZY_CRONBOOT=1, ALMA_NODE_GEN_LAZY_HEARTBEATBOOT=1
// (the launch starts Node, as before).

import (
	"context"
	"database/sql"

	"github.com/yetone/alma/server-go/internal/heartbeat"
)

// cronSelfStarts: the cron need r is one Go starts the scheduler for.
// jobs.json alone (Go reads it as Node does); the legacy table's
// migration, an unreadable file or a zone Go cannot name stay Node's.
func (s *Server) cronSelfStarts(r string) bool {
	if r != "cron jobs" || s.Cron == nil || s.Cron.GoOps == nil || !lazyIdleOn("CRONBOOT") {
		return false
	}
	_, ok := s.hostTimeZone()
	return ok
}

func (s *Server) heartbeatSelfStarts() bool {
	return s.Heartbeat != nil && lazyIdleOn("HEARTBEATBOOT")
}

// selfStartSchedulers runs after lazyBoot found no need for Node.
func (s *Server) selfStartSchedulers(ctx context.Context, db *sql.DB) {
	if r := cronJobsNeed(db); r != "" && s.cronSelfStarts(r) {
		tz, _ := s.hostTimeZone()
		s.Cron.SelfStart(userConfigDir("cron"), tz)
	}
	if !s.heartbeatSelfStarts() {
		return
	}
	s.hbTake() // G211: g211_heartown.go
	if st, err := s.Settings.Stored(ctx); err == nil && heartbeat.EnabledIn(st) {
		s.Heartbeat.SelfStart()
	}
}
