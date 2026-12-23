package app

import (
	"context"
	"slices"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// What agy draws for a command of its own (/skills, /usage) is under its
// input box and nowhere else: the chat shows it below the command, read
// from the pane's screen while the panel is up.

// hdcAgyPanelFor is how long the chat follows a panel: /usage fills in once
// it has loaded.
var hdcAgyPanelFor = time.Minute

// hdcAgyTookTurn: agy took the command for a message, so the chat follows it
// as one: a turn started, or the person's message is in the transcript.
func hdcAgyTookTurn(before, after string, old, now []herdr.ChatItem) bool {
	if before != "working" && before != "blocked" && after == "working" {
		return true
	}
	last := func(items []herdr.ChatItem) string {
		for i := len(items) - 1; i >= 0; i-- {
			if it := &items[i]; it.Kind == herdr.KindUser && !it.OnTerminal {
				return it.ID
			}
		}
		return ""
	}
	return last(now) != last(old)
}

// hdcAgyPanelWatch puts what agy shows for the echo id under it, until the
// panel closes, the next message is sent or hdcAgyPanelFor is over. session
// is the pane and session the command went to. On the UI thread.
func (a *App) hdcAgyPanelWatch(ps *hdcPaneSt, id, session string) {
	ctx, cancel := context.WithTimeout(context.Background(), hdcAgyPanelFor)
	ps.panelStop = cancel
	sub := ps.screenTap(ps.sel.Backend, ps.sel.Pane.ID).join(hdcScreenAskPoll)
	go func() {
		defer cancel()
		defer sub.leave()
		seen := false
		for {
			read, ok := sub.next(ctx)
			if !ok {
				return
			}
			if read.err != nil {
				continue
			}
			panel := herdr.AgyPanel(read.screen)
			if panel == "" {
				if seen {
					return
				}
				continue
			}
			seen = true
			a.updateIf(func() bool {
				if p := ps.sel.Pane; ctx.Err() != nil || p.ID+"\x00"+p.SessionID != session {
					return false
				}
				i := slices.IndexFunc(ps.echoes, func(e herdr.LocalCommandEcho) bool { return e.ID == id })
				if i < 0 || ps.echoes[i].Output == panel {
					return false
				}
				ps.echoes = slices.Clone(ps.echoes)
				ps.echoes[i].Output = panel
				return true
			})
		}
	}()
}
