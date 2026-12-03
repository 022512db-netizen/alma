package app

import "strings"

// md_fence: where a fenced code block opens and closes, as CommonMark has
// it, for the passes that rewrite markdown source line by line. A line
// that only starts with three backticks is not always a fence: in
// "```hello world!```" the backticks after the run make it a code span,
// and taking it for a fence turned the rest of a user's message into
// code to those passes, so a typed line lost its break and a blank line
// showed (Discord: humorce).

// mdFenceOpen returns the run of backticks or tildes that opens a fence
// on line, or "" when the line opens none. Indentation is not limited, so
// a fence inside a list item still counts.
func mdFenceOpen(line string) string {
	t := strings.TrimLeft(line, " \t")
	if t == "" || t[0] != '`' && t[0] != '~' {
		return ""
	}
	n := 0
	for n < len(t) && t[n] == t[0] {
		n++
	}
	if n < 3 || t[0] == '`' && strings.IndexByte(t[n:], '`') >= 0 {
		return ""
	}
	return t[:n]
}

// mdFenceCloses reports whether line closes the fence that open opened:
// a run of the same character at least as long, and nothing else.
func mdFenceCloses(line, open string) bool {
	t := strings.TrimSpace(line)
	return open != "" && len(t) >= len(open) && strings.Trim(t, open[:1]) == ""
}
