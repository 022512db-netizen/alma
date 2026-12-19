//go:build z3real

package app

// The PDF preview's wheel on a real engine: go test -tags z3real -run
// Z3RealPdfWheel ./internal/app (the window and web view are
// e2e_z3_real_test.go's). The window has to be on screen: a hidden page
// (a locked Mac, a Windows service session) never renders the PDF.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// apTallPDF is n pages of 300x1200 points, each saying "Page i".
func apTallPDF(n int) []byte {
	var b strings.Builder
	var offs []int
	obj := func(s string) {
		offs = append(offs, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offs), s)
	}
	b.WriteString("%PDF-1.4\n")
	kids := make([]string, n)
	for i := range n {
		kids[i] = strconv.Itoa(4+2*i) + " 0 R"
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Kids [" + strings.Join(kids, " ") + "] /Count " + strconv.Itoa(n) + " >>")
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i := range n {
		obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 1200] /Resources << /Font << /F1 3 0 R >> >> /Contents " + strconv.Itoa(5+2*i) + " 0 R >>")
		s := "BT /F1 24 Tf 20 1150 Td (Page " + strconv.Itoa(i+1) + ") Tj ET"
		obj("<< /Length " + strconv.Itoa(len(s)) + " >>\nstream\n" + s + "\nendstream")
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offs)+1, x)
	return []byte(b.String())
}

// TestZ3RealPdfWheel: the wheel scrolls a PDF page and turns pages past its
// ends; a pinch (ctrl+wheel) still zooms (Discord: sukkk, Windows).
func TestZ3RealPdfWheel(t *testing.T) {
	if z3RealView == nil {
		t.Fatal("no web view")
	}
	pdf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write(apTallPDF(3))
	}))
	t.Cleanup(pdf.Close)
	srv := (&App{}).apServe()
	if srv == nil {
		t.Fatal("no preview server")
	}
	pg := z3RealView.Page()
	if err := pg.LoadURL(srv.pageURL(apPdfDoc(srv.base, pdf.URL+"/doc.pdf", 1))); err != nil {
		t.Fatal(err)
	}
	js := func(s string) any {
		t.Helper()
		v, err := pg.Eval(s)
		if err != nil {
			t.Fatalf("%s: %v", s, err)
		}
		return v
	}
	num := func(s string) float64 {
		t.Helper()
		switch v := js(s).(type) {
		case float64:
			return v
		case int:
			return float64(v)
		case int64:
			return float64(v)
		}
		t.Fatalf("%s: not a number", s)
		return 0
	}
	const state = `document.title+'|'+document.getElementById('tl').textContent+'|'+document.getElementById('p').style.transform`
	// at waits until the page shows page n, its title says so, and its
	// render has placed it.
	at := func(n int) {
		t.Helper()
		want := "Page " + strconv.Itoa(n)
		for i := 0; i < 100; i++ {
			s, _ := pg.Eval(state)
			if str, _ := s.(string); strings.HasPrefix(str, "ap:pdf:n:"+strconv.Itoa(n)+":3|") && strings.Contains(str, want) {
				time.Sleep(150 * time.Millisecond)
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		s, _ := pg.Eval(state)
		t.Fatalf("not on page %d: %v", n, s)
	}
	y := func() float64 {
		return num(`parseFloat(document.getElementById('p').style.transform.split(',')[1])`)
	}
	near := func(what string, got, want float64) {
		t.Helper()
		if got < want-1 || got > want+1 {
			t.Fatalf("%s: y = %v, want %v", what, got, want)
		}
	}
	wheel := func(dy float64, mode int, mods string) {
		js(fmt.Sprintf(`document.getElementById('w').dispatchEvent(new WheelEvent('wheel',{deltaY:%v,deltaMode:%d,bubbles:true,cancelable:true,clientX:200,clientY:200%s}))`, dy, mode, mods))
	}
	// swipe is a touchpad gesture: steps of 10px, 10ms apart.
	swipe := func(total float64) {
		t.Helper()
		js(fmt.Sprintf(`window.__sw=0;(()=>{let n=Math.round(Math.abs(%v)/10),i=0;const f=()=>{if(i++>=n){window.__sw=1;return}document.getElementById('w').dispatchEvent(new WheelEvent('wheel',{deltaY:Math.sign(%v)*10,bubbles:true,cancelable:true}));setTimeout(f,10)};f()})()`, total, total))
		for i := 0; i < 400 && js(`window.__sw`) != float64(1); i++ {
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(300 * time.Millisecond) // the gesture ends
	}

	at(1)
	r := num(`(document.getElementById('c').offsetHeight-document.getElementById('w').clientHeight)/2`)
	if r < 100 {
		t.Fatalf("page reaches %vpx past the view; the test needs a page taller than it", r)
	}
	near("opens at the page's top", y(), r)

	// A mouse wheel: 120px a notch scrolls to the bottom, then turns.
	for range int(2*r) / 120 {
		wheel(3, 1, "")
		time.Sleep(30 * time.Millisecond)
	}
	if s := js(state).(string); !strings.HasPrefix(s, "ap:pdf:n:1:3|") {
		t.Fatalf("turned before the page's end: %s", s)
	}
	for i := 0; i < 2 && strings.HasPrefix(js(`document.title`).(string), "ap:pdf:n:1:"); i++ {
		wheel(3, 1, "")
		time.Sleep(30 * time.Millisecond)
	}
	at(2)
	near("the next page shows from its top", y(), r)
	wheel(-3, 1, "")
	at(1)
	near("the page before shows from its bottom", y(), -r)

	// A touchpad: a swipe from the edge turns one page however far it goes.
	swipe(600)
	at(2)
	near("a long swipe turns one page", y(), r)
	if num(`window.__sw`) != 1 {
		t.Fatal("swipe did not finish")
	}
	// A swipe that scrolls to the end stops there...
	swipe(2*r + 150)
	at(2)
	near("a swipe stops at the page's end", y(), -r)
	// ...and the next one turns.
	swipe(150)
	at(3)
	near("the next swipe turns", y(), r)
	swipe(-150)
	at(2)
	near("swiping back shows the page before from its bottom", y(), -r)

	// Go hands each turn back through apGo; an echo of an earlier turn
	// that lands after a later one doesn't undo it, a page Go picks does.
	wheel(1, 2, "")
	at(3)
	wheel(-1, 2, "")
	at(2)
	js(`apGo(3, 1)`) // the echo of the turn to 3, late
	time.Sleep(400 * time.Millisecond)
	at(2)
	js(`apGo(2, 1)`)
	js(`apGo(1, 1)`) // Previous, in the toolbar
	for i := 0; i < 100 && !strings.Contains(js(state).(string), "Page 1"); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if s := js(state).(string); !strings.Contains(s, "Page 1") {
		t.Fatalf("apGo(1) did not go to page 1: %s", s)
	}

	// A sideways touchpad swipe turns a page that fits the width, as a
	// book does: left for the next page, right for the one before, each
	// from its top (Discord: doubl4door).
	hswipe := func(total float64) {
		t.Helper()
		js(fmt.Sprintf(`window.__sw=0;(()=>{let n=Math.round(Math.abs(%v)/10),i=0;const f=()=>{if(i++>=n){window.__sw=1;return}document.getElementById('w').dispatchEvent(new WheelEvent('wheel',{deltaX:Math.sign(%v)*10,bubbles:true,cancelable:true}));setTimeout(f,10)};f()})()`, total, total))
		for i := 0; i < 400 && js(`window.__sw`) != float64(1); i++ {
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(300 * time.Millisecond)
	}
	hswipe(400)
	at(2)
	near("a sideways swipe shows the next page from its top", y(), r)
	hswipe(-400)
	at(1)
	near("swiping back sideways shows the page before from its top", y(), r)

	// A pinch (ctrl+wheel) zooms, as before.
	wheel(-10, 0, ",ctrlKey:true")
	for i := 0; i < 40 && !strings.HasPrefix(js(`document.title`).(string), "ap:pdf:z:"); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if s := js(`document.title`).(string); s != "ap:pdf:z:1.1" {
		t.Fatalf("pinch: title %q", s)
	}
}
