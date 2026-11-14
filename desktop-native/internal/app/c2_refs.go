package app

import (
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// c2State is worker c2's per-App state (references, team, quick chat,
// prompt apps): one per window's App, as the other areas keep theirs.
type c2State struct {
	// Time clues: SWR's per-key cache, so a range switch shows its own
	// rows (or the spinner), never the previous range's.
	cluesData    map[string]*api.PjClueResult
	cluesErr     map[string]bool
	cluesDataKey string
	cluesFocused bool

	// Date page: a pending 100ms coalesced refetch.
	datePending bool

	// Team: the search box's FocusBind field; Esc sets 0 to blur it.
	teamFocus int
	// teamJump is the message a jump is waiting to centre.
	teamJump string

	// paErrors counts runner load failures shown (tests read it).
	paErrors int
}

var (
	c2StatesMu sync.Mutex
	c2States   = map[*App]*c2State{}
)

func (a *App) c2() *c2State {
	c2StatesMu.Lock()
	defer c2StatesMu.Unlock()
	s := c2States[a]
	if s == nil {
		s = &c2State{cluesData: map[string]*api.PjClueResult{}, cluesErr: map[string]bool{}}
		c2States[a] = s
	}
	return s
}

// c2Dim is disabled:opacity-50.
func c2Dim(disabled bool) float32 {
	if disabled {
		return 0.5
	}
	return 1
}

// ---- time clues ----

// c2CluesSwap runs as pjCluesLoad starts a request for key: the data
// shown becomes the key's own (cached or none), as useSWR without
// keepPreviousData; a refetch of the same key keeps what is shown.
func (a *App) c2CluesSwap(st *pjCluesState, key string) {
	s := a.c2()
	if s.cluesDataKey == key {
		return
	}
	s.cluesDataKey = key
	st.data = s.cluesData[key]
	st.failed = s.cluesErr[key]
}

// c2CluesDone records a finished request in the per-key cache.
func (a *App) c2CluesDone(key string, d *api.PjClueResult, err error) {
	s := a.c2()
	if err != nil {
		s.cluesErr[key] = true
		return
	}
	s.cluesErr[key] = false
	s.cluesData[key] = d
}

// c2CluesFocus is the dialog's visibilitychange listener: the window
// coming back to the front refetches (the day rollover already runs
// every frame).
func (a *App) c2CluesFocus(st *pjCluesState) {
	if a.win == nil {
		return
	}
	s := a.c2()
	f := a.win.IsFocused()
	if f && !s.cluesFocused {
		st.key = ""
	}
	s.cluesFocused = f
}

// ---- scratch references ----

// c2ScratchReresolve is the second half of scratch_refs_changed: chips
// already on screen hold a cached resolve, so an expiry or a promotion
// re-resolves them, keeping the old answer until the new one lands.
func (a *App) c2ScratchReresolve(ev api.Event) {
	var d struct {
		IDs []string `json:"ids"`
	}
	_ = json.Unmarshal(ev.Data, &d)
	if len(d.IDs) == 0 || a.client == nil {
		return
	}
	s := a.srcS()
	cl, th := a.client, a.current
	for _, id := range d.IDs {
		uri := "alma://scratch/" + id
		r := s.resolved[uri]
		if r == nil {
			continue
		}
		go func() {
			res, err := cl.ArtRefResolve(a.ctx, uri, th, false)
			a.update(func() {
				if err == nil {
					r.r = res
				}
				s.gen++
			})
		}()
	}
}

// c2ScratchExpiring is ScratchExpiryToasts' toast: id
// scratch-expiring-<id> (a second warning replaces the first), a minute
// long, a close button and the "Keep as @" action.
func (a *App) c2ScratchExpiring(ev api.Event) bool {
	var d struct {
		ID    string `json:"id"`
		Label string `json:"label"`
	}
	_ = json.Unmarshal(ev.Data, &d)
	it := a.c2PushKeyedToast("scratch-expiring-"+d.ID, toastPlain,
		i18n.T("references.scratch.expiringSoon", "\"{{label}}\" expires in 3 minutes", "label", d.Label),
		i18n.T("references.scratch.expiringHint", "Keep it as an @ if it is worth it; otherwise it is cleared."))
	it.left = time.Minute
	it.c2Close = true
	it.action = i18n.T("references.scratch.promote", "Keep as @")
	it.onAction = func() { a.pjScratchPromoteInsert(api.PjScratch{ID: d.ID, Label: d.Label}, true) }
	return true
}

// ---- opening references ----

// c2OpenRoute is useOpenReference's nav.route for a file reference with
// nowhere to open in the dock.
func (a *App) c2OpenRoute(route string) bool {
	switch {
	case strings.HasPrefix(route, "/chat/"):
		// /chat/<thread>#msg-<message> scrolls to the message.
		id, msg, _ := strings.Cut(strings.TrimPrefix(route, "/chat/"), "#msg-")
		if msg != "" {
			a.srcJumpTo(id, msg)
		} else {
			a.navigate(id)
		}
	case strings.HasPrefix(route, "/date/"):
		a.navigate(route)
	case route == "/team":
		a.cvTeamOpen("", "", "")
	default:
		return false
	}
	return true
}

// ---- events ----

// c2DateEvents are the persisted-state events DateReferencePage
// revalidates on (not streaming tokens).
var c2DateEvents = map[string]bool{
	"cron_state_changed": true, "sync_connected": true,
	"message_added": true, "message_updated": true, "message_deleted": true, "message_rollback": true,
	"thread_updated": true, "thread_deleted": true, "thread_workspace_set": true,
	"generation_completed": true,
}

func (a *App) c2OnEvent(ev api.Event) {
	if c2DateEvents[ev.Type] {
		a.c2DateRefresh()
	}
}

// c2DateRefresh coalesces a burst of events into one refetch 100ms on,
// while a date page is open; the calendar and indexing are not re-read.
func (a *App) c2DateRefresh() {
	s := a.c2()
	if !strings.HasPrefix(a.cv.page, "/date/") || !a.cv.date.valid || s.datePending {
		return
	}
	if a.win == nil && a.post == nil { // headless: no timer goroutine to race the frame
		a.cvDateFetch()
		return
	}
	s.datePending = true
	time.AfterFunc(100*time.Millisecond, func() {
		a.update(func() {
			s.datePending = false
			if strings.HasPrefix(a.cv.page, "/date/") {
				a.cvDateFetch()
			}
		})
	})
}
