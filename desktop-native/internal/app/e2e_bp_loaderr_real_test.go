//go:build z3real

package app

import (
	"net"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// A refused connection on a real engine: WKWebView reports it before the
// page commits, and the error page then says why, its address bar
// keeping the URL (the page itself is about:blank).
func TestZ3RealLoadErrorPage(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close() // nothing listens there now
	u := "http://127.0.0.1:" + strconv.Itoa(port) + "/"
	pg := z3RealView.Page()
	got := make(chan *mygo.LoadError, 4)
	off := pg.OnDidFailLoad(func(e *mygo.LoadError) { got <- e })
	defer off()
	go func() { _ = pg.LoadURL(u) }()
	var e *mygo.LoadError
	select {
	case e = <-got:
	case <-time.After(20 * time.Second):
		t.Fatal("no load failure reported")
	}
	committed := pg.URL()
	t.Logf("failed %s: %q (%d); page at %q", e.URL, e.Description, e.Code, committed)
	if e.URL != u {
		t.Errorf("failed URL %q, want %q", e.URL, u)
	}
	if want := runtime.GOOS == "darwin"; bpOwnErrorPage(runtime.GOOS, e, committed) != want {
		t.Fatalf("bpOwnErrorPage = %v, want %v", !want, want)
	}
	if runtime.GOOS != "darwin" {
		return
	}
	done := make(chan struct{}, 4)
	off2 := pg.OnDidFinishLoad(func() { done <- struct{}{} })
	defer off2()
	pg.LoadHTML(bpLoadErrHTML(e), "")
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("error page didn't load")
	}
	h1, err := pg.Eval(`document.querySelector('h1').textContent + ' | ' + document.querySelector('.why').textContent + ' | ' + document.querySelector('.url').textContent`)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("error page: %v", h1)
	if s, _ := h1.(string); s == "" || !strings.Contains(s, u) || !strings.Contains(s, strconv.Itoa(e.Code)) {
		t.Errorf("error page says %q", s)
	}
	// Try Again loads the address afresh: it fails again, as a new load.
	go func() { _, _ = pg.Eval(`document.getElementById('retry').click()`) }()
	select {
	case e2 := <-got:
		if e2.URL != u {
			t.Errorf("retry failed at %q", e2.URL)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Try Again didn't load the address")
	}
}
