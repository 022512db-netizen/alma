//go:build e2e

package app

import (
	"strings"
	"testing"
	"time"
)

// Text selected in a herdr reply offers Quote, which puts it in the
// composer as a Markdown quote with the caret under it.
func testE2EHdcQuote(t *testing.T, dark bool) {
	scheme := "light"
	if dark {
		scheme = "dark"
	}
	e := hdcE2ESetup(t, dark)
	tt := e.tt
	e.until(t, "working transcript", func() bool { return tt.HasText("Keep the ledger merge-only") })
	e.idle(600 * time.Millisecond)
	const para = "Found it. The reset broadcast reuses thread_generating:false, so the sidebar treats it as a finished turn and re-sorts."
	r := e.find(t, para)
	y, end := r.Y+9, r.X+min(r.W, 260) // along the first line
	tt.Press(r.X+1, y)
	for x := r.X + 1; x < end; x += 12 {
		tt.Move(x, y)
		e.idle(16 * time.Millisecond)
	}
	tt.Move(end, y)
	tt.Release(end, y)
	e.idle(500 * time.Millisecond)
	shot(t, tt, "quote-"+scheme)
	q, ok := tt.Find("Quote")
	if !ok || q.H == 0 {
		t.Fatalf("no Quote pill over the selection: %+v", e.a.hdcSt().quote)
	}
	tt.ClickAt(q.X+q.W/2, q.Y+q.H/2)
	e.idle(500 * time.Millisecond)
	s := e.a.hdcSt()
	d := s.draft(s.key)
	// A passage of the agent's reply is a cite card over the composer
	// (hdc_cite.go), sent as a Markdown quote in front of the text.
	if len(d.cites) != 1 || !strings.HasPrefix(d.cites[0].ct.Text, "Found it.") || d.text != "" {
		t.Errorf("draft cites %+v text %q, want the first line's selection cited", d.cites, d.text)
	}
	if s.quote.open { // (the card's label reads "Quote: …")
		t.Error("the pill stayed after quoting")
	}
	tt.Type("why?")
	e.idle(300 * time.Millisecond)
	if d.text != "why?" {
		t.Errorf("typed after quoting: %q (composer not focused?)", d.text)
	}
	shot(t, tt, "quote-composer-"+scheme)
}

func TestE2EHdcQuoteLight(t *testing.T) { testE2EHdcQuote(t, false) }
func TestE2EHdcQuoteDark(t *testing.T)  { testE2EHdcQuote(t, true) }
