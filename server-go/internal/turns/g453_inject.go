// G453: `alma send photo` inside a Node-less turn splices the photo into
// the message the turn is streaming, as Node's
// tryInjectImageIntoInflightMessage does for its own turns; it used to wake
// Node ("proxy POST /api/threads/:id/send-photo"), whose inflight map knows
// no Go turn, so the photo landed as a separate message.
package turns

import "encoding/json"

// NodeLessTurn is the message storage id of threadID's Node-less turn while
// it streams; ok=false: no turn of the thread, Node's, or one already in
// its finalize.
func (r *Runner) NodeLessTurn(threadID string) (storageID string, ok bool) {
	t := r.nodeLessTurnOf(threadID)
	if t == nil {
		return "", false
	}
	return t.storageID, true
}

func (r *Runner) nodeLessTurnOf(threadID string) *turn {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range r.turns {
		if !t.nodeLess() || t.p.ThreadID != threadID {
			continue
		}
		t.mu.Lock()
		streaming := !t.aborted && !t.stopClaimed && t.finWin == nil
		t.mu.Unlock()
		if streaming {
			return t
		}
	}
	return nil
}

// InjectParts queues raw ([{afterToolCallId, part}], Node's
// pendingMessagePartInjections entries) for the Node-less turn writing
// storageID: the next streaming row merges them in (mergeInjectedParts).
// false: that turn is gone or past its stream.
func (r *Runner) InjectParts(threadID, storageID string, raw json.RawMessage) bool {
	add := decodeInjected(raw)
	if len(add) == 0 {
		return false
	}
	t := r.nodeLessTurnOf(threadID)
	if t == nil || t.storageID != storageID {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.aborted || t.stopClaimed || t.finWin != nil {
		return false
	}
	t.injected = append(append([]injectedPart(nil), t.injected...), add...)
	return true
}
