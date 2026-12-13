package app

// A herdr agent's AskUserQuestion in its chat: the questions and what was
// chosen, drawn as Alma's own chat draws one (msgAskResultCard), not as a
// tool call folded into the steps around it.

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdcIsAsk: a question for the person, Claude Code's AskUserQuestion or
// agy's ask_question (the transcript names it ask_user_question, in Claude
// Code's shape). agy's read as a plain step, its choices folded away (X:
// @blankrezzz).
func hdcIsAsk(t *herdr.ToolCall) bool {
	return t != nil && (t.Name == "AskUserQuestion" || t.Name == "ask_user_question")
}

// hdcAskQuestions is the call's questions, in order.
func hdcAskQuestions(t *herdr.ToolCall) []string {
	raw, _ := t.Input["questions"].([]any)
	var out []string
	for _, r := range raw {
		q, _ := r.(map[string]any)
		if s, _ := q["question"].(string); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// hdcAskAnswers reads Claude Code's answer to its questions back out of the
// text the call got: `"<question>"="<answer>"`, with a preview or notes
// after some, joined by ", " inside one of a few sentences ("Your questions
// have been answered: … . You can now continue …").
func hdcAskAnswers(result string, questions []string) map[string]string {
	out := map[string]string{}
	at := 0
	for i, q := range questions {
		key := `"` + q + `"="`
		j := strings.Index(result[at:], key)
		if j < 0 {
			continue
		}
		start := at + j + len(key)
		rest := result[start:]
		end := -1
		take := func(sep string) {
			if k := strings.Index(rest, sep); k >= 0 && (end < 0 || k < end) {
				end = k
			}
		}
		take(`" selected preview:`)
		take(`" notes: `)
		for _, next := range questions[i+1:] {
			take(`", "` + next + `"=`)
		}
		for _, tail := range []string{`". You can now continue`, `". Read the answers`, `". They also wrote`, `". Call `} {
			take(tail)
		}
		if end < 0 {
			end = strings.LastIndex(rest, `"`)
		}
		if end < 0 {
			continue
		}
		out[q] = rest[:end]
		at = start + end
	}
	return out
}

// hdcAskPart is the call as Alma's chat holds one; nil when its result
// reads as none of Claude Code's answers, for the plain tool card.
func hdcAskPart(t *herdr.ToolCall) *api.Part {
	input, err := json.Marshal(t.Input)
	if err != nil {
		return nil
	}
	pt := &api.Part{Type: "tool-AskUserQuestion", ToolCallID: "herdr:" + t.ID, Input: input, State: "input-available"}
	switch {
	case t.IsError:
		pt.State, pt.ErrorText = "output-error", t.Result
	case t.HasResult || t.Done:
		answers := hdcAskAnswers(t.Result, hdcAskQuestions(t))
		if len(answers) == 0 && !strings.HasPrefix(strings.TrimSpace(t.Result), "The user did not answer") {
			return nil
		}
		pt.Output, _ = json.Marshal(map[string]any{"answers": answers})
		pt.State = "output-available"
	}
	return pt
}

// hdcAskCard draws the call as Alma's chat does; false when it can't.
func (a *App) hdcAskCard(c *ui.Context, p *theme.Palette, t *herdr.ToolCall) bool {
	pt := hdcAskPart(t)
	if pt == nil || len(msgParseQuestions(pt)) == 0 {
		return false
	}
	ui.Column(c.Key("ask:" + t.ID)).FillWidth().Children(func() {
		a.msgAskResultCard(c, p, pt)
	})
	return true
}
