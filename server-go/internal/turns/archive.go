// go-bridge(turn-finish): a Go turn reports its end to the thread archiver
// in Go.
//
// finalizeTurn (server.ts) schedules, in its deferred setImmediate block,
// the archive of the thread: with ALMA_GO_ARCHIVE_URL set (the archiver
// group on, B54) a POST of {op:'thread', threadId} to Go's
// /__alma_go/archive-node, which is archiver.Service.ArchiveThread (20 s
// per-thread debounce). A Go turn now tells Node (outcome.archiveByGo) that
// it calls ArchiveThread itself, once /turn/finish answers without
// `aborted` (finalize ran; a turn Node's retry shell adopted had scheduled
// the archive before the rethrow, so it archives too). ALMA_NODE_TURN_ARCHIVE=1
// keeps the report in Node.
package turns

import (
	"log"
	"os"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// archiveInGo reports whether a Go turn reports its end to the archiver
// itself (kill switch ALMA_NODE_TURN_ARCHIVE=1).
func archiveInGo() bool { return os.Getenv("ALMA_NODE_TURN_ARCHIVE") != "1" }

// archiver is the Go archiver's ArchiveThread while Go owns the archiver,
// else nil (Node runs its own, or the kill switch is on).
func (r *Runner) archiver() func(threadID string) {
	if !archiveInGo() || r.Archive == nil {
		return nil
	}
	return r.Archive()
}

// finishArchive is finalizeTurn's archive report for a turn whose outcome
// said archiveByGo.
func (t *turn) finishArchive(o *nodebridge.TurnOutcome, resp *nodebridge.TurnFinishResponse, err error) {
	if o == nil || !o.ArchiveByGo || err != nil || resp == nil || resp.Aborted {
		return
	}
	if a := t.r.archiver(); a != nil {
		a(t.p.ThreadID)
		log.Printf("[turn-finish] thread %s: archive reported in Go", t.p.ThreadID)
	}
}
