package server

// G23: the cron CRUD of a lazy launch with no job, Node idle. Node's
// initializeGoCron starts the Go scheduler at boot whether or not a job
// exists; a launch with jobs.json's jobs has Go start it itself
// (selfStartSchedulers), and one with none left it unstarted, so the
// first POST/PUT/DELETE/toggle/run/runs or GET of a job asked Node to
// start for that op start alone. Now Go starts the scheduler the way
// selfStartSchedulers does (CRON_DIR, the zone Node would send) and the
// route answers as the started service Node's boot would have made; a
// job's turn wakes Node when it fires, and Node's op start once woken
// adopts the running scheduler.
//
// The legacy cron_jobs table's migration, an unreadable jobs.json, a zone
// Go cannot name or the scheduler's ops answered by Node stay Node's.
// Kill switch: ALMA_NODE_GEN_LAZY_CRONCRUD=1.

import "sync"

var cronSelfStartMu sync.Mutex

// cronSelfStartIdle starts the scheduler for a cron route while Node is
// idle; false: the route waits for Node's start, as before.
func (s *Server) cronSelfStartIdle() bool {
	if s.Cron == nil || s.Cron.GoOps == nil || !s.idleFor("CRONCRUD") || !lazyIdleOn("CRONBOOT") {
		return false
	}
	db := s.DB()
	if db == nil {
		return false
	}
	if r := cronJobsNeed(db); r != "" && r != "cron jobs" {
		return false
	}
	tz, ok := s.hostTimeZone()
	if !ok {
		return false
	}
	cronSelfStartMu.Lock()
	defer cronSelfStartMu.Unlock()
	if !s.Cron.Started() {
		s.Cron.SelfStart(userConfigDir("cron"), tz)
	}
	return true
}
