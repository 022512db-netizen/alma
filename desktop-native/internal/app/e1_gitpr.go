package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// e1PRAheadNext is when each open git panel's ahead-of-remote poll
// fires next (GitPRSection's 5s interval).
var e1PRAheadNext = map[*artState]time.Time{}

// e1PRAheadPoll is GitPRSection's poll: with an open PR, commits ahead
// of the remote and nothing to commit, GitPanel's handleRefresh runs
// every 5s while the panel shows: the status (fetched from the remote
// for a worktree) and the history.
func (a *App) e1PRAheadPoll(c *ui.Context, s *artState, on bool) {
	if !on {
		delete(e1PRAheadNext, s)
		return
	}
	now := time.Now()
	next, ok := e1PRAheadNext[s]
	if !ok {
		next = now.Add(artGitPoll)
		e1PRAheadNext[s] = next
	}
	if !now.Before(next) {
		st := &s.gitp
		a.artGRefresh(s, st.worktree)
		st.histAt = time.Time{}
		next = now.Add(artGitPoll)
		e1PRAheadNext[s] = next
	}
	c.After(time.Until(next))
}
