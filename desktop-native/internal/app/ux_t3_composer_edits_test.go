package app

import (
	"strings"
	"testing"
)

// A sent message's @-references come back as chips when Up recalls it: the
// history keeps their link form, since the send forgets the draft's table
// (after T3Code #31314).
func TestHistoryKeepsReferences(t *testing.T) {
	a, _ := liveApp()
	a.defaultModel = "p:m"
	id := a.current
	if a.cmp.refs == nil {
		a.cmp.refs = &cmpRefState{}
	}
	if a.cmp.refs.toks == nil {
		a.cmp.refs.toks = map[string][]cmpRefToken{}
	}
	a.cmp.refs.toks[id] = []cmpRefToken{{label: "Plan", uri: "alma://thread/t9", kind: "thread"}}
	text := "see @Plan please"
	hist := a.cmpRefMaterialize(id, text)
	if !strings.Contains(hist, "](alma://thread/t9)") {
		t.Fatalf("materialized %q, want the reference's link", hist)
	}
	a.cmpRefSent(id)
	segs := cmpRefSegments(hist, a.cmp.refs.toks[id], nil)
	if len(segs) != 1 || !segs[0].inline || segs[0].tok.uri != "alma://thread/t9" {
		t.Fatalf("recalled %q segments = %+v, want one inline chip", hist, segs)
	}
}

// Editing a queued message into "/side …" takes it out of the queue rather
// than sending "/side …" to the thread (after T3Code #37228).
func TestQueuedEditToSideLeavesQueue(t *testing.T) {
	a, _ := liveApp()
	id := a.current
	a.cmpInit() // or the side chat's composer does, over the queue set here
	a.cmp.queue[id] = []*cmpQueued{{id: "q1", content: "first"}, {id: "q2", content: "second"}}
	a.cmp.editID = "q1"
	a.cmpCommitEdit(id, "q1", "/side what is this?")
	q := a.cmp.queue[id]
	if len(q) != 1 || q[0].id != "q2" {
		t.Fatalf("queue = %+v, want only q2", q)
	}
	if a.cmp.editID != "" {
		t.Fatalf("still editing %q", a.cmp.editID)
	}
	a.cmpCommitEdit(id, "q2", "  plain edit ")
	if a.cmp.queue[id][0].content != "plain edit" {
		t.Fatalf("plain edit = %q", a.cmp.queue[id][0].content)
	}
}
