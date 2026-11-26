package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// ux1TypingGuard: a key only answers a question once the composer has been
// still this long, so the end of a sentence typed as the question arrived
// can never answer it (T3 Code's typing guard).
var ux1TypingGuard = 1500 * time.Millisecond

// ux1QuestionKey answers the thread's pending question from an empty
// composer: 1–9 pick an option (each shows its digit), Enter goes to the
// next question or submits once everything is answered.
func (a *App) ux1QuestionKey(threadID string, key ui.Key, mods ui.Modifiers, text string) bool {
	if threadID == "" || mods != 0 || strings.TrimSpace(text) != "" || ux1Now().Sub(a.ux1TypedAt) < ux1TypingGuard {
		return false
	}
	s := a.msgPending()
	for i := range s.questions {
		q := &s.questions[i]
		if q.ThreadID != threadID || len(q.Questions) == 0 || s.responding[q.RequestID] {
			continue
		}
		d := s.drafts[q.RequestID]
		if d == nil || len(d.sel) != len(q.Questions) {
			d = &msgQDraft{sel: make([][]string, len(q.Questions)), custom: make([]string, len(q.Questions))}
			s.drafts[q.RequestID] = d
		}
		d.idx = min(max(d.idx, 0), len(q.Questions)-1)
		cur := q.Questions[d.idx]
		switch {
		case key >= ui.Key1 && key <= ui.Key9:
			n := int(key - ui.Key1)
			if n >= len(cur.Options) {
				return false
			}
			msgQPick(d, cur, cur.Options[n].Label)
			a.update(func() {})
			return true
		case key == ui.KeyEnter:
			if !msgQAnswered(d, d.idx) {
				return false
			}
			if d.idx < len(q.Questions)-1 {
				d.idx++
			} else {
				for j := range q.Questions {
					if !msgQAnswered(d, j) {
						d.idx = j
						a.update(func() {})
						return true
					}
				}
				a.msgRespondQuestion(q, "accept", d)
			}
			a.update(func() {})
			return true
		}
		return false
	}
	return false
}

// ux1HerdrPromptKey answers the agent's question from an empty herdr
// composer: a digit picks the option with that number, Esc cancels, ↑/↓
// move along the choices (in place of the composer's history) and Enter
// then picks the one they moved to. Not in the first moments of the
// question, so keys typed for the composer as it appeared stay there.
func (a *App) ux1HerdrPromptKey(ps *hdcPaneSt, key ui.Key, mods ui.Modifiers, text string) bool {
	pr := &ps.prompt
	if ps.barShown != "prompt" || pr.prompt == nil || pr.ghost || pr.editing != "" || mods != 0 ||
		strings.TrimSpace(text) != "" || ux1Now().Sub(pr.shownAt) < ux1TypingGuard {
		return false
	}
	if key == ui.KeyEscape {
		if !pr.prompt.Cancel {
			return false
		}
		a.hdcPromptEsc(ps, pr.prompt)
		return true
	}
	switch key {
	case ui.KeyUp, ui.KeyDown:
		return a.hdcPromptKey(ps, key)
	case ui.KeyEnter:
		// Only a row the arrows moved to: a bare Enter never says yes.
		return pr.kb > 0 && a.hdcPromptKey(ps, key)
	}
	if key < ui.Key1 || key > ui.Key9 {
		return false
	}
	num := itoa(int(key-ui.Key1) + 1)
	for i, o := range pr.prompt.Options {
		if o.Number == num {
			a.hdcPromptChoose(ps, i, pr.prompt, func() { ps.focusComposer = true })
			return true
		}
	}
	return false
}

// ux1QuestionDigit: text, just typed into an empty composer, is one digit
// that picks an option of the thread's question.
func (a *App) ux1QuestionDigit(threadID, text string) bool {
	if len(text) != 1 || text[0] < '1' || text[0] > '9' {
		return false
	}
	return a.ux1QuestionKey(threadID, ui.Key1+ui.Key(text[0]-'1'), 0, "")
}
