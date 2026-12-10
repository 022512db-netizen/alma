package server

// G32a: Go's copy of taskManager's records at a launch that leaves Node
// idle. After Go's startup cleanup (G29) the copy is seeded from tasks.json
// read as loadTasks reads it, so Go can make and change records and write
// the file without Node (tasks.Mirror.Seed). A Node started later pushes its
// snapshot over it; a Node started while Go runs a task alone is told the
// run's id (tasks.LiveEnv) so its startup cleanup leaves the record running.
// Kill switch ALMA_NODE_NODELESS_TASK=1.

import (
	"log"
	"os"

	"github.com/yetone/alma/server-go/internal/tasks"
)

// nodelessTaskOn: Go runs a Node-less turn's Task itself (G32).
func nodelessTaskOn() bool {
	return os.Getenv("ALMA_NODE_NODELESS_TASK") != "1"
}

// taskSeed seeds Go's copy while Node is idle.
func (s *Server) taskSeed() {
	if s.taskMirror == nil || s.taskMirror.Dir == "" || os.Getenv("ALMA_NODE_TASKS") == "1" || !nodelessTaskOn() {
		return // Node pushes no records (or keeps writing them): the copy waits for it
	}
	s.taskSweep.Lock()
	defer s.taskSweep.Unlock()
	if !s.Child.Idle() {
		return // a Node asked for pushes its snapshot
	}
	recs, ok := loadIdleTasks()
	if !ok {
		log.Printf("[GoLazy] task records left to Node")
		return
	}
	seed := make([]tasks.Record, len(recs))
	for i, r := range recs {
		seed[i] = tasks.Record{ID: r.id, Text: r.text, ListText: r.listText}
	}
	s.taskMirror.Seed(seed)
}

// nodeMoreEnv is the env a Node child gets at each start.
func (s *Server) nodeMoreEnv() []string {
	return append(append(append(append(append(append(s.herdrNodeEnv(), s.taskMirror.ChildEnv()...), s.appReadyChildEnv()...), s.selfUpdateEnv()...), s.loopGoNodeEnv()...), s.schedGoNodeEnv()...), s.hbGoNodeEnv()...) // G52, G182, G208, G209, G211
}
