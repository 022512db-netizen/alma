package herdr

import (
	"context"
	"reflect"
	"testing"
)

// A Codex pane the Mac can't match to a session says what it tried, and
// the chat keeps it for the empty state to show.
func TestChatSessionMiss(t *testing.T) {
	s, set := sendingMac(t)
	ctx := context.Background()
	s.loadLatest(ctx)
	if ph := s.State().Phase; ph.Code != "no_agent_session" || ph.Miss != nil {
		t.Fatalf("no detail: %+v", ph)
	}
	set(`{"error":{"code":"no_agent_session","message":"no chat transcript for this pane","detail":{"cwd":"/alma","since":1,"searched":["/h/.codex/sessions"],"thread":"01a21678-aaaa","thread_started":2,"rivals":["w2:p6Y"]}}}`)
	s.loadLatest(ctx)
	want := &SessionMiss{Cwd: "/alma", Searched: []string{"/h/.codex/sessions"}, Thread: "01a21678-aaaa", Rivals: []string{"w2:p6Y"}}
	if ph := s.State().Phase; ph.Kind != "unavailable" || !reflect.DeepEqual(ph.Miss, want) {
		t.Fatalf("phase %+v miss %+v", ph, ph.Miss)
	}
	set(`{"error":{"code":"no_agent_session","detail":{"searched":[]}}}`)
	s.loadLatest(ctx)
	if ph := s.State().Phase; ph.Miss != nil {
		t.Fatalf("a detail with no folder: %+v", ph.Miss)
	}
}
