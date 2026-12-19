package app

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
)

// TestRcLoopbackForward: a remote chat's http://localhost:PORT/… loads the
// computer's PORT through its tunnel, path and query kept (Discord:
// Steven); this computer's own pages and other hosts are left alone.
func TestRcLoopbackForward(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "remote "+r.URL.RequestURI())
	}))
	defer srv.Close()
	dial := rcLoopDial
	var mu sync.Mutex
	var asked []string
	rcLoopDial = func(ctx context.Context, host, addr string) (net.Conn, error) {
		mu.Lock()
		asked = append(asked, host+" "+addr)
		mu.Unlock()
		return net.Dial("tcp", srv.Listener.Addr().String())
	}
	t.Cleanup(func() {
		rcLoopDial = dial
		rcLoopForwards.Lock()
		rcLoopForwards.m = map[string]int{}
		rcLoopForwards.Unlock()
	})

	for _, u := range []string{"https://example.com/", "about:blank", "http://192.168.1.5:3000/"} {
		if got := rcLoopbackURL("mac2", u); got != u {
			t.Fatalf("%s rewritten to %s", u, got)
		}
	}
	if got := rcLoopbackURL("", "http://localhost:3000/"); got != "http://localhost:3000/" {
		t.Fatalf("this computer's own localhost rewritten: %s", got)
	}

	in := "http://localhost:43917/site/index.html?a=1"
	got := rcLoopbackURL("mac2", in)
	p, err := url.Parse(got)
	if err != nil || p.Hostname() != "localhost" || p.RequestURI() != "/site/index.html?a=1" {
		t.Fatalf("forwarded address = %s", got)
	}
	if again := rcLoopbackURL("mac2", in); again != got {
		t.Fatalf("a second forward: %s, then %s", got, again)
	}
	resp, err := http.Get("http://127.0.0.1:" + p.Port() + p.RequestURI())
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "remote /site/index.html?a=1" {
		t.Fatalf("page = %q", body)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 1 || asked[0] != "mac2 127.0.0.1:43917" {
		t.Fatalf("tunnel asked for %v", asked)
	}
}
