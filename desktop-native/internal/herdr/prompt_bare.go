package herdr

// A choice drawn without numbers: Claude Code's own dialogs ("Teach auto mode
// about your environment?"), and the select lists of pi's extensions, mark
// the row under the cursor (❯ Continue) and say under the list which keys
// answer (Enter to continue · Esc to cancel). The agent may not report
// itself blocked while one is up, so the chat looks for them on screen.

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	// The key hints under a dialog, in Claude Code's words and pi's.
	rePromptHint = regexp.MustCompile(`(?i)(\b(enter|return)\b|⏎|↵)\s*(to\s+)?(select|confirm|continue|submit|choose|toggle)\b|\besc(ape)?\b\s*(to\s+)?(cancel|go back|back|close|dismiss|exit|skip)\b`)
	reBareCursor = regexp.MustCompile(`^(\s*)([❯›→▶]|>)\s+(\S.*)$`)
	// A field's value after its name: "How you use Claude here   ‹ Mixed ›".
	reBareValue = regexp.MustCompile(`^(.*?\S)\s{2,}(‹\s*(.+?)\s*›|\S.*)$`)
	reLeadSpace = regexp.MustCompile(`^\s*`)
	reEsc       = regexp.MustCompile(`(?i)\besc(ape)?\b`)
	// A hint in brackets belongs to a status line, not to a dialog's keys:
	// "⠋ Thinking... (Enter/Esc to cancel)".
	reParen = regexp.MustCompile(`\([^()]*\)`)
)

// ScreenDialog: the screen ends in a choice waiting for a key, by the hints
// under it, and not in the agent's input box: Antigravity (agy) says
// "esc to cancel" under its input box all through a turn, which read as a
// dialog's keys and made the last numbered list of the reply above it, the
// agent's own suggestions, a question pinned over the composer (Discord,
// 2026-11-25).
func ScreenDialog(screen string) bool {
	lines := strings.Split(PromptStripAnsi(screen), "\n")
	h := hintRow(lines)
	return h >= 0 && !underInputBox(lines, h)
}

// isRule: a line of a box's horizontal edge, nothing else.
func isRule(t string) bool {
	return utf8.RuneCountInString(t) >= 3 && allIn(t, "─━═")
}

// underInputBox: the hint row h is the footer of the agent's input box, a
// prompt (> or ❯) between two rules right above it, or on the box's bottom
// edge itself ("──── esc to cancel"). A dialog takes the input box's place.
func underInputBox(lines []string, h int) bool {
	bottom := -1
	if t := trimFrame(lines[h]); strings.HasPrefix(t, "───") {
		bottom = h
	} else {
		for i, seen := h-1, 0; i >= 0 && seen < 3; i-- {
			t := trimFrame(lines[i])
			if t == "" {
				continue
			}
			seen++
			if isRule(t) {
				bottom = i
				break
			}
		}
	}
	if bottom < 0 {
		return false
	}
	for i := bottom - 1; i >= 0 && bottom-i <= 10; i-- {
		if !isRule(trimFrame(lines[i])) {
			continue
		}
		for j := i + 1; j < bottom; j++ {
			t := trimFrame(lines[j])
			if t == "" {
				continue
			}
			return strings.HasPrefix(t, ">") || strings.HasPrefix(t, "❯") || strings.HasPrefix(t, "›")
		}
		return false
	}
	return false
}

// hintRow is the last line of lines that gives the dialog's keys, -1 for none.
func hintRow(lines []string) int {
	seen := 0
	for i := len(lines) - 1; i >= 0 && seen < 6; i-- {
		t := trimFrame(lines[i])
		if t == "" {
			continue
		}
		seen++
		if rePromptHint.MatchString(reParen.ReplaceAllString(t, "")) {
			return i
		}
	}
	return -1
}

// parseBarePrompt reads a list without numbers: the row the cursor marks and
// the rows level with it, up to the key hints. lines are the screen's last
// rows, frames not trimmed.
func parseBarePrompt(raw []string) *PendingPrompt {
	h := hintRow(raw)
	if h < 0 {
		return nil
	}
	// The row the cursor is on, the nearest one above the hints.
	cur, col := -1, 0
	for i := h - 1; i >= 0 && h-i <= 24; i-- {
		line := stripFrameLeft(raw[i])
		if m := reBareCursor.FindStringSubmatch(line); m != nil {
			cur = i
			col = len([]rune(line)) - len([]rune(m[3]))
			break
		}
	}
	if cur < 0 {
		return nil
	}
	rowAt := func(i int) (string, bool) {
		line := strings.TrimRight(stripFrameLeft(raw[i]), " │┃║")
		if i == cur {
			m := reBareCursor.FindStringSubmatch(line)
			return strings.TrimSpace(m[3]), true
		}
		lead := len([]rune(reLeadSpace.FindString(line)))
		if lead != col || strings.TrimSpace(line) == "" {
			return "", false
		}
		return strings.TrimSpace(line), true
	}
	// The rows level with the cursor's, blank lines between them allowed.
	first, last := cur, cur
	for i := cur - 1; i >= 0; i-- {
		if strings.TrimSpace(trimFrame(raw[i])) == "" {
			continue
		}
		if _, ok := rowAt(i); !ok {
			break
		}
		first = i
	}
	for i := cur + 1; i < h; i++ {
		if strings.TrimSpace(trimFrame(raw[i])) == "" {
			continue
		}
		if _, ok := rowAt(i); !ok {
			break
		}
		last = i
	}
	p := &PendingPrompt{Cursor: -1, Bare: true}
	for i := first; i <= last; i++ {
		label, ok := rowAt(i)
		if !ok || label == "" {
			continue
		}
		o := PromptOption{Number: chatItoa(len(p.Options) + 1), Label: label, Selected: i == cur}
		if m := reBareValue.FindStringSubmatch(label); m != nil {
			v := strings.TrimSpace(m[2])
			switch {
			case strings.HasPrefix(v, "(") && strings.HasSuffix(v, ")"):
				// A note on a choice, agy's "Gemini 4 Neon     (current)":
				// the row still picks, it doesn't turn.
				o.Label = m[1] + " " + v
			case m[3] != "":
				o.Label, o.Value, o.Cycles = m[1], m[3], true
			case strings.HasPrefix(v, "◂") && strings.HasSuffix(v, "▸"):
				// agy's Effort slider under its model list (tovelo, Discord):
				// ←/→ move it from any row, the cursor never lands on it.
				o.Label, o.Value, o.Cycles, o.Free = m[1], sliderLevel(raw[i], raw, i, h), true, true
			default:
				o.Label, o.Value = m[1], v
			}
		}
		if i == cur {
			p.Cursor = len(p.Options)
		}
		p.Options = append(p.Options, o)
	}
	if len(p.Options) < 2 {
		return nil
	}
	// The question: the first line of the dialog, under its rule, else the
	// line just above the list; the lines between say what it is about.
	var above []string
	for i := first - 1; i >= 0 && first-i <= 14; i-- {
		t := trimFrame(raw[i])
		if t != "" && allIn(t, "─━═╭╮╰╯▔▁") {
			break
		}
		above = append([]string{t}, above...)
	}
	for len(above) > 0 && above[0] == "" {
		above = above[1:]
	}
	for len(above) > 0 && above[len(above)-1] == "" {
		above = above[:len(above)-1]
	}
	if len(above) > 0 {
		q := above[0]
		p.Question = &q
		var detail []string
		para := ""
		for _, l := range above[1:] {
			if l == "" {
				if para != "" {
					detail = append(detail, para)
				}
				para = ""
				continue
			}
			if para != "" {
				para += " "
			}
			para += l
		}
		if para != "" {
			detail = append(detail, para)
		}
		if len(detail) > 0 {
			p.Context = &PromptContext{Title: detail[0], Detail: detail[1:], Notes: []string{}}
		}
	}
	p.Cancel = reEsc.MatchString(trimFrame(raw[h]))
	return p
}

// sliderLevel reads a slider's setting: the stop marked ◉ among ●/◉/○,
// named by the word under it on the next row ("low medium high xhigh"),
// else by its place ("3/4").
func sliderLevel(line string, raw []string, i, h int) string {
	stops, at := 0, -1
	for _, r := range line {
		switch r {
		case '◉':
			at = stops
			stops++
		case '●', '○':
			stops++
		}
	}
	if at < 0 {
		return ""
	}
	if i+1 < h {
		if names := strings.Fields(trimFrame(raw[i+1])); len(names) == stops {
			return names[at]
		}
	}
	return chatItoa(at+1) + "/" + chatItoa(stops)
}

// stripFrameLeft drops a box's left edge, keeping the indent inside it.
func stripFrameLeft(s string) string {
	t := strings.TrimLeft(s, " ")
	for _, e := range []string{"│", "┃", "║"} {
		if strings.HasPrefix(t, e) {
			return strings.TrimPrefix(t, e)
		}
	}
	return s
}
