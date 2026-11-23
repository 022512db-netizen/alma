package herdr

// The prompt in the agent's own words (iOS PendingPrompt.aligned, Android
// PendingPrompt.aligned). The screen is drawn for a terminal, and a panel
// beside the choices (an AskUserQuestion's preview, a diff) runs into the
// rows read off it, so the question, its labels and the panel above come
// out garbled. The tool call waiting for the answer, in the session's
// transcript, holds the question, its header, its choices and what they
// mean word for word. The screen still says which question is up, where
// the cursor is and what is ticked, so answering goes by it as before.

import "strings"

// PendingCalls is the latest turn's tool calls with no result yet: a
// question waiting for its answer, a command for its permission.
func PendingCalls(items []ChatItem) []ToolCall {
	if len(items) > 40 {
		items = items[len(items)-40:]
	}
	var out []ToolCall
	for _, it := range items {
		if it.Tool != nil && !it.Tool.Done {
			out = append(out, *it.Tool)
		}
	}
	return out
}

// AlignPrompt is p in the words of the calls it waits on; p itself is
// left as it was. nil stays nil.
func AlignPrompt(p *PendingPrompt, calls []ToolCall) *PendingPrompt {
	if p == nil {
		return nil
	}
	out := *p
	out.Options = append([]PromptOption(nil), p.Options...)
	for k := len(calls) - 1; k >= 0; k-- {
		call := calls[k]
		if call.Name != "AskUserQuestion" {
			continue
		}
		questions, _ := call.Input["questions"].([]any)
		// Of a few questions, the one whose choices are on screen.
		var best map[string]any
		bestScore := 0
		for _, raw := range questions {
			q, _ := raw.(map[string]any)
			labels := alignLabels(q)
			if len(labels) == 0 || len(labels) > len(p.Options) {
				continue
			}
			score := 0
			for i, l := range labels {
				if alignSameStart(l, p.Options[i].Label) {
					score++
				}
			}
			if score >= max(1, (len(labels)+1)/2) && score > bestScore {
				best, bestScore = q, score
			}
		}
		if best == nil {
			continue
		}
		choices, _ := best["options"].([]any)
		for i, raw := range choices {
			choice, _ := raw.(map[string]any)
			if l, ok := choice["label"].(string); ok {
				out.Options[i].Label = l
			}
			d, _ := choice["description"].(string)
			out.Options[i].Detail = d
		}
		// Claude Code's own rows after them ("Type something", "Chat about
		// this"): the column the panel beside them starts at goes.
		for i := len(choices); i < len(out.Options); i++ {
			out.Options[i].Label = alignOwnColumn(out.Options[i].Label)
		}
		if q, ok := best["question"].(string); ok {
			out.Question = &q
		}
		out.Header = nil
		if h, ok := best["header"].(string); ok && h != "" {
			out.Header = &h
		}
		// What the screen showed above it was the panel, not a command.
		out.Context = nil
		return &out
	}
	// A permission's own choices aren't in the transcript: what a panel
	// beside them left on their rows, past a wide gap, goes.
	for i := range out.Options {
		out.Options[i].Label = alignOwnColumn(out.Options[i].Label)
	}
	if out.Question != nil {
		q := alignOwnColumn(*out.Question)
		out.Question = &q
	}
	// A command waiting for permission: the call has it whole.
	if p.Context != nil && p.Context.Command != nil {
		seen := alignSqueezed(*p.Context.Command)
		for k := len(calls) - 1; k >= 0 && seen != ""; k-- {
			call := calls[k]
			if call.Name != "Bash" {
				continue
			}
			command, _ := call.Input["command"].(string)
			whole := alignSqueezed(command)
			n := min(24, len([]rune(seen)), len([]rune(whole)))
			if n < 4 || string([]rune(seen)[:n]) != string([]rune(whole)[:n]) {
				continue
			}
			ctx := *p.Context
			ctx.Command = &command
			ctx.FromCall = true
			if d, _ := call.Input["description"].(string); d != "" {
				ctx.Detail = []string{d}
			}
			out.Context = &ctx
			break
		}
	}
	return &out
}

func alignLabels(q map[string]any) []string {
	opts, _ := q["options"].([]any)
	labels := make([]string, len(opts))
	for i, raw := range opts {
		o, _ := raw.(map[string]any)
		labels[i], _ = o["label"].(string)
	}
	return labels
}

func alignSqueezed(s string) string { return strings.Join(strings.Fields(s), " ") }

// alignSameStart: whether a label read off the screen starts as the
// transcript's does.
func alignSameStart(word, seen string) bool {
	a, b := []rune(alignSqueezed(word)), []rune(alignSqueezed(seen))
	n := min(12, len(a), len(b))
	return n > 0 && string(a[:n]) == string(b[:n])
}

// alignOwnColumn is a row's text before a wide gap, past which the panel
// beside it starts.
func alignOwnColumn(label string) string {
	if i := strings.Index(label, "   "); i >= 0 {
		return strings.TrimSpace(label[:i])
	}
	return label
}
