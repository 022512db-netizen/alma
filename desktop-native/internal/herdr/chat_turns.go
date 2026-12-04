package herdr

import (
	"context"
	"net/url"
)

// ChatTurn is one message sent in a pane's session, as GET
// /api/herdr/chat/turns lists it: the id its chat item has, and its text
// (clipped by the computer to 400 characters).
type ChatTurn struct {
	ID   string
	Text string
}

// Turns asks the computer for every message sent in the pane's session,
// oldest first, while the chat holds only the pages read so far (the
// rail of messages lists them all, hdc_timeline.go). Messages taken in
// mid-turn (queued) are left out: they open no turn of their own here.
// ok is false when it cannot say: no session, a read that failed, or a
// computer older than the route (404).
func (s *ChatStore) Turns(ctx context.Context) (turns []ChatTurn, ok bool) {
	r, err := s.Backend.Get(ctx, "/api/herdr/chat/turns?"+url.Values{"pane": {s.PaneID}}.Encode())
	if err != nil || !r.OK {
		return nil, false
	}
	j := chatJmap(r.JSON)
	if j == nil || j["error"] != nil {
		return nil, false
	}
	list, isList := j["turns"].([]any)
	if !isList {
		return nil, false
	}
	turns = make([]ChatTurn, 0, len(list))
	for _, x := range list {
		m := chatJmap(x)
		id, _ := m["id"].(string)
		if id == "" || m["queued"] == true {
			continue
		}
		text, _ := m["text"].(string)
		turns = append(turns, ChatTurn{ID: id, Text: text})
	}
	return turns, true
}
