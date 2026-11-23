package app

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestUx40ShortCutsLongNames(t *testing.T) {
	if got := ux40Short("alma"); got != "alma" {
		t.Fatalf("short name changed: %q", got)
	}
	long := strings.Repeat("项目名字", 10)
	got := ux40Short(long)
	if utf8.RuneCountInString(got) != ux40NameMax || !strings.HasSuffix(got, "…") {
		t.Fatalf("long name: %q (%d)", got, utf8.RuneCountInString(got))
	}
}
