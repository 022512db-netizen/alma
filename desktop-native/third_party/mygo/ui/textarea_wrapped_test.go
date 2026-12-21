package ui

import (
	"math/rand"
	"strings"
	"testing"
)

// TestTextAreaLinesHeightAsWholeText checks that a text area growing with
// its text (Lines) is as high as its whole text laid out at its width,
// between its least and most lines, while its height adds up only the
// paragraphs it needs: typed into, set from outside, and composing.
func TestTextAreaLinesHeightAsWholeText(t *testing.T) {
	words := []string{"word", "a", "longerword", "中文", "  ", "x"}
	r := rand.New(rand.NewSource(7))
	text := func() string {
		var b strings.Builder
		for p := r.Intn(14); p >= 0; p-- {
			for w := r.Intn(30); w > 0; w-- {
				b.WriteString(words[r.Intn(len(words))])
				b.WriteByte(' ')
			}
			if p > 0 {
				b.WriteByte('\n')
			}
		}
		return b.String()
	}
	var v string
	var e *node
	tt := NewTester(func(c *Context) {
		el := TextAreaBase(c, &v).Lines(2, 8).FontSize(13).Width(220).AutoFocus()
		e = el.node()
	}, 600, 400)
	check := func(what string) {
		t.Helper()
		ed := e.st.editor
		cw := ed.contentW
		p := e.textParams(max(cw, 1))
		p.Text = ed.displayText()
		p.KeepSpaces, p.MaxLines = true, 0
		p.Spans = ed.rangeKey(0, ed.buf.n)
		empty := e.textParams(0)
		empty.Text = ""
		line := textSystem().Layout(empty).Lines[0].Height
		want := min(max(textSystem().Layout(p).Height, 2*line), 8*line)
		if got := e.inputHeight(cw); got != want {
			t.Fatalf("%s %q: height %v, want %v", what, ed.displayText(), got, want)
		}
	}
	tt.Frame()
	for i := range 60 {
		v = text()
		tt.Frame()
		check("set")
		tt.Type("typed more words\n")
		tt.Frame()
		check("typed")
		if i%3 == 0 {
			tt.Compose("composing a long input method run", 5)
			tt.Frame()
			check("composing")
			tt.Compose("", 0)
			tt.Frame()
		}
		tt.Key(0, KeyBackspace)
		tt.Frame()
		check("deleted")
	}
}
