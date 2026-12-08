package herdr

// The parts of shared/lib/herdr/prompt.ts that core-status.ts reads a
// screen with: a HERDR Core note blanked (BlankHcNotes), and an agent's
// input box told from a dialog (InputBoxBelow and UnderInputBox, which are
// B88's inputBoxBelow and underInputBox). Golden-tested with core-status.ts
// (testdata/coreturn-golden.jsonl).

import (
	"regexp"
	"strings"
)

var (
	hcOpen = regexp.MustCompile(`<hc(` + jsS + `[^>]*)?>`)
	hcRule = regexp.MustCompile(`^[─━═]{3,}$`)
)

// BlankHcNotes is prompt.ts blankHcNotes: the rows of a HERDR Core note
// (`<hc>…</hc>`, which quotes another agent's screen) blanked; a note cut
// off by the input box ends at the box's rule.
func BlankHcNotes(lines []string) []string {
	var out []string
	inside := false
	for i, l := range lines {
		blank := false
		if inside {
			if hcRule.MatchString(strings.TrimFunc(l, isFrame)) {
				inside = false
			} else {
				blank = true
				inside = !strings.Contains(l, "</hc>")
			}
		} else if m := hcOpen.FindStringIndex(l); m != nil {
			blank = true
			inside = !strings.Contains(l[m[1]:], "</hc>")
		}
		if blank {
			if out == nil {
				out = append([]string(nil), lines...)
			}
			out[i] = ""
		}
	}
	if out == nil {
		return lines
	}
	return out
}

// InputBoxBelow is prompt.ts inputBoxBelow: whether the agent's input box
// shows below row end.
func InputBoxBelow(lines []string, end int) bool { return inputBoxBelow(lines, end) }

// UnderInputBox is prompt.ts underInputBox: whether hint row h is the
// footer of the agent's input box.
func UnderInputBox(lines []string, h int) bool { return underInputBox(lines, h) }
