package herdr

import (
	"net/url"
	"strconv"
)

// n2LatestPath is loadLatest's request (origin 701aedf3, the iOS
// AgentChatModel): holding the chat up to `end`, ask for everything after it
// (since=). A Mac that knows `since` answers with all that came meanwhile, so
// a link that was down for more than a page skips nothing; an older server,
// or an offset from another file, answers with the latest page as before.
// The desktop renderer still asks for the latest page only; this is the
// strictly-better phone behaviour, harmless against either server.
func (s *ChatStore) n2LatestPath() string {
	path, _ := s.n2LatestPathFor(true)
	return path
}

func (s *ChatStore) n2LatestPathFor(allowSince bool) (string, bool) {
	s.mu.Lock()
	resume := allowSince && !s.mustReplace && len(s.state.Items) > 0 && s.end > 0
	end := s.end
	s.mu.Unlock()
	if !resume {
		return s.chatPath(-1), false
	}
	q := url.Values{"pane": {s.PaneID}, "limit": {"60"}, "since": {strconv.Itoa(end)}}
	return "/api/herdr/chat?" + q.Encode(), true
}
