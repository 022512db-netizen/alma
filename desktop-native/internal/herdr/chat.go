package herdr

// Port of origin src/lib/herdr/chatStore.ts: one agent pane's conversation —
// a page of history, older pages on demand, and live items from
// /ws/herdr/chat. Goroutines replace the async loop; OnChange is called
// (from any goroutine) after every state change, and State returns an
// immutable snapshot: a new items slice is built on every change, never
// written in place, so the UI can hold one across frames.

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// ChatPhase: loading | ready | unavailable (Code) | failed (Message).
type ChatPhase struct {
	Kind    string
	Code    string
	Message string
	// Miss: with no_agent_session, what the Mac tried (a Codex pane's
	// error.detail), so the empty chat can say why; nil when it didn't say.
	Miss *SessionMiss
}

// SessionMiss is the server's CodexSessionMiss: the pane's folder, the
// session folders looked in, and a session in that folder the pane could
// have started with the other panes that could have started it as well.
type SessionMiss struct {
	Cwd      string
	Searched []string
	Thread   string
	Rivals   []string
}

func sessionMiss(v any) *SessionMiss {
	d := chatJmap(v)
	cwd, ok := d["cwd"].(string)
	if !ok {
		return nil
	}
	strs := func(v any) []string {
		var out []string
		list, _ := v.([]any)
		for _, x := range list {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	thread, _ := d["thread"].(string)
	return &SessionMiss{Cwd: cwd, Searched: strs(d["searched"]), Thread: thread, Rivals: strs(d["rivals"])}
}

// ChatState is the TS ChatState.
type ChatState struct {
	Items        []ChatItem
	Phase        ChatPhase
	LoadingOlder bool
	HasOlder     bool
	// AppendCount is bumped when new items arrive at the bottom.
	AppendCount int
	Queued      []QueuedMessage
	Settings    *AgentSettings
	Home        string
	// Generation is bumped when the history starts over (another session):
	// the view drops its anchors rather than replay.
	Generation int
	// Sending: messages sent from here that neither the transcript nor
	// the queue shows yet, as user items, oldest first. A new chat's
	// first message shows at once, though the agent has written no
	// transcript (chat_sending.go).
	Sending []ChatItem
}

// ChatStore follows one pane's conversation.
type ChatStore struct {
	Backend *ChatBackend
	PaneID  string
	// OnChange is called after every change, from any goroutine.
	OnChange func()
	// OnStepSummary is called when /ws/herdr/chat pushes a generated step-group
	// summary, from the stream goroutine.
	OnStepSummary func(segmentKey string, summaries map[string]any)

	mu          sync.Mutex
	state       ChatState
	index       map[string]int
	startIndex  int
	end         int
	mustReplace bool
	// n4 (4aafa602): the session the items on screen are from, as the
	// computer said.
	sessionID  string
	generation int
	nudges     int
	cancel     context.CancelFunc
	// missSince: when the computer began saying, of a chat with messages
	// on screen, that it has none (chatMissGrace).
	missSince time.Time
}

// NewChatStore makes a store; Start begins following.
func NewChatStore(b *ChatBackend, paneID string) *ChatStore {
	return &ChatStore{Backend: b, PaneID: paneID, state: ChatState{Phase: ChatPhase{Kind: "loading"}}, index: map[string]int{}, mustReplace: true}
}

// State is the current state.
func (s *ChatStore) State() ChatState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// set applies patch under the lock, then notifies.
func (s *ChatStore) set(patch func(st *ChatState)) {
	s.mu.Lock()
	patch(&s.state)
	s.state.HasOlder = s.startIndex > 0
	s.state.Generation = s.generation
	fn := s.OnChange
	s.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// Start begins following; a second Start is a no-op.
func (s *ChatStore) Start() {
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.mu.Unlock()
	go s.run(ctx)
}

// Stop ends following.
func (s *ChatStore) Stop() {
	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.mu.Unlock()
}

// Nudge: something about the pane changed that may mean a transcript now exists.
func (s *ChatStore) Nudge() {
	s.mu.Lock()
	s.nudges++
	s.mu.Unlock()
}

func chatSleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func (s *ChatStore) run(ctx context.Context) {
	for ctx.Err() == nil {
		s.loadLatest(ctx)
		if ctx.Err() != nil {
			return
		}
		phase := s.State().Phase.Kind
		if phase == "unavailable" {
			s.waitForNudge(ctx)
			continue
		}
		if phase != "ready" {
			chatSleep(ctx, 2*time.Second)
			continue
		}
		if s.follow(ctx) {
			s.mu.Lock()
			s.mustReplace = true
			s.mu.Unlock()
		} else {
			chatSleep(ctx, time.Second)
		}
	}
}

func (s *ChatStore) waitForNudge(ctx context.Context) {
	s.mu.Lock()
	seen := s.nudges
	s.mu.Unlock()
	changed := func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.nudges != seen }
	for i := 0; i < 30 && !changed() && ctx.Err() == nil; i++ {
		chatSleep(ctx, 500*time.Millisecond)
	}
	if changed() {
		chatSleep(ctx, 400*time.Millisecond)
	}
}

// chatMissGrace is how long the computer may say a chat with messages
// on screen has no conversation before they go. The pane's herdr read can
// fail for a moment (the merged snapshot lost a backend's panes for a
// poll), and its agent's session can be unknown for a moment while herdr
// looks again; the chat emptied out each time, put up "This pane's agent
// doesn't share a transcript" and stayed so until the next look, up to
// 15 seconds later. An agent that quit for real still clears it, a little
// later.
const chatMissGrace = 10 * time.Second

// chatKeepsThrough: whether a chat with messages keeps them through the
// error code its latest read got, given when such errors began (since,
// set here at the first). A reading error and a pane the computer can't
// find say nothing about the session, so they never empty it: a pane
// closed for good takes its chat away with it.
func chatKeepsThrough(code string, since *time.Time, now time.Time) bool {
	switch code {
	case "read_failed", "pane_not_found":
		return true
	}
	if since.IsZero() {
		*since = now
	}
	return now.Sub(*since) < chatMissGrace
}

func (s *ChatStore) chatPath(before int) string {
	q := url.Values{"pane": {s.PaneID}, "limit": {"60"}}
	if before >= 0 {
		q.Set("before", strconv.Itoa(before))
	}
	return "/api/herdr/chat?" + q.Encode()
}

func (s *ChatStore) loadLatest(ctx context.Context) {
	s.loadLatestPage(ctx, true)
}

func (s *ChatStore) loadLatestPage(ctx context.Context, allowSince bool) {
	path, resume := s.n2LatestPathFor(allowSince)
	r, err := s.Backend.Get(ctx, path)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		s.mu.Lock()
		s.missSince = time.Time{}
		s.mu.Unlock()
		s.set(func(st *ChatState) {
			if len(st.Items) == 0 {
				st.Phase = ChatPhase{Kind: "failed", Message: err.Error()}
			}
		})
		return
	}
	j := chatJmap(r.JSON)
	if code, ok := chatJmap(j["error"])["code"].(string); ok {
		// A chat with messages on screen keeps them through a miss that
		// may be a moment's (chatKeepsThrough): emptied at once, the
		// whole conversation vanished for a herdr read that timed out.
		s.mu.Lock()
		keep := len(s.state.Items) > 0 && chatKeepsThrough(code, &s.missSince, time.Now())
		s.mu.Unlock()
		if keep {
			return
		}
		// n4 (4aafa602): the pane has no conversation to show now (its
		// agent quit, or a new one hasn't written its first line), so the
		// old session's messages go; a reading error is the same session.
		s.set(func(st *ChatState) {
			st.Phase = ChatPhase{Kind: "unavailable", Code: code, Miss: sessionMiss(chatJmap(j["error"])["detail"])}
			if code == "read_failed" {
				return
			}
			st.Settings = nil
			s.mustReplace, s.sessionID = true, ""
			s.generation++
			s.startIndex, s.end = 0, 0
			st.Items, st.Queued = s.indexed(nil), nil
		})
		return
	}
	page := ParseChatPage(j["page"])
	if page == nil {
		s.set(func(st *ChatState) {
			if len(st.Items) == 0 {
				st.Phase = ChatPhase{Kind: "failed", Message: fmt.Sprintf("The computer answered with HTTP %d.", r.Status)}
			}
		})
		return
	}
	home, _ := j["home"].(string)
	queued := ParseQueued(j["queued"])
	settings := ParseAgentSettings(j["settings"])
	session, _ := j["session_id"].(string)
	refetch := false
	s.mu.Lock()
	sessionChanged := session != "" && s.sessionID != "" && session != s.sessionID
	if resume && (s.mustReplace || sessionChanged || (s.end > 0 && page.Start > s.end && len(page.Items) == 0)) {
		if sessionChanged {
			s.sessionID = session
		}
		s.mustReplace = true
		refetch = true
	}
	s.mu.Unlock()
	if refetch {
		s.loadLatestPage(ctx, false)
		return
	}
	s.set(func(st *ChatState) {
		s.missSince = time.Time{}
		// n4 (4aafa602): another session than the one on screen, though no
		// stream said so (the link dropped while the pane moved on): merged,
		// the new session's page sat below the old one's whole talk.
		if session != "" && s.sessionID != "" && session != s.sessionID {
			s.mustReplace = true
		}
		if session != "" {
			s.sessionID = session
		}
		// ux57: a store taken up again after a while away, the latest page
		// past the end it has: merged, the chat would skip what came
		// between.
		if s.mustReplace || len(st.Items) == 0 || page.Start > s.end {
			// Another session is another file: following it from the old
			// file's offset replayed its history at the bottom of the chat.
			st.Items = s.indexed(page.Items)
			s.saidLocked(st)
			s.startIndex = page.Start
			s.end = page.End
			s.generation++
			s.mustReplace = false
		} else {
			before := len(st.Items)
			arrived := s.newUserTexts(page.Items)
			st.Items = s.upserted(st.Items, page.Items)
			s.arrivedLocked(st, arrived)
			if len(st.Items) != before {
				st.AppendCount++
			}
			s.end = max(s.end, page.End)
		}
		s.arrivedLocked(st, newQueuedTexts(st.Queued, queued))
		st.Queued = queued
		st.Settings = settings
		st.Home = home
		st.Phase = ChatPhase{Kind: "ready"}
	})
}

// follow follows the transcript until the socket closes; true when the
// pane moved to another session.
func (s *ChatStore) follow(ctx context.Context) bool {
	s.mu.Lock()
	q := url.Values{"pane": {s.PaneID}, "from": {strconv.Itoa(s.end)}}
	s.mu.Unlock()
	conn, _, err := websocket.Dial(ctx, s.Backend.WSURL("/ws/herdr/chat?"+q.Encode()), nil)
	if err != nil {
		return false
	}
	conn.SetReadLimit(64 << 20)
	defer conn.CloseNow()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return false
		}
		jv, err := ChatDecodeJSON(data)
		j, _ := jv.(map[string]any)
		if err != nil || j == nil {
			continue
		}
		switch j["type"] {
		case "tick":
			s.mu.Lock()
			s.missSince = time.Time{}
			s.mu.Unlock()
		case "items":
			list, _ := j["items"].([]any)
			var fresh []ChatItem
			for _, x := range list {
				if it, ok := ParseChatItem(x); ok {
					fresh = append(fresh, it)
				}
			}
			end, hasEnd := chatJnum(j["end"])
			s.set(func(st *ChatState) {
				s.missSince = time.Time{}
				if hasEnd {
					s.end = int(end)
				}
				if len(fresh) > 0 {
					arrived := s.newUserTexts(fresh)
					st.Items = s.upserted(st.Items, fresh)
					s.arrivedLocked(st, arrived)
					st.AppendCount++
				}
			})
		case "queued":
			q := ParseQueued(j["queued"])
			s.set(func(st *ChatState) {
				s.missSince = time.Time{}
				s.arrivedLocked(st, newQueuedTexts(st.Queued, q))
				st.Queued = q
			})
		case "settings":
			st2 := ParseAgentSettings(j["settings"])
			s.set(func(st *ChatState) {
				s.missSince = time.Time{}
				st.Settings = st2
			})
		case "step_summary":
			key, _ := j["segment_key"].(string)
			sums, _ := j["summaries"].(map[string]any)
			if key != "" && len(sums) > 0 && s.OnStepSummary != nil {
				s.OnStepSummary(key, sums)
			}
		case "session_changed":
			conn.Close(websocket.StatusNormalClosure, "")
			return true
		}
	}
}

// LoadOlder loads the page before the oldest item, in the background.
func (s *ChatStore) LoadOlder() {
	s.mu.Lock()
	if s.startIndex <= 0 || s.state.LoadingOlder {
		s.mu.Unlock()
		return
	}
	start, gen := s.startIndex, s.generation
	s.mu.Unlock()
	s.set(func(st *ChatState) { st.LoadingOlder = true })
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		r, err := s.Backend.Get(ctx, s.chatPath(start))
		var page *ChatPage
		if err == nil {
			page = ParseChatPage(chatJmap(r.JSON)["page"])
		}
		s.set(func(st *ChatState) {
			st.LoadingOlder = false
			// The pane moved to another session meanwhile: this page is the old one's.
			if page == nil || gen != s.generation {
				return
			}
			fresh := make([]ChatItem, 0, len(page.Items)+len(st.Items))
			for _, it := range page.Items {
				if _, ok := s.index[it.ID]; !ok {
					fresh = append(fresh, it)
				}
			}
			s.startIndex = page.Start
			st.Items = s.indexed(append(fresh, st.Items...))
		})
	}()
}

func (s *ChatStore) indexed(list []ChatItem) []ChatItem {
	s.index = make(map[string]int, len(list))
	for i, it := range list {
		s.index[it.ID] = i
	}
	return list
}

// upserted is current with fresh put in. States handed out share current,
// so an item already there is replaced in a copy; items that are all new
// are appended in place, past the end any earlier state reads, as copying
// a long session for each live item made every item cost the whole
// session.
func (s *ChatStore) upserted(current, fresh []ChatItem) []ChatItem {
	replaces := false
	for _, it := range fresh {
		if _, ok := s.index[it.ID]; ok {
			replaces = true
			break
		}
	}
	if !replaces {
		for _, it := range fresh {
			if _, ok := s.index[it.ID]; ok { // twice in fresh
				current[s.index[it.ID]] = it
				continue
			}
			s.index[it.ID] = len(current)
			current = append(current, it)
		}
		return current
	}
	items := make([]ChatItem, len(current), len(current)+len(fresh))
	copy(items, current)
	for _, it := range fresh {
		if i, ok := s.index[it.ID]; ok {
			items[i] = it
		} else {
			s.index[it.ID] = len(items)
			items = append(items, it)
		}
	}
	return items
}
