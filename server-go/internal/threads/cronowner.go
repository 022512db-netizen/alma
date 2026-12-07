package threads

// G27 (PLAN.md): the cron identity of a Node-less turn. Node's
// generateChatResponse ties a cron send's controller to its run
// (cronGenerationOwners: {cronRunId, cronAttemptId} from the send's
// userMessageMetadata), and the WS handler stops a generation for a stop
// that names one (expectedCronGeneration, CronService's timeout) only when
// matchesCronGenerationStop holds. A cron send the idle driver runs as a
// Node-less turn has no controller in Node: its identity is kept here, by
// the generation (genreg's gid, which a retry's attempt keeps), and such a
// stop is served as the turn's stop (localStopTurn), with Node attached or
// not. Any other stop that names a cron run goes on as before (no
// generation of Node's matches: nothing is stopped).
//
// Not served in Go: a cron stop while the idle driver prepares the send (no
// generation yet; Node's controller exists then, CronService's timeout is
// minutes past it).

import (
	"encoding/json"
	"sync"

	"github.com/yetone/alma/server-go/internal/genreg"
)

// cronOwner is a Node-less cron turn's identity, under its generation.
type cronOwner struct {
	gid            uint64
	runID, attempt any
}

type cronOwners struct {
	mu sync.Mutex
	m  map[string]cronOwner
}

// cronSend is what a send's frame names of a cron run.
type cronSend struct {
	Data struct {
		Source              json.RawMessage `json:"source"`
		UserMessageMetadata struct {
			CronRunID     any `json:"cronRunId"`
			CronAttemptID any `json:"cronAttemptId"`
		} `json:"userMessageMetadata"`
	} `json:"data"`
}

// setCronOwner records (or, for a send that is not cron's, forgets) the
// cron identity of the thread's generation gid: opts.source === 'cron'.
func (s *Service) setCronOwner(threadID string, gid uint64, msg []byte) {
	var f cronSend
	_ = json.Unmarshal(msg, &f)
	s.crons.mu.Lock()
	defer s.crons.mu.Unlock()
	if string(f.Data.Source) != `"cron"` {
		delete(s.crons.m, threadID)
		return
	}
	if s.crons.m == nil {
		s.crons.m = map[string]cronOwner{}
	}
	md := f.Data.UserMessageMetadata
	s.crons.m[threadID] = cronOwner{gid: gid, runID: md.CronRunID, attempt: md.CronAttemptID}
}

// cronStopTurn is the Node-less turn a stop naming expected stops
// (matchesCronGenerationStop against its generation's identity), "" none.
func (s *Service) cronStopTurn(threadID string, expected json.RawMessage) string {
	if s.ctl == nil {
		return ""
	}
	var want struct {
		RunID   any `json:"cronRunId"`
		Attempt any `json:"cronAttemptId"`
	}
	if json.Unmarshal(expected, &want) != nil {
		return ""
	}
	run, ok1 := want.RunID.(string)
	attempt, ok2 := want.Attempt.(string)
	if !ok1 || !ok2 {
		return ""
	}
	e, held := s.ctl.Gen.Get(threadID)
	if !held || e.Owner != genreg.OwnerGo || e.Gid == 0 || !s.nodeLessTurn(e.TurnID) {
		return ""
	}
	s.crons.mu.Lock()
	o, ok := s.crons.m[threadID]
	s.crons.mu.Unlock()
	if !ok || o.gid != e.Gid {
		return ""
	}
	if r, ok := o.runID.(string); !ok || r != run {
		return ""
	}
	if a, ok := o.attempt.(string); !ok || a != attempt {
		return ""
	}
	return e.TurnID
}
