package herdr

// Who uses which pane (index.ts lastUsed, typedAt, terminalViews, viewers,
// closing, with used, typed, viewingTerminal, atTerminal, viewing), and
// what the hub listener does with each snapshot about it (noteUse).

import (
	"sync"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TypedQuitMS is TYPED_QUIT_MS: an agent quit this soon after the person
// typed into its pane was quit by them.
const TypedQuitMS = 60_000

// PaneUse is the service's record of panes in use.
type PaneUse struct {
	// Now is Date.now (nil: the clock).
	Now func() float64
	// Archive is the archived chats (forgetSessions); PruneSleep and
	// PruneWritten drop what is kept of panes the snapshot no longer has
	// (pruneSleep, writtenAt); ArchiveChanged is archiveChanged. Each may be
	// nil.
	Archive        *HerdrArchive
	PruneSleep     func(ids map[string]bool)
	PruneWritten   func(ids map[string]bool)
	ArchiveChanged func()

	mu       sync.Mutex
	lastUsed map[string]float64
	typedAt  map[string]float64
	// keyedAt is typedAt without the terminal views that closed.
	keyedAt       map[string]float64
	terminalViews map[string]int
	viewers       map[string]int
	closing       map[string]bool
	// agentSeen is agentSeen: the agent and session each pane ran at the
	// last snapshot (agentSeenReady once a snapshot had panes).
	agentSeen      map[string]string
	agentSeenReady bool
}

func (u *PaneUse) now() float64 {
	if u.Now != nil {
		return u.Now()
	}
	return sleepNowMS()
}

func (u *PaneUse) init() {
	if u.lastUsed == nil {
		u.lastUsed, u.typedAt, u.keyedAt = map[string]float64{}, map[string]float64{}, map[string]float64{}
		u.terminalViews, u.viewers = map[string]int{}, map[string]int{}
		u.closing = map[string]bool{}
		u.agentSeen = map[string]string{}
	}
}

// Used is used: someone used the chat in a pane (typed into it, answered
// it, opened it).
func (u *PaneUse) Used(paneID any) {
	if id, ok := paneID.(string); ok && id != "" {
		u.SetLastUsed(id, u.now())
	}
}

// SetLastUsed is lastUsed.set.
func (u *PaneUse) SetLastUsed(paneID string, at float64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.init()
	u.lastUsed[paneID] = at
}

// LastUsed is lastUsed.get (0 for none).
func (u *PaneUse) LastUsed(paneID string) float64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.lastUsed[paneID]
}

// ForgetUse is lastUsed.delete.
func (u *PaneUse) ForgetUse(paneID string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.lastUsed, paneID)
}

// Typed is typed: someone typed into a pane, so what they quit there next
// is theirs (AtTerminal).
func (u *PaneUse) Typed(paneID any) {
	if id, ok := paneID.(string); ok && id != "" {
		now := u.now()
		u.mu.Lock()
		u.init()
		u.typedAt[id], u.keyedAt[id] = now, now
		u.mu.Unlock()
	}
}

// TypedInto is whether the person typed into a pane in the last TypedQuitMS:
// what quit there then is theirs. An open terminal view alone says nothing
// about that: a restart of the computer or of Herdr Core ends the agent
// under it, and the view closes with it.
func (u *PaneUse) TypedInto(paneID string, now float64) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	at, ok := u.keyedAt[paneID]
	return ok && now-at <= TypedQuitMS
}

// release is the closer viewingTerminal and viewing hand back: once only.
func (u *PaneUse) release(views map[string]int, paneID string, before func()) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			before()
			u.mu.Lock()
			defer u.mu.Unlock()
			n, ok := views[paneID]
			if !ok {
				n = 1
			}
			if n-1 > 0 {
				views[paneID] = n - 1
			} else {
				delete(views, paneID)
			}
		})
	}
}

// ViewingTerminal is viewingTerminal: a desktop's terminal view opened on
// a pane; call what it returns when it closes.
func (u *PaneUse) ViewingTerminal(paneID string) func() {
	u.mu.Lock()
	u.init()
	u.terminalViews[paneID]++
	views := u.terminalViews
	u.mu.Unlock()
	// A quit typed just before the view closed still counts (typedAt).
	return u.release(views, paneID, func() {
		now := u.now()
		u.mu.Lock()
		u.typedAt[paneID] = now
		u.mu.Unlock()
	})
}

// AtTerminal is atTerminal: the person is at a pane's terminal (its view
// is open on a desktop, or they typed into it in the last TypedQuitMS).
func (u *PaneUse) AtTerminal(paneID string, now float64) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.terminalViews[paneID] > 0 {
		return true
	}
	at, ok := u.typedAt[paneID]
	return ok && now-at <= TypedQuitMS
}

// Viewing is viewing: a chat or screen stream opened on a pane; call what
// it returns when it closes.
func (u *PaneUse) Viewing(paneID string) func() {
	u.Used(paneID)
	u.mu.Lock()
	u.init()
	u.viewers[paneID]++
	views := u.viewers
	u.mu.Unlock()
	return u.release(views, paneID, func() { u.Used(paneID) })
}

// Viewed is viewers.has.
func (u *PaneUse) Viewed(paneID string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.viewers[paneID] > 0
}

// SetClosing is closing.add (on) and closing.delete.
func (u *PaneUse) SetClosing(paneID string, on bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.init()
	if on {
		u.closing[paneID] = true
	} else {
		delete(u.closing, paneID)
	}
}

// Closing is closing.has.
func (u *PaneUse) Closing(paneID string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.closing[paneID]
}

// NoteUse is noteUse: a snapshot's working, blocked, focused and viewed
// panes are in use now; what is kept of panes it no longer has goes; an
// archived chat whose session is open again leaves the archive.
func (u *PaneUse) NoteUse(snapshot any) {
	panes := asAnyList(ccGet(snapshot, "panes"))
	now := u.now()
	ids := map[string]bool{}
	open := []OpenSession{}
	u.mu.Lock()
	u.init()
	for _, pv := range panes {
		p := objOf(pv)
		if p == nil {
			continue
		}
		id, _ := p.Val("pane_id").(string)
		ids[id] = true
		status := p.Val("agent_status")
		if status == "working" || status == "blocked" || jsonx.Truthy(p.Val("focused")) || u.viewers[id] > 0 {
			u.lastUsed[id] = now
		}
		// An agent started or resumed by hand (in Herdr, where no pane is
		// ever focused for Alma) is in use now, whatever its session
		// file's age: it isn't put back to sleep before a word is typed.
		ran := ""
		if a, ok := p.Val("agent").(string); ok && a != "" {
			v, _ := routeField(p, "agent_session", "value").(string)
			ran = a + "\n" + v
		}
		if ran != "" && u.agentSeenReady && u.agentSeen[id] != ran {
			u.lastUsed[id] = now
		}
		if ran != "" {
			u.agentSeen[id] = ran
		} else {
			delete(u.agentSeen, id)
		}
		session := routeField(p, "agent_session", "value")
		if agent := ResumableAgentOf(p); agent != "" && jsonx.Truthy(session) && !u.closing[id] {
			open = append(open, OpenSession{Agent: agent, Session: jsonx.ToString(session)})
		}
	}
	for id := range u.lastUsed {
		if !ids[id] {
			delete(u.lastUsed, id)
		}
	}
	if len(panes) > 0 {
		for id := range u.agentSeen {
			if !ids[id] {
				delete(u.agentSeen, id)
			}
		}
		u.agentSeenReady = true
	}
	for id, at := range u.typedAt {
		if !ids[id] || now-at > TypedQuitMS {
			delete(u.typedAt, id)
		}
	}
	for id, at := range u.keyedAt {
		if now-at > TypedQuitMS {
			delete(u.keyedAt, id)
		}
	}
	u.mu.Unlock()
	if len(panes) > 0 && u.PruneSleep != nil {
		u.PruneSleep(ids)
	}
	if u.PruneWritten != nil {
		u.PruneWritten(ids)
	}
	if u.Archive != nil && u.Archive.ForgetSessions(open) && u.ArchiveChanged != nil {
		u.ArchiveChanged()
	}
}
