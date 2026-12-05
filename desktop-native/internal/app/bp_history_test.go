package app

import (
	"testing"
	"time"
)

func TestBpHistoryMatch(t *testing.T) {
	list := []bpVisit{
		{URL: "https://github.com/yetone/alma/pulls", Title: "Pull requests"},
		{URL: "https://www.google.com/", Title: "Google"},
		{URL: "http://localhost:5173/", Title: "Vite App"},
		{URL: "https://news.ycombinator.com/", Title: "Hacker News"},
		{URL: "https://github.com/", Title: "GitHub"},
	}
	urls := func(vs []bpVisit) (out []string) {
		for _, v := range vs {
			out = append(out, v.URL)
		}
		return out
	}
	// Focused on the page shown: the newest others.
	if got := urls(bpHistoryMatch(list, "https://www.google.com/", "https://www.google.com/")); len(got) != 4 || got[0] != list[0].URL {
		t.Fatalf("recent = %v", got)
	}
	// An address typed bare matches with its scheme and www. left off,
	// address prefixes before title or middle matches.
	if got := urls(bpHistoryMatch(list, "goo", "")); len(got) != 1 || got[0] != "https://www.google.com/" {
		t.Fatalf("goo = %v", got)
	}
	if got := urls(bpHistoryMatch(list, "git", "")); len(got) != 2 || got[0] != list[0].URL || got[1] != "https://github.com/" {
		t.Fatalf("git = %v", got)
	}
	if got := urls(bpHistoryMatch(list, "hacker", "")); len(got) != 1 || got[0] != "https://news.ycombinator.com/" {
		t.Fatalf("hacker = %v", got)
	}
	if got := urls(bpHistoryMatch(list, "localhost", "")); len(got) != 1 {
		t.Fatalf("localhost = %v", got)
	}
	// What is typed in full is not offered back.
	if got := urls(bpHistoryMatch(list, "github.com", "")); len(got) != 1 || got[0] != list[0].URL {
		t.Fatalf("github.com = %v", got)
	}
}

func TestBpHistoryNote(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", t.TempDir()+"/prefs.json")
	h := &bpHistoryState{loaded: true}
	now := time.Unix(1000, 0)
	h.note("https://a.example/", "", now)
	h.title("https://a.example/", "A")
	h.note("https://b.example/", "", now)
	h.note("about:blank", "", now)
	h.note("data:text/html,x", "", now)
	h.note("https://a.example/", "", now) // back to a: to the front, title kept
	if len(h.list) != 2 || h.list[0].URL != "https://a.example/" || h.list[0].Title != "A" {
		t.Fatalf("list = %+v", h.list)
	}
	for i := 0; i < bpHistoryMax+10; i++ {
		h.note("https://x.example/"+itoa(i), "", now)
	}
	if len(h.list) != bpHistoryMax {
		t.Fatalf("kept %d", len(h.list))
	}
	h.rows = append([]bpVisit{}, h.list[:3]...)
	h.sel = 2
	h.forget(h.list[2].URL)
	if len(h.rows) != 2 || h.sel != 1 || len(h.list) != bpHistoryMax-1 {
		t.Fatalf("forget: rows %d sel %d list %d", len(h.rows), h.sel, len(h.list))
	}
}
