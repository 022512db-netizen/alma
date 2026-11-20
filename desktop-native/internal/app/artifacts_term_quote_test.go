package app

import "testing"

// A run's error goes from the dock's terminal to the composer as a quote:
// the selection when there is one, else the screen (Discord).
func TestTermChatQuote(t *testing.T) {
	ss := &artTermSession{name: "npm run deploy", vt: newVT(40, 6)}
	if ss.chatQuote() != nil {
		t.Fatal("a blank screen quoted")
	}
	ss.vt.Write([]byte("$ npm run deploy\r\nError: missing token   \r\n"))
	q := ss.chatQuote()
	if q == nil || q.content != "$ npm run deploy\nError: missing token" || q.start != 1 || q.end != 2 {
		t.Fatalf("screen quote %+v", q)
	}
	if q.filePath != "Terminal · npm run deploy" {
		t.Errorf("named %q", q.filePath)
	}
	top := ss.vt.ViewTop()
	ss.sel = artTermSel{on: true, a: [2]int{top + 1, 0}, b: [2]int{top + 1, 6}}
	if q = ss.chatQuote(); q == nil || q.content != "Error:" || q.end != 1 {
		t.Fatalf("selection quote %+v", q)
	}
	got := tkFormatQuote(q, "fix it")
	if m, rest := msgParseQuote(got); m == nil || m.content != "Error:" || rest != "fix it" {
		t.Fatalf("quote does not read back: %q", got)
	}
}
