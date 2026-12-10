package threadshttp

// G23: three threads-rt ops answered in Go while the lazy Node child is
// idle (nothing of theirs lives in a Node that has not started):
//
//   - goal-written: goal_updated, through ThreadSync. A new goal Node would
//     open a turn for (a model in the body or on the thread, and Go not
//     sending it) still asks Node;
//   - loop-written that does not start the timer (a stop): loop_updated.
//     Node's looping set is empty and its timer off; once started, its
//     restoreLoops reads the loops back from the database. While Go runs
//     the loops (G50, server/g50_loops.go) a start is answered here too;
//   - time-clues (B47 reactions, after-turn metadata): Node's
//     `void indexMessageTimeClues` runs as refs.IndexMessageTimeClues
//     (IdleTimeClues), in the background as Node's does; a message Go
//     cannot read is sent to Node then.
//
// ALMA_NODE_GEN_LAZY_THREADSRT=1 sends all three to Node, as before.

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// rtIdle: Node is idle and the G23 threads-rt ops run in Go.
func (s *Service) rtIdle() bool {
	return s.NodeIdle != nil && s.NodeIdle() && os.Getenv("ALMA_NODE_GEN_LAZY_THREADSRT") != "1" && s.ThreadSync != nil
}

// goalWrittenIdle is threads-rt goal-written in Go (started: false); false
// = Node answers it.
func (s *Service) goalWrittenIdle(ctx context.Context, db *sql.DB, threadID string, goal, in *jsonx.Object, created, goStarts bool) bool {
	if !s.rtIdle() {
		return false
	}
	if created && goal != nil && !goStarts {
		// startGoalTurn(threadId, body?.model || thread?.model, …): no
		// model, no turn.
		if in != nil && jsonx.Truthy(in.Val("model")) {
			return false
		}
		var m sql.NullString
		err := db.QueryRowContext(ctx, `SELECT model FROM chat_threads WHERE id = ?`, threadID).Scan(&m)
		if (err != nil && !errors.Is(err, sql.ErrNoRows)) || m.String != "" {
			return false
		}
	}
	ev := jsonx.NewObject()
	ev.Set("threadId", threadID)
	if goal != nil {
		ev.Set("goal", goal)
	} else {
		ev.Set("goal", nil)
	}
	s.broadcast(ctx, "goal_updated", ev)
	log.Printf("[threads-g23] goal thread %s: goal_updated broadcast in Go (Node idle)", threadID)
	return true
}

// loopWrittenIdle is threads-rt loop-written in Go: Go's loop timer has
// the write (Node idle, or G208 with Node up), or Node is idle and the
// write starts no timer; false = Node answers it.
func (s *Service) loopWrittenIdle(ctx context.Context, threadID string, loop any, written, start bool) bool {
	// G208: Go's timer holds the loops with Node up too.
	owned := s.LoopsOwned != nil && s.LoopsOwned() && s.ThreadSync != nil
	if !owned && !s.rtIdle() {
		return false
	}
	// G50: Go's loop timer keeps the set and starts on a new loop.
	inGo := s.IdleLoopWritten != nil && s.IdleLoopWritten(threadID, loopActive(loop), written)
	if !inGo && (start || !s.rtIdle()) {
		return false
	}
	if written {
		ev := jsonx.NewObject()
		ev.Set("threadId", threadID)
		ev.Set("loop", loop)
		s.broadcast(ctx, "loop_updated", ev)
	}
	if inGo && owned {
		log.Printf("[threads-g23] loop thread %s: Go's loop timer has it", threadID)
	} else if inGo {
		log.Printf("[threads-g23] loop thread %s: loop_updated broadcast in Go (Node idle, Go's loop timer)", threadID)
	} else {
		log.Printf("[threads-g23] loop thread %s: loop_updated broadcast in Go (Node idle, timer off)", threadID)
	}
	return true
}

// loopActive is isLoopActive on a written loop.
func loopActive(loop any) bool {
	o, ok := jsonx.AsObject(loop)
	return ok && !jsonx.Truthy(o.Val("stoppedAt"))
}

// timeClues is threads-rt time-clues: in Go while Node is idle, else (or
// for a message Go cannot read) Node's.
func (s *Service) timeClues(ctx context.Context, id, tag string) {
	if s.IdleTimeClues == nil || !s.rtIdle() {
		if _, err := s.threadsRT(ctx, "time-clues", "messageId", id); err != nil {
			log.Printf("[%s] time clues for %s: Node did not answer: %v", tag, id, err)
		}
		return
	}
	go func() {
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
		if s.IdleTimeClues(c, id) {
			return
		}
		if _, err := s.threadsRT(c, "time-clues", "messageId", id); err != nil {
			log.Printf("[%s] time clues for %s: Node did not answer: %v", tag, id, err)
		}
	}()
}
