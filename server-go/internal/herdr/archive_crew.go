package herdr

import (
	"log"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Archiving a swarm's coordinator archives its workers' chats too (Discord:
// 8ugMak1r): they sit under its row in the agents list, and were left open
// as rows of their own, reporting to a chat that was no longer there.

// crewGone is how long a closed tab may still be in the snapshot.
var crewGone = 2 * time.Second

// archiveCrew archives the chats in panes, one after another, once tabID
// (the coordinator's) is gone: each asks whether it is its workspace's last
// tab. A pane sharing its tab stays, closing the tab would take the other
// one along; so does one whose agent can't open its session again.
func (r *Runtime) archiveCrew(tabID string, panes []string) {
	for _, pane := range panes {
		r.untilTabGone(tabID)
		p := r.PaneSession(pane)
		if p == nil {
			continue
		}
		tab := jsonx.ToString(p.Val("tab_id"))
		if tab == tabID || r.panesIn(tab) != 1 {
			continue
		}
		if _, err := r.archivePane(pane, "manual"); err != nil {
			log.Printf("[herdr] archive of a swarm's worker: %v", err)
			continue
		}
		tabID = tab
	}
}

// panesIn is how many panes tabID has.
func (r *Runtime) panesIn(tabID string) (n int) {
	for _, v := range asAnyList(ccGet(r.snapshot(), "panes")) {
		if o := objOf(v); o != nil && jsSame(o.Val("tab_id"), tabID) {
			n++
		}
	}
	return n
}

// untilTabGone waits for the snapshot to be read again without tabID.
func (r *Runtime) untilTabGone(tabID string) {
	for end := time.Now().Add(crewGone); tabID != "" && r.panesIn(tabID) > 0 && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
}
