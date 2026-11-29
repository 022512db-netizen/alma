package app

// c4_agentcap.go: agentBrowsingWorkspacesAtom. Origin keeps the agent's
// page alive off screen for at most MAX_BACKGROUND_AGENT_BROWSERS (4)
// workspaces, most recently used last: a workspace joins the list when an
// off-screen agent opens a tab in it (ArtifactSidebar onOpenTab) and when
// the user leaves a workspace whose agent has a tab; one that falls off
// the end has its parked web view unmounted (BackgroundAgentBrowsers).
// So does one whose agent left the browser alone for bpHiddenTTL
// (bp_sleep.go): a parked page held its WebContent process for days after
// the agent was done with it (X: @PZzJMtKm1y73207).

import (
	"sync"
	"time"
)

type c4State struct {
	agentWs []string             // most recent last, ≤ bpMaxBgAgentViews
	lastFg  string               // the foreground workspace key last frame
	agentAt map[string]time.Time // key -> the agent's last browser action there

	restore c4RestoreState // c4_restore.go
	pip     c4PipState     // c4_pip.go
	ratchet *c4Ratchet     // c4_haptics.go
}

var (
	c4StatesMu sync.Mutex
	c4States   = map[*App]*c4State{}
)

func (a *App) c4S() *c4State {
	c4StatesMu.Lock()
	defer c4StatesMu.Unlock()
	s := c4States[a]
	if s == nil {
		s = &c4State{}
		c4States[a] = s
	}
	return s
}

// c4WithAgentWs is withAgentBrowsingWorkspace.
func c4WithAgentWs(list []string, key string) []string {
	out := make([]string, 0, len(list)+1)
	for _, k := range list {
		if k != key {
			out = append(out, k)
		}
	}
	out = append(out, key)
	if len(out) > bpMaxBgAgentViews {
		out = out[len(out)-bpMaxBgAgentViews:]
	}
	return out
}

// c4FgKey is the workspace the main window is on: the bound workspace of
// the thread on screen, open dock or not (ArtifactSidebar's workspaceId,
// whose keep-alive host owns that workspace's agent page).
func (a *App) c4FgKey() string {
	s := a.artS()
	if own := a.artOwner(); own == "" || s.threadID != own || s.wsID == "" { // a thread's, or a herdr chat's
		return ""
	}
	return bpWsKey(s.wsID)
}

// c4AgentTouch is the agent opening or driving a tab in key's workspace
// (br_iab.go brIabNavigate): off screen, the workspace becomes the most
// recent background browser.
func (a *App) c4AgentTouch(key string) {
	a.c4AgentSeen(key)
	if key == "" || key == a.c4FgKey() {
		return
	}
	s := a.c4S()
	s.agentWs = c4WithAgentWs(s.agentWs, key)
}

// c4AgentSeen notes the agent acting in key's browser (any IAB request).
func (a *App) c4AgentSeen(key string) {
	if key == "" {
		return
	}
	s := a.c4S()
	if s.agentAt == nil {
		s.agentAt = map[string]time.Time{}
	}
	s.agentAt[key] = time.Now()
}

// c4AgentIdle drops from the list the workspaces whose agent has not
// touched the browser for bpHiddenTTL, and tells when the next one is due
// (zero: none).
func (a *App) c4AgentIdle(now time.Time) (next time.Time) {
	s := a.c4S()
	keep := s.agentWs[:0]
	for _, k := range s.agentWs {
		at := s.agentAt[k]
		if at.IsZero() {
			at = now
			a.c4AgentSeen(k)
		}
		if due := at.Add(bpHiddenTTL); !now.Before(due) {
			continue
		} else if next.IsZero() || due.Before(next) {
			next = due
		}
		keep = append(keep, k)
	}
	s.agentWs = keep
	return next
}

// c4ParkAllowed reports whether key's agent page may stay parked
// (bp_iab.go bpParked). It also notes the user leaving a workspace whose
// agent has a tab, and unmounts the agent page of a workspace that fell
// off the list.
func (a *App) c4ParkAllowed(key string, w *bpWs) bool {
	s := a.c4S()
	if fg := a.c4FgKey(); fg != s.lastFg {
		prev := s.lastFg
		s.lastFg = fg
		if pw := a.bpS().ws[prev]; prev != "" && pw != nil && pw.agent != "" {
			s.agentWs = c4WithAgentWs(s.agentWs, prev)
			if s.agentAt[prev].IsZero() {
				a.c4AgentSeen(prev)
			}
		}
	}
	if key == bpNoWorkspace || key == s.lastFg {
		return true
	}
	for _, k := range s.agentWs {
		if k == key {
			return true
		}
	}
	if t := w.find(w.agent); t != nil && t.view != nil && !t.pinned {
		a.bpDropView(t)
	}
	return false
}
