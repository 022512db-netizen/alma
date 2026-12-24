package server

// A quit (an update's relaunch included) cuts off every running turn. Some
// of them end properly on the way out: an ACP agent is closed with the app,
// so its turn fails and writes is_generating = 0, the very flag the next
// start reads to know what to resume. Those chats then sat there until
// somebody told them to go on (Discord: 毛丁). Node set the flag back just
// before it closed the database (startupRecovery.ts
// keepGeneratingAcrossShutdown); Go never did.

import (
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/yetone/alma/server-go/internal/store"
)

// runningThreads is every thread with a turn running now. One the user
// stopped before the quit is no longer among them, so it stays stopped.
func (s *Server) runningThreads() []string {
	if s.Threads == nil || s.Threads.Gen() == nil {
		return nil
	}
	return s.Threads.Gen().Keys()
}

// closeDatabase is the last step of a quit; cutOff is what runningThreads
// said when it began.
func (s *Server) closeDatabase(cutOff []string) {
	s.dbMu.Lock()
	defer s.dbMu.Unlock()
	if s.db == nil {
		return
	}
	s.db.Close()
	s.db = nil
	keepGenerating(filepath.Join(s.cfg.DataDir, store.DBFile), cutOff, time.Now())
}

// keepGenerating flags ids for the next start's recovery. It runs once the
// server's own database is closed, on a connection of its own: a turn still
// winding down can no longer clear the flag after it. The time is the
// quit's, not the turn's start: recovery passes over what is older than two
// hours, and a turn that had been running longer than that was too.
func keepGenerating(path string, ids []string, now time.Time) {
	if len(ids) == 0 {
		return
	}
	if _, err := os.Stat(path); err != nil {
		return // no database to leave it in: never make one here
	}
	db, err := store.Open(path)
	if err != nil {
		log.Printf("[StartupRecovery] could not flag %d interrupted turn(s) for resume: %v", len(ids), err)
		return
	}
	defer db.Close()
	stamp := now.UTC().Format("2006-01-02T15:04:05.000Z")
	kept := 0
	for _, id := range ids {
		if _, err := db.Exec(`UPDATE chat_threads SET is_generating = 1, updated_at = ? WHERE id = ?`, stamp, id); err != nil {
			log.Printf("[StartupRecovery] could not keep thread %s flagged for resume: %v", id, err)
			continue
		}
		kept++
	}
	log.Printf("[StartupRecovery] %d interrupted turn(s) left flagged for resume on next start", kept)
}
