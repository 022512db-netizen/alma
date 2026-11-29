package app

// Closing a terminal that is still running something asks first (after
// T3Code #35305): the tab's × checks what holds the terminal, and when a
// program other than the shell does (a dev server, an editor, a build),
// an alert names it before the session is killed. An idle shell closes at
// once, as before; Settings → User Interface → Advanced turns the
// question off.

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// artTermCloseAsk is the question's state, on artTermState.
type artTermCloseAsk struct {
	id      string // the session asked about; "" when no question is open
	name    string // its tab's name
	process string // what runs in it, when the server says
	asking  string // the session whose state is being fetched
	shown   artTermCloseShown
	pres    presence
}

// artTermCloseShown is what the dialog keeps showing as it leaves.
type artTermCloseShown struct{ name, process string }

// artTermSessionsFn fetches a thread's sessions (a seam for tests).
var artTermSessionsFn = func(c *api.Client, ctx context.Context, threadID string) ([]api.ArtTerminalSession, error) {
	return c.ArtTerminalSessions(ctx, "", threadID)
}

// artTermNeedsAsk reports whether closing r asks first: only when the
// server says a program other than the shell is in front. A server that
// cannot tell (Windows, an older server) closes at once, as before: a
// question on every × of an idle shell would teach people to click through.
func artTermNeedsAsk(r *api.ArtTerminalSession) bool {
	return r != nil && r.Busy != nil && *r.Busy
}

// artTermAskClose is the tab's × : kill now, or ask first.
func (a *App) artTermAskClose(s *artState, id string) {
	st := &s.term
	ss := st.find(id)
	if ss == nil {
		return
	}
	cl := s.cl(a) // a remote herdr pane's terminals are on its computer
	if cl == nil || !a.artTermSettingBool("confirmClose", true) {
		a.artTermKill(s, id)
		return
	}
	if st.close.asking == id {
		return
	}
	st.close.asking = id
	th := s.threadID
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 2*time.Second)
		defer cancel()
		rows, err := artTermSessionsFn(cl, ctx, th)
		var row *api.ArtTerminalSession
		for i := range rows {
			if rows[i].ID == id {
				row = &rows[i]
			}
		}
		a.update(func() {
			if st.close.asking != id {
				return
			}
			st.close.asking = ""
			ss := st.find(id)
			if ss == nil {
				return
			}
			if err != nil || !artTermNeedsAsk(row) {
				a.artTermKill(s, id)
				return
			}
			st.close.id, st.close.name, st.close.process = id, ss.name, ""
			if row != nil {
				st.close.process = row.Process
			}
		})
	}()
}

// artTermCloseDialog is the question: Cancel, or Close Terminal.
func (a *App) artTermCloseDialog(c *ui.Context, p *theme.Palette, s *artState) {
	st := &s.term
	q := &st.close
	if q.id != "" && st.find(q.id) == nil {
		q.id = "" // gone meanwhile (its shell exited)
	}
	open := q.id != ""
	if open {
		q.shown = artTermCloseShown{q.name, q.process}
	}
	desc := i18n.T("artifactsUi.closeTerminalAsk.descriptionIdle", "“{{name}}” may still be running something. Closing it ends it.", "name", q.shown.name)
	if q.shown.process != "" {
		desc = i18n.T("artifactsUi.closeTerminalAsk.description", "“{{process}}” is still running in “{{name}}”. Closing the terminal stops it.",
			"process", q.shown.process, "name", q.shown.name)
	}
	g3AlertDialog(c, p, "art-term-close", &q.pres, open, func() { q.id = "" },
		i18n.T("artifactsUi.closeTerminalAsk.title", "Close terminal?"), desc,
		func() {
			if g3AlertButton(c, p, false, i18n.T("common.cancel", "Cancel")).Clicked() {
				q.id = ""
			}
			if g3AlertButton(c, p, true, i18n.T("artifactsUi.closeTerminalAsk.confirm", "Close Terminal")).Clicked() && q.id != "" {
				id := q.id
				q.id = ""
				a.artTermKill(s, id)
			}
		})
}
