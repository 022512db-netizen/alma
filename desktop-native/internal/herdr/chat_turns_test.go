package herdr

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Turns reads the session's list of messages sent, leaving out those taken
// in mid-turn; an error or an older computer (404) is a list it can't give.
func TestChatTurns(t *testing.T) {
	answer := ""
	status := 200
	var asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write([]byte(answer))
	}))
	defer srv.Close()
	s := NewChatStore(NewChatBackend("local", srv.URL), "p 1")

	answer = `{"session_id":"s1","turns":[{"id":"u1","text":"one"},{"id":"q","text":"later","queued":true},{"id":"u2","text":"two"},{"text":"no id"}]}`
	turns, ok := s.Turns(context.Background())
	if !ok || len(turns) != 2 || turns[0] != (ChatTurn{"u1", "one"}) || turns[1] != (ChatTurn{"u2", "two"}) {
		t.Fatalf("turns %+v ok %v", turns, ok)
	}
	if asked != "/api/herdr/chat/turns?pane=p+1" {
		t.Fatalf("asked %q", asked)
	}
	answer = `{"session_id":"s1","turns":[]}`
	if turns, ok := s.Turns(context.Background()); !ok || len(turns) != 0 {
		t.Fatalf("empty list: %+v %v", turns, ok)
	}
	for _, c := range []struct {
		status int
		body   string
	}{
		{200, `{"error":{"code":"no_agent_session","message":"no chat transcript for this pane"}}`},
		{404, `{"error":"Route not found"}`},
		{404, `404 page not found`},
		{200, `{"session_id":"s1"}`},
		{500, `oops`},
	} {
		status, answer = c.status, c.body
		if turns, ok := s.Turns(context.Background()); ok || turns != nil {
			t.Fatalf("%d %s: turns %+v ok %v; want none", c.status, c.body, turns, ok)
		}
	}
}
