//go:build z3real

package app

import (
	"strings"
	"testing"
	"time"
)

// A widget streamed while morphdom is still on its way from the CDN gets its
// scripts run when the stream ends: its buttons' handlers exist (Oscar: on
// Mac, clicking a card's options did nothing).
func TestZ3RealGenuiShellScriptsWithoutMorph(t *testing.T) {
	if z3RealView == nil {
		t.Fatal("no web view")
	}
	p := z3RealView.Page()
	doc := bpgShellDoc(bpgThemeSnap{})
	const cdn = "https://cdn.jsdelivr.net/npm/morphdom@2.7.4/dist/morphdom-umd.min.js"
	if !strings.Contains(doc, cdn) {
		t.Fatal("shell no longer loads morphdom from the CDN")
	}
	// morphdom never arrives: the slow link at its worst.
	doc = strings.Replace(doc, cdn, "http://127.0.0.1:1/morphdom.js", 1)
	p.LoadHTML(doc, "")
	for i := 0; ; i++ {
		if v, _ := p.Eval("return document.readyState + (window._setContent ? ':bridge' : '')"); v == "complete:bridge" {
			break
		}
		if i == 100 {
			t.Fatal("shell did not load")
		}
		time.Sleep(100 * time.Millisecond)
	}
	html := `<div class="card"><button id="ok" onclick="pick('通过')">通过</button></div>` +
		`<script>function pick(t){ window.__picked = t; sendPrompt(t); }</script>`
	// As sync does when the stream ends.
	if _, err := p.Eval("window._setContent(" + bpgJS(html) + "); return ''"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if _, err := p.Eval("window._runScripts(); return ''"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if v, _ := p.Eval("return String(!!document.getElementById('ok'))"); v != "true" {
		t.Fatalf("the card is not on the page: %v", v)
	}
	if _, err := p.Eval("document.getElementById('ok').click(); return ''"); err != nil {
		t.Fatal(err)
	}
	if v, _ := p.Eval("return String(window.__picked)"); v != "通过" {
		t.Fatalf("the button's handler did not run: picked=%v", v)
	}
}
