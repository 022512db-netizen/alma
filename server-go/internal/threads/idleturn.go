package threads

// G7 (d) step 7, the idle driver (PLAN.md "(d) handoff"): a plain send that
// reaches Go's hub while Node never came up runs as a Node-less turn; so do
// a retry, an edit and a regenerate (G26, sendBranch). Go
// takes the send's claim (ClaimIdle, so a busy thread is never entered),
// writes its user row (entryClaim, as for a forwarded send), and hands the
// rest to the server's builder (IdleBuild, server/idledrive.go): analyses,
// prompt and tools built in Go, the turn_run composed in Go, run by the
// runner with no Node frame. Anything the builder cannot do falls back to
// Node with what was done so far (preClaim): the claim, the plugin gate's
// answer and the row Go wrote go on the forwarded envelope as they would
// have, so Node's prepare takes the row as its user_save answer.
//
// While the turn is prepared, its client's later frames wait (aq): the
// goroutine that owns a Go-opened client's frames is the one with
// attaching set (onLocalMessage, the idle drain, or attach).

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/yetone/alma/server-go/internal/genreg"
)

// IdleSend is a send Go entered while Node is idle: the frame and the user
// row Go's entry wrote for it.
type IdleSend struct {
	ThreadID string
	ClaimID  string
	Frame    []byte
	// RowID is the user row; TurnStartedAtMs the turn's clock Go stamped
	// at the entry (0: none).
	RowID           string
	TurnStartedAtMs int64
	// Guard runs the build's first write (isGenerating) unless a stop
	// came during the prepare (idleprep.go); false: stopped, the build
	// returns. nil: run it.
	Guard func(mark func()) bool
}

// IdleBuildFunc prepares a Node-less turn for an idle send. why != "": the
// send goes to Node (drop, if set, undoes what was prepared); else run
// starts the turn on the runner (it must not block) and turnID names it.
type IdleBuildFunc func(ctx context.Context, in IdleSend) (turnID string, run, drop func(), why string)

// idleBuildTimeout bounds the builder (the analyses' and the prompt's
// reads; a model call of their own has its own bound).
var idleBuildTimeout = 60 * time.Second

// preClaim is an idle send the builder gave back: forwarded as it was
// claimed and entered (attach, before the client's queued frames).
type preClaim struct {
	msg     []byte
	cl      claimRef
	plugins *bool
	row     *enteredRow
}

// idleSend starts the idle driver for a generate_response on a Go-opened
// client while Node is idle; false = not a send it takes (the caller hands
// the client to Node as before), and why says which check, a fixed phrase
// for the wake reason (G352).
func (s *Service) idleSend(st *clientState, id string, msg []byte) (taken bool, why string) {
	if s.IdleBuild == nil || s.ctl == nil || !s.local() || s.UserSave == nil {
		return false, "no idle driver"
	}
	if !genCreateInGo() || !EntryClaimEnabled() || !entryRowInGo() {
		return false, "kill switch"
	}
	threadID := idleSendThread(msg)
	if threadID == "" {
		return false, "not a thread send"
	}
	// The dedupe key needs an optimistic id; a send without one (an API
	// client's) is claimed as dispatch claims it, unkeyed.
	key, keyed := sendKeyOf(msg)
	if keyed && s.sends.seen(key) {
		return false, "sent before"
	}
	cid, ok := s.ClaimIdle(threadID)
	if !ok {
		return false, "thread busy"
	}
	cl := claimRef{ID: cid, Decision: genreg.DecisionTurn, ThreadID: threadID, Gid: s.reserveGen(threadID, cid)}
	if cl.Gid == 0 {
		s.ctl.Gen.Release(cid, "not sent")
		return false, "no generation"
	}
	if keyed {
		s.sends.take(key, cl.ID)
	}
	go s.idleTurn(st, id, msg, cl)
	return true, ""
}

// idleSendThread is the thread of a send the idle driver takes: a plain new
// message, an edit, a retry or a regenerate (sendBranch); "" for anything
// else.
func idleSendThread(msg []byte) string {
	var f clientFrame
	if json.Unmarshal(msg, &f) != nil || f.Type != "generate_response" || f.Data.ThreadID == "" {
		return ""
	}
	d := f.Data
	if sendBranch(d.UserMessage, d.RetryOfMessageID, d.ReplaceMessageID, d.Regenerate) == "" {
		return ""
	}
	return d.ThreadID
}

// idleTurn enters the claimed send and runs its Node-less turn, or hands
// it to Node; it owns the client's frames until it gives them on.
func (s *Service) idleTurn(st *clientState, id string, msg []byte, cl claimRef) {
	if s.ctl.Gen.Writing(cl.ThreadID) {
		if waited, done := s.ctl.Gen.WaitWrites(cl.ThreadID, writeWait); done {
			log.Printf("[genctl] send %s on thread %s: waited %v for a Go write", cl.ID, cl.ThreadID, waited.Round(time.Millisecond))
		}
	}
	msg = s.withModel(msg) // G330
	plugins := s.pluginGate(msg, cl)
	row, entryWhy := s.entryClaimWhy(msg, cl, plugins, true)
	if s.OnEntry != nil {
		s.OnEntry(cl.ThreadID, msg, row != nil)
	}
	toNode := func(why string) {
		log.Printf("[GoIdle] send %s on thread %s: Node prepares it (%s)", cl.ID, cl.ThreadID, why)
		fwd := row
		if fwd != nil && fwd.ID == "" {
			fwd = nil // a retry or a regenerate: no row for Node to take
		}
		st.amu.Lock()
		st.pre = &preClaim{msg: msg, cl: cl, plugins: plugins, row: fwd}
		st.amu.Unlock()
		back := s.givenBackWhy(why)
		if why == "entry" {
			back = entryWakeWhy(entryWhy) // G452
		}
		s.attach(st, id, "generate_response (given back: "+back+")")
	}
	if s.idleRun(msg, cl, row, toNode) {
		s.idleDrain(st, id)
	}
}

// givenBackWhy is why's fixed phrase for the wake reason (G352): the
// builder's own why can name a tool or a model, so it is its kind
// (IdleWhyKind, G365) or else "builder".
func (s *Service) givenBackWhy(why string) string {
	switch why {
	case "entry", "user row not broadcast", "no turn built", "registry":
		return why
	}
	if s.IdleWhyKind != nil {
		if k := s.IdleWhyKind(why); k != "" {
			return k
		}
	}
	return "builder"
}

// idleRun builds and starts the Node-less turn of a send Go entered (row)
// under the claim cl; false = it went to Node (toNode).
func (s *Service) idleRun(msg []byte, cl claimRef, row *enteredRow, toNode func(why string)) bool {
	switch {
	case row == nil:
		toNode("entry")
		return false
	case !row.Broadcast:
		toNode("user row not broadcast")
		return false
	}
	if row.HoldMs > 0 {
		time.Sleep(time.Duration(row.HoldMs) * time.Millisecond) // contract tests' hold, where Node's prepare sleeps it
	}
	ctx, cancel := context.WithTimeout(context.Background(), idleBuildTimeout)
	prep, endPrep := s.beginPrep(cl.ThreadID, cl.ID, cancel)
	turnID, run, drop, why := s.IdleBuild(ctx, IdleSend{ThreadID: cl.ThreadID, ClaimID: cl.ID, Frame: msg, RowID: row.ID, TurnStartedAtMs: row.TurnStartedAtMs, Guard: prep.guard})
	cancel()
	if prep.wasStopped() {
		// A stop came while it was prepared (idleprep.go): what was built
		// goes, the claim ends, no turn starts; the user row stays.
		endPrep()
		if drop != nil {
			drop()
		}
		s.sends.claimEnded(cl.ID, "stopped")
		s.ctl.Gen.Release(cl.ID, "stopped during prepare")
		log.Printf("[GoIdle] send %s on thread %s: stopped during prepare; no turn started (%s)", cl.ID, cl.ThreadID, row.label())
		if row.TimeClues {
			go s.idleTimeClues(cl.ThreadID, row.ID)
		}
		return true
	}
	endPrep()
	if why == "" && (turnID == "" || run == nil) {
		why = "no turn built"
	}
	if why != "" {
		if drop != nil {
			drop()
		}
		toNode(why)
		return false
	}
	// Node's prepare: activeGenerations.set (the generation Go reserved),
	// then turn_run hands it to the Go turn, then claim_end.
	s.ctl.Gen.Create(cl.ThreadID, cl.Gid)
	if !s.ctl.Gen.GoOwnGen(cl.ThreadID, turnID, cl.Gid) {
		if drop != nil {
			drop()
		}
		s.ctl.Gen.NodeDelete(cl.ThreadID)
		toNode("registry")
		return false
	}
	// Node holds no side of it: a Node woken mid-turn (a tool, another
	// client) syncs its own generations without wiping this one.
	s.ctl.Gen.MarkLocal(cl.ThreadID, turnID)
	s.setCronOwner(cl.ThreadID, cl.Gid, msg)
	run()
	s.sends.claimEnded(cl.ID, "turn")
	s.ctl.Gen.Release(cl.ID, "turn")
	log.Printf("[GoIdle] send %s on thread %s: Node-less turn %s (%s)", cl.ID, cl.ThreadID, turnID, row.label())
	if row.TimeClues {
		go s.idleTimeClues(cl.ThreadID, row.ID)
	}
	return true
}

// idleTimeClues is the user row's time-clue reading of a Node-less turn:
// Node's withGoClues(indexMessageTimeClues), whose dialog learns of the
// clues when they land.
func (s *Service) idleTimeClues(threadID, messageID string) {
	ctx, cancel := context.WithTimeout(context.Background(), timeCluesTimeout)
	res, node := s.ReadTimeClues(ctx, messageID)
	cancel()
	if node || res == nil {
		log.Printf("[GoIdle] thread %s: time clues of row %s not read in Go", threadID, messageID)
		return
	}
	if n, _ := res.Val("count").(float64); n > 0 {
		bctx, bcancel := context.WithTimeout(context.Background(), controlTimeout)
		defer bcancel()
		if err := s.Broadcast(bctx, "time_clues_changed", map[string]any{"threadId": threadID}, nil); err != nil {
			log.Printf("[GoIdle] thread %s: time_clues_changed: %v", threadID, err)
		}
	}
}

// idleDrain handles the frames the client sent while its send was
// prepared, as onLocalMessage would have, until one hands the client on.
func (s *Service) idleDrain(st *clientState, id string) {
	for {
		st.amu.Lock()
		if len(st.aq) == 0 {
			st.attaching = false
			st.amu.Unlock()
			return
		}
		msg := st.aq[0]
		st.aq = st.aq[1:]
		st.amu.Unlock()
		if s.onLocalFrame(st, id, msg) {
			return
		}
	}
}
