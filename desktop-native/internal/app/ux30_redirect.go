package app

// T3Code: a message sent while the agent waits for approval redirects it —
// the waiting calls are declined and the message goes in. Alma steered the
// message into the turn, where it sat behind the blocked tool until the card
// was answered: typing "no, use make clean" did nothing until Deny.
//
// T3Code's typing guard (composerTypingGuard.ts): an approval that shows
// up while the user is typing is held — the Enter that ends the sentence
// they were writing must not decline a call they never saw. It is held
// until they pause (1.5s without a keystroke), leave the composer or
// send; a held approval stays pending through that send.

import (
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// ux30Waiting is the approvals threadID's turn is blocked on.
func (a *App) ux30Waiting(threadID string) []api.ApprovalRequest {
	if a.msgPend == nil || threadID == "" {
		return nil
	}
	var out []api.ApprovalRequest
	for _, r := range a.msgPend.approvals {
		if r.ThreadID == threadID {
			out = append(out, r)
		}
	}
	return out
}

// ux30Redirect declines what threadID waits on before a message to it is
// steered in, so the agent reads the message next instead of after a click.
func (a *App) ux30Redirect(threadID string) {
	if !a.generating[threadID] {
		return
	}
	for _, r := range a.ux30Waiting(threadID) {
		if a.ux30Held(r.RequestID) {
			continue
		}
		a.msgRespondApproval(&r, api.ApprovalResponse{Action: "deny"})
	}
	a.ux30G.held = nil
}

// ux30TypingIdle is COMPOSER_TYPING_IDLE_MS.
const ux30TypingIdle = 1500 * time.Millisecond

var ux30Now = time.Now

type ux30Guard struct {
	key, text  string
	focused    bool
	typed      time.Time
	seen, held map[string]bool
}

// ux30Track runs as the open thread's composer draws: a change of its
// text while focused is a keystroke, and approvals first seen during a
// burst of them are held.
func (a *App) ux30Track(key, text string, focused bool) {
	g := &a.ux30G
	now := ux30Now()
	if key != g.key {
		*g = ux30Guard{key: key, text: text}
	}
	if text != g.text && text != "" && focused {
		g.typed = now
	}
	g.text, g.focused = text, focused
	if !focused || now.Sub(g.typed) >= ux30TypingIdle {
		g.held = nil
	}
	for _, r := range a.ux30Waiting(key) {
		if g.seen[r.RequestID] {
			continue
		}
		if g.seen == nil {
			g.seen = map[string]bool{}
		}
		g.seen[r.RequestID] = true
		if focused && now.Sub(g.typed) < ux30TypingIdle {
			if g.held == nil {
				g.held = map[string]bool{}
			}
			g.held[r.RequestID] = true
		}
	}
}

// ux30Held reports whether a send leaves the approval pending.
func (a *App) ux30Held(rid string) bool {
	g := &a.ux30G
	return g.held[rid] && g.focused && ux30Now().Sub(g.typed) < ux30TypingIdle
}

// ux30Placeholder says, while a call waits, that typing redirects.
func (a *App) ux30Placeholder(ph string, home bool) string {
	if home || len(a.ux30Waiting(a.current)) == 0 {
		return ph
	}
	return i18n.T("chat.redirectPlaceholder", "Or tell it what to do instead…")
}
