package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestHdcCiteSendFormat(t *testing.T) {
	if got, want := hdcCiteSend("first line\nsecond", "  why?  "), "> first line\n> second\n\nwhy?"; got != want {
		t.Fatalf("send = %q, want %q", got, want)
	}
	if got, want := hdcCiteSend("only this", ""), "> only this"; got != want {
		t.Fatalf("send without text = %q, want %q", got, want)
	}
	q, rest, ok := hdcCiteSplit(hdcCiteSend("first line\nsecond", "why?\n\nmore"))
	if !ok || q != "first line\nsecond" || rest != "why?\n\nmore" {
		t.Fatalf("split = %q %q %v", q, rest, ok)
	}
	if _, _, ok := hdcCiteSplit("no quote here\n> later"); ok {
		t.Fatal("a message not opening with a quote is not a cite")
	}
}

// Several cites (X: @9Xiaorun80689): each Quote adds one, the same
// showing once; they go out as consecutive quotes and read back as such.
func TestHdcCitesSeveral(t *testing.T) {
	d := &hdcDraft{}
	a := &hdcCite{ct: msgCite{MessageID: "a1", Text: "first point"}}
	b := &hdcCite{ct: msgCite{MessageID: "a1", Text: "second\npoint"}}
	d.addCite(a)
	d.addCite(b)
	d.addCite(&hdcCite{ct: msgCite{MessageID: "a1", Text: "first point"}})
	if len(d.cites) != 2 || d.cites[0] != a || d.cites[1] != b || a.id == b.id {
		t.Fatalf("cites = %+v, want a then b, the repeat dropped", d.cites)
	}
	msg := hdcCitesSend(d.cites, " what about both? ")
	if want := "> first point\n\n> second\n> point\n\nwhat about both?"; msg != want {
		t.Fatalf("send = %q, want %q", msg, want)
	}
	qs, rest, ok := hdcCiteSplitAll(msg)
	if !ok || len(qs) != 2 || qs[0] != "first point" || qs[1] != "second\npoint" || rest != "what about both?" {
		t.Fatalf("split = %q %q %v", qs, rest, ok)
	}
	if got := hdcCitesSend(d.cites, ""); got != "> first point\n\n> second\n> point" {
		t.Fatalf("send without text = %q", got)
	}
	if qs, rest, _ := hdcCiteSplitAll(hdcCitesSend(d.cites, "")); len(qs) != 2 || rest != "" {
		t.Fatalf("split without text = %q %q", qs, rest)
	}
	if _, _, ok := hdcCiteSplitAll("no quote\n\n> later"); ok {
		t.Fatal("a message not opening with a quote has no cites")
	}
	d.dropCite(a)
	if len(d.cites) != 1 || d.cites[0] != b {
		t.Fatalf("after dropping a: %+v", d.cites)
	}
}

func hdcCiteItems() []herdr.ChatItem {
	return []herdr.ChatItem{
		{ID: "u0", Kind: herdr.KindUser, Text: "Run the tests."},
		{ID: "a0", Kind: herdr.KindAssistant, Text: "Ran **all** tests in `Chat.test.tsx`. The reset path passes.\n\nThe reset path passes again after the retry."},
		{ID: "u1", Kind: herdr.KindUser, Text: hdcCiteSend("all tests in Chat.test.tsx", "which ones?")},
		{ID: "a1", Kind: herdr.KindAssistant, Text: "Fourteen."},
		{ID: "u2", Kind: herdr.KindUser, Text: hdcCiteSend("nothing like this was said", "hm")},
	}
}

func TestHdcCiteRenderFromText(t *testing.T) {
	items := hdcCiteItems()
	quote, _, ok := hdcCiteSplit(items[2].Text)
	if !ok {
		t.Fatal("u1 is a cite")
	}
	idx, occ, ok := hdcCiteLocate(items, 2, quote, nil)
	if !ok || items[idx].ID != "a0" || occ != 0 {
		t.Fatalf("locate = %d %d %v, want a0", idx, occ, ok)
	}
	pre, suf := hdcCiteContext(items[idx].Text, quote, occ)
	if pre != "Ran " || suf != ". The reset path passes." {
		t.Fatalf("context = %q / %q", pre, suf)
	}
	// After a restart nothing is remembered: the card still comes from text.
	ps := &hdcPaneSt{citeItems: items}
	h := (&App{}).hdcCiteHitFor(ps, &items[2], quote)
	if !h.listed || h.ct.MessageID != "a0" {
		t.Fatalf("hit = %+v", h)
	}
	// A quote found nowhere: a plain card, no jump.
	q2, _, _ := hdcCiteSplit(items[4].Text)
	h2 := (&App{}).hdcCiteHitFor(ps, &items[4], q2)
	if h2.listed || h2.ct.MessageID != "" || h2.ct.Text != q2 {
		t.Fatalf("unfound hit = %+v", h2)
	}
	// Only replies before the message count.
	if _, _, ok := hdcCiteLocate(items, 1, quote, nil); ok {
		t.Fatal("a reply after the message is not its source")
	}
}

func TestHdcCiteDuplicatePassage(t *testing.T) {
	items := hdcCiteItems()
	src := items[1].Text
	q := hdcCiteQuoteNorm("The reset path passes")
	// The second paragraph's showing: what precedes it in its paragraph is
	// nothing, what follows is " again after the retry."
	if occ := hdcCiteOcc(src, q, "", " again after the retry.", -1); occ != 1 {
		t.Fatalf("second showing = %d, want 1", occ)
	}
	if occ := hdcCiteOcc(src, q, "Ran all tests in Chat.test.tsx. ", "", -1); occ != 0 {
		t.Fatalf("first showing = %d, want 0", occ)
	}
	// From a selection's parts, as the Quote pill hands them over.
	ps := &hdcPaneSt{citeItems: items, citeRects: map[string]ui.Rect{"a0": {X: 0, Y: 0, W: 400, H: 120}}}
	para := "The reset path passes again after the retry."
	cs := (&App{}).hdcCiteFromSel(ps, "The reset path passes", []ui.SelectedText{{Text: para, Start: 0, End: 21}}, ui.Rect{X: 10, Y: 80, W: 200, H: 20})
	if cs == nil || cs.ct.MessageID != "a0" || cs.occ != 1 {
		t.Fatalf("cite = %+v", cs)
	}
	if cs.ct.Suffix != " again after the retry." || cs.ct.Prefix != "" {
		t.Fatalf("context = %q / %q", cs.ct.Prefix, cs.ct.Suffix)
	}
	// Sent, the window remembers the showing; the card picks it again.
	hdcCiteSent(ps, cs)
	items = append(items, herdr.ChatItem{ID: "u3", Kind: herdr.KindUser, Text: hdcCiteSend(cs.ct.Text, "and this?")})
	ps.citeItems = items
	h := (&App{}).hdcCiteHitFor(ps, &items[len(items)-1], cs.ct.Text)
	if !h.listed || h.ct.MessageID != "a0" || h.occ != 1 {
		t.Fatalf("hit = %+v", h)
	}
	// Selection in your own message cites that user message; selection
	// outside any user/assistant message returns nil.
	if ucs := (&App{}).hdcCiteFromSel(ps, "which ones", nil, ui.Rect{}); ucs == nil || ucs.ct.MessageID != "u1" {
		t.Fatalf("user message cite = %+v, want u1", ucs)
	}
	if (&App{}).hdcCiteFromSel(ps, "text from a tool output not in any message", nil, ui.Rect{}) != nil {
		t.Fatal("text outside user/assistant messages should not cite")
	}
}

func TestHdcCiteJumpTarget(t *testing.T) {
	// The mark counts the showings through the reply's paragraphs, as the
	// Markdown hands them over, and takes the cite's one.
	q := hdcCiteQuoteNorm("The reset path passes")
	paras := []string{"Ran all tests in Chat.test.tsx. The reset path passes.", "The reset path passes again after the retry."}
	seen := 0
	var got [][3]int
	for i, p := range paras {
		if s, e, ok := hdcCiteMarkAt(p, q, 1, &seen); ok {
			got = append(got, [3]int{i, s, e})
		}
	}
	if len(got) != 1 || got[0] != [3]int{1, 0, 21} {
		t.Fatalf("mark = %v, want paragraph 1 [0,21)", got)
	}
	// The jump flags the source and stops following the bottom.
	ps := &hdcPaneSt{following: true}
	(&App{}).hdcCiteJump(ps, msgCite{MessageID: "a0", Text: "The reset path passes"}, 1)
	if ps.citeFlash == nil || ps.citeFlash.id != "a0" || ps.citeFlash.occ != 1 || ps.following {
		t.Fatalf("flash = %+v following=%v", ps.citeFlash, ps.following)
	}
}

func TestHdcCiteCutQuote(t *testing.T) {
	long := ""
	for range 30 {
		long += "word "
	}
	items := []herdr.ChatItem{{ID: "a", Kind: herdr.KindAssistant, Text: "Start " + long + "end."}}
	cut := []rune("Start " + long)
	quote := string(cut[:100]) + "…"
	if idx, _, ok := hdcCiteLocate(items, 1, quote, nil); !ok || idx != 0 {
		t.Fatal("a cut quote is found by its head")
	}
}

func TestHdcCiteDuplicateParagraph(t *testing.T) {
	// A whole paragraph said twice: nothing around it tells them apart,
	// where the selection is down the reply does.
	src := "Added coverage.\n\nAll 14 tests pass.\n\nThen I reran it with the retry on, and a cold cache, and the slow runner too.\n\nAll 14 tests pass."
	q := hdcCiteQuoteNorm("All 14 tests pass.")
	if occ := hdcCiteOcc(src, q, "", "", .9); occ != 1 {
		t.Fatalf("lower showing = %d, want 1", occ)
	}
	if occ := hdcCiteOcc(src, q, "", "", .2); occ != 0 {
		t.Fatalf("upper showing = %d, want 0", occ)
	}
	items := []herdr.ChatItem{{ID: "a", Kind: herdr.KindAssistant, Text: src}}
	ps := &hdcPaneSt{citeItems: items, citeRects: map[string]ui.Rect{"a": {Y: 100, W: 600, H: 200}}}
	cs := (&App{}).hdcCiteFromSel(ps, "All 14 tests pass.", []ui.SelectedText{{Text: "All 14 tests pass.", Start: 0, End: 18}}, ui.Rect{Y: 280, W: 120, H: 18})
	if cs == nil || cs.occ != 1 || cs.ct.Text != "All 14 tests pass." {
		t.Fatalf("cite = %+v", cs)
	}
}
