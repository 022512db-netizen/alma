package herdr

// A choice drawn without numbers: Claude Code's own dialogs ("Teach auto mode
// about your environment?"), and the select lists of pi's extensions, mark
// the row under the cursor (❯ Continue) and say under the list which keys
// answer (Enter to continue · Esc to cancel). The agent may not report
// itself blocked while one is up, so the chat looks for them on screen.

import (
	"regexp"
	"strings"
)

var (
	// The key hints under a dialog, in Claude Code's words and pi's.
	rePromptHint = regexp.MustCompile(`(?i)(\b(enter|return)\b|⏎|↵)\s*(to\s+)?(select|confirm|continue|submit|choose|toggle)\b|\besc(ape)?\b\s*(to\s+)?(cancel|go back|back|close|dismiss|exit|skip)\b`)
	reBareCursor = regexp.MustCompile(`^(\s*)([❯›→▶]|>)\s+(\S.*)$`)
	// A field's value after its name: "How you use Claude here   ‹ Mixed ›".
	reBareValue = regexp.MustCompile(`^(.*?\S)\s{2,}(‹\s*(.+?)\s*›|\S.*)$`)
	reLeadSpace = regexp.MustCompile(`^\s*`)
	reEsc       = regexp.MustCompile(`(?i)\besc(ape)?\b`)
)

// ScreenDialog: the screen ends in a choice waiting for a key, by the hints
// under it.
func ScreenDialog(screen string) bool {
	return hintRow(strings.Split(PromptStripAnsi(screen), "\n")) >= 0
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
		if rePromptHint.MatchString(t) {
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
			o.Label = m[1]
			if m[3] != "" {
				o.Value, o.Cycles = m[3], true
			} else {
				o.Value = strings.TrimSpace(m[2])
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
