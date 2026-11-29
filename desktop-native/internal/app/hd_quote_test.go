package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// A file quote reaches a herdr agent as a Markdown quote that ends with
// where it is from; the chat reads it back as a cite (hdcCiteSplit).
func TestHdQuoteSend(t *testing.T) {
	q := &tkQuote{filePath: "skills/hard-labor/SKILL.md", content: "  indented line\r\nsecond\n", start: 158, end: 159}
	want := ">   indented line\n> second\n>\n> — skills/hard-labor/SKILL.md:158-159\n\nwhy?"
	if got := hdQuoteSend(q, "  why?  "); got != want {
		t.Errorf("hdQuoteSend = %q, want %q", got, want)
	}
	if got, want := hdQuoteSend(&tkQuote{filePath: "a.md", content: "x", start: 3, end: 3}, ""), "> x\n>\n> — a.md:3"; got != want {
		t.Errorf("no text: %q, want %q", got, want)
	}
	quote, rest, ok := hdcCiteSplit(hdQuoteSend(q, "why?"))
	if !ok || rest != "why?" || quote != "indented line\nsecond\n\n— skills/hard-labor/SKILL.md:158-159" {
		t.Errorf("hdcCiteSplit = %q, %q, %v", quote, rest, ok)
	}
	if got := hdQuoteRefName("skills/hard-labor/SKILL.md", 158, 160); got != "SKILL.md L158-160" {
		t.Errorf("ref name %q", got)
	}
	if got := hdQuoteRefName("NOTES.md", 5, 5); got != "NOTES.md L5" {
		t.Errorf("ref name %q", got)
	}
}

// Off the herdr page there is no herdr composer to land in: the popup's
// actions keep going to Alma's own.
func TestHdQuoteDraftOffHerdr(t *testing.T) {
	a := New()
	defer a.Close()
	a.current = "thread-1"
	if d := a.hdQuoteDraft(); d != nil {
		t.Errorf("a thread's dock gave a herdr draft")
	}
}

// On the herdr page every Alma composer sink — the terminal's Quote in
// Chat (tkSetQuote), a selection action (msgQuickSend), Add as reference
// for text (msgScratchText) and the browser's references (bpScratch) —
// lands in the selected pane's composer, and none reaches Alma's.
func TestHdQuoteSinks(t *testing.T) {
	a := New()
	defer a.Close()
	a.current, a.cv.page = "", "/agents"
	sel := &hdcSel{HostID: "local", HostName: "This Mac", Pane: herdr.ChatPane{ID: "p2", Cwd: t.TempDir(), Agent: "claude"}}
	hdcTestSelect = func(*App) *hdcSel { return sel }
	t.Cleanup(func() { hdcTestSelect = nil })
	d := a.hdQuoteDraft()
	if d == nil {
		t.Fatal("no herdr composer on the herdr page")
	}
	if d != a.hdcSt().draft("local:p2") {
		t.Fatal("the dock's composer is not the selected pane's")
	}

	a.tkSetQuote(&tkQuote{filePath: "Terminal", content: "panic: boom", start: 1, end: 1})
	if a.tk.quote != nil || d.quote == nil || d.quote.content != "panic: boom" || !d.focus {
		t.Fatalf("terminal quote: alma %+v, herdr %+v", a.tk.quote, d.quote)
	}

	a.msgScratchText("plain words", "")
	if d.quote == nil || d.quote.content != "plain words" || d.quote.filePath != "" {
		t.Fatalf("text reference: %+v", d.quote)
	}
	if got := hdQuoteSend(d.quote, "ok"); got != "> plain words\n\nok" {
		t.Errorf("a passage from no file sends %q", got)
	}

	a.bpScratch(api.BpScratchInput{Kind: "text", Payload: bzPayload("text", "Ship it.", "url", "https://e.x/a", "title", "Notes")})
	if d.quote == nil || d.quote.content != "Ship it." || d.quote.filePath != "Notes — https://e.x/a" {
		t.Fatalf("browser text: %+v", d.quote)
	}
	a.bpScratch(api.BpScratchInput{Kind: "image", Payload: map[string]any{"url": "https://e.x/i/cat.png?s=1"}})
	a.bpScratch(api.BpScratchInput{Kind: "web", Label: "Docs", Payload: map[string]any{"url": "https://e.x/docs", "title": "Docs", "text": "long page"}})
	a.bpScratch(api.BpScratchInput{Kind: "image", Payload: map[string]any{"url": "https://e.x/i/cat.png?s=1"}}) // once
	if len(d.atts) != 2 || d.atts[0].path != "https://e.x/i/cat.png?s=1" || d.atts[0].name != "cat.png" ||
		d.atts[1].path != "https://e.x/docs" || d.atts[1].name != "Docs" {
		t.Fatalf("browser links: %+v %+v", d.atts[0], d.atts)
	}

	// With a draft under way, a selection action goes under it.
	d.text = "first"
	a.msgQuickSend("", "Explain:\n\nx")
	if d.text != "first\nExplain:\n\nx" {
		t.Errorf("selection action: %q", d.text)
	}
	if a.draft[""] != "" || a.tk.quote != nil {
		t.Errorf("Alma's composer was written: %q %+v", a.draft[""], a.tk.quote)
	}
}
