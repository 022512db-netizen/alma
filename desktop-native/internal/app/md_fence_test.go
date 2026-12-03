package app

import (
	"strings"
	"testing"
)

func TestMdFenceOpen(t *testing.T) {
	for _, c := range []struct{ line, want string }{
		{"```", "```"},
		{"```go", "```"},
		{"  ````md", "````"},
		{"~~~", "~~~"},
		{"~~~ a`b", "~~~"},
		{"```hello world!```", ""}, // a code span
		{"``` a`b", ""},
		{"``", ""},
		{"text ```", ""},
	} {
		if got := mdFenceOpen(c.line); got != c.want {
			t.Errorf("mdFenceOpen(%q) = %q, want %q", c.line, got, c.want)
		}
	}
	if !mdFenceCloses("`````", "````") || mdFenceCloses("```", "````") || mdFenceCloses("~~~", "```") || mdFenceCloses("``` x", "```") {
		t.Error("mdFenceCloses")
	}
}

// A line of inline code in triple backticks is not a fence: the lines
// after it keep their breaks and no blank line comes in (Discord: humorce).
func TestMzUserInlineTripleBackticks(t *testing.T) {
	src := "```hello world!```\nWhat is these?\nand this"
	if got, want := mzBreaks(mzBlockEnds(src)), "```hello world!```  \nWhat is these?  \nand this"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// A real fence still keeps its lines, and a shorter run inside a
	// longer fence does not close it.
	src = "````\na\n```\nb\n````\nc\nd"
	got := mzBreaks(mzBlockEnds(src))
	if want := "````\na\n```\nb\n````\nc  \nd"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if strings.Contains(mzBlockEnds("```x```\n- a\nb"), "```x```\n\n") {
		t.Fatal("blank line after a code span line")
	}
}
