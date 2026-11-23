package app

import (
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The server never broadcasts thread_created/thread_updated for a thread a
// bot channel (Feishu, Telegram, Discord…) owns, so with Show External Chats
// on, a chat that arrives from a bot would stay out of the sidebar until the
// next list fetch. Its message and generating frames do arrive: the first
// one for a thread the list does not hold refetches the list, at most once
// a second.

var extLive struct {
	at    time.Time
	asked map[string]bool
}

// extLiveTypes are the frames a bot turn sends for its thread.
var extLiveTypes = map[string]bool{"message_added": true, "thread_generating": true}

func (a *App) extOnEvent(ev api.Event) {
	if !a.showExternal || !a.threadsReady || !extLiveTypes[ev.Type] {
		return
	}
	id := ev.ThreadID()
	if !extShouldFetch(id, a.threadByID(id) != nil, a.goneThreads[id], time.Now()) {
		return
	}
	a.sbFetchThreads()
}

// extShouldFetch says whether a frame for thread id, which the list holds
// (known) or not, refetches the list at now.
func extShouldFetch(id string, known, gone bool, now time.Time) bool {
	if id == "" || known || gone || extLive.asked[id] || now.Sub(extLive.at) < time.Second {
		return false
	}
	if extLive.asked == nil {
		extLive.asked = map[string]bool{}
	}
	extLive.asked[id] = true
	extLive.at = now
	return true
}
