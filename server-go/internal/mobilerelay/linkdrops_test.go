package mobilerelay

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The phone's report reads as one line per drop, cause first, so the Mac's
// log tells a relay close from a network change or a heartbeat timeout.
func TestLinkDropLines(t *testing.T) {
	v, err := jsonx.Parse([]byte(`{"device":"iPad16,3","drops":[
		{"at":"2026-11-26T07:39:20.120Z","cause":"heartbeat","route":"relay","lived":312.4,"network":"cellular","detail":"no pong to two pings"},
		{"at":"2026-11-26T07:41:02.000Z","cause":"server-closed","route":"relay","network":"wifi","detail":"close 1012 Desktop reconnected"},
		{"cause":""},
		"junk"
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	lines := LinkDropLines(v.(*jsonx.Object))
	if len(lines) != 2 {
		t.Fatalf("lines = %q", lines)
	}
	want := "phone link drop (iPad16,3) at 2026-11-26T07:39:20.120Z: heartbeat on relay, up 312.4s, cellular — no pong to two pings"
	if lines[0] != want {
		t.Fatalf("line 0 = %q\nwant     %q", lines[0], want)
	}
	if !strings.Contains(lines[1], ": server-closed on relay") || !strings.HasSuffix(lines[1], "— close 1012 Desktop reconnected") {
		t.Fatalf("line 1 = %q", lines[1])
	}
}

// A phone's strings stay one bounded line each.
func TestLinkDropLinesClip(t *testing.T) {
	v, _ := jsonx.Parse([]byte(`{"drops":[{"cause":"socket-error","detail":"a\nb\r\nc ` + strings.Repeat("x", 400) + `"}]}`))
	lines := LinkDropLines(v.(*jsonx.Object))
	if len(lines) != 1 || strings.ContainsAny(lines[0], "\r\n") || len([]rune(lines[0])) > 400 {
		t.Fatalf("lines = %q", lines)
	}
}
