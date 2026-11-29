//go:build z3real && darwin

package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// z3WebContent counts the WebContent processes this test started and their
// resident memory (MB). WebKit's XPC services are launchd's children; the
// ones serving this process are those started after it.
func z3WebContent(t *testing.T, since time.Time) (n int, mb float64) {
	t.Helper()
	cmd := exec.Command("ps", "-axo", "pid=,rss=,lstart=,command=")
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, ln := range strings.Split(string(out), "\n") {
		// The system WebKit's (a Playwright WebKit may run beside).
		if !strings.Contains(ln, "/System/Library/Frameworks/WebKit.framework/") || !strings.Contains(ln, "com.apple.WebKit.WebContent") {
			continue
		}
		f := strings.Fields(ln)
		if len(f) < 8 {
			continue
		}
		lstart := strings.Join(f[2:7], " ")
		st, err := time.ParseInLocation("Mon Jan 2 15:04:05 2006", lstart, time.Local)
		if err != nil {
			st, err = time.ParseInLocation("Mon 2 Jan 15:04:05 2006", lstart, time.Local)
		}
		if err != nil || st.Before(since.Add(-time.Second)) {
			continue
		}
		rss, _ := strconv.Atoi(f[1])
		n++
		mb += float64(rss) / 1024
	}
	return n, mb
}

// TestZ3RealBrowserTabsSleep: browser tabs opened in seven chats, none of
// them on screen, kept seven WebContent processes for as long as the app
// ran (X: @PZzJMtKm1y73207: 7 × "Alma Web Content", 5 GB, out of
// application memory). The sweep leaves the three seen last, and none once
// they have been hidden for bpHiddenTTL.
func TestZ3RealBrowserTabsSleep(t *testing.T) {
	start := time.Now()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		// A page that holds some memory, as a real site does.
		fmt.Fprint(w, `<!doctype html><title>heavy</title><canvas id=c width=2048 height=2048></canvas>
<script>const x=document.getElementById('c').getContext('2d');x.fillStyle='#39c';x.fillRect(0,0,2048,2048);
window.big=new Array(4e6).fill(0).map((_,i)=>i);</script>`)
	}))
	defer srv.Close()

	a := New()
	a.win = z3RealWin
	onMain := func(fn func()) {
		done := make(chan struct{})
		z3RealWin.Update(func() { fn(); close(done) })
		<-done
	}
	onMain(func() { a.bpS().sessions[""] = mygo.NewEphemeralSession() })
	n0, _ := z3WebContent(t, start)

	const chats = 7
	var tabs []*bpTab
	onMain(func() {
		for i := 0; i < chats; i++ {
			w := a.bpWorkspace(fmt.Sprintf("ws-%d", i))
			tb := a.bpOpenURL(w, fmt.Sprintf("%s/?chat=%d", srv.URL, i), "user")
			tabs = append(tabs, tb)
			a.bpEnsureView(w, tb)
		}
	})
	deadline := time.Now().Add(60 * time.Second)
	for {
		ready := 0
		onMain(func() {
			for _, tb := range tabs {
				if tb.view != nil && !tb.loading {
					ready++
				}
			}
		})
		if ready == chats {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d pages loaded", ready, chats)
		}
		time.Sleep(200 * time.Millisecond)
	}
	time.Sleep(2 * time.Second)
	n1, mb1 := z3WebContent(t, start)
	t.Logf("before the sweep: %d WebContent processes (%d before any tab), %.0f MB", n1, n0, mb1)
	if n1-n0 < chats {
		t.Fatalf("%d WebContent processes for %d tabs: the test does not see one per tab", n1-n0, chats)
	}

	// Seen a minute apart, the newest a minute ago: the three newest stay.
	now := time.Now()
	onMain(func() {
		for i, tb := range tabs {
			tb.seenAt = now.Add(-time.Duration(chats-i) * time.Minute)
		}
		a.bpSleepTick()
	})
	time.Sleep(3 * time.Second)
	n2, mb2 := z3WebContent(t, start)
	t.Logf("after the sweep: %d WebContent processes, %.0f MB", n2, mb2)
	live := 0
	onMain(func() {
		for _, tb := range tabs {
			if tb.view != nil {
				live++
			}
			if tb.url == "" {
				t.Error("a slept tab lost its URL")
			}
		}
	})
	if live != bpMaxHiddenViews {
		t.Fatalf("%d tabs kept a page, want %d", live, bpMaxHiddenViews)
	}
	if n2 > n0+bpMaxHiddenViews {
		t.Fatalf("%d WebContent processes after the sweep, want at most %d", n2, n0+bpMaxHiddenViews)
	}

	// Past the TTL every hidden page goes.
	onMain(func() {
		for _, tb := range tabs {
			tb.seenAt = now.Add(-bpHiddenTTL - time.Minute)
		}
		a.bpS().sleep.next = time.Time{}
		a.bpSleepTick()
	})
	time.Sleep(3 * time.Second)
	n3, mb3 := z3WebContent(t, start)
	t.Logf("past the TTL: %d WebContent processes, %.0f MB", n3, mb3)
	if n3 > n0 {
		t.Fatalf("%d WebContent processes past the TTL, want %d", n3, n0)
	}

	// Shown again, a tab loads its page anew.
	onMain(func() {
		w := a.bpWorkspace("ws-0")
		a.bpEnsureView(w, tabs[0])
	})
	deadline = time.Now().Add(30 * time.Second)
	for {
		ok := false
		onMain(func() { ok = tabs[0].view != nil && !tabs[0].loading })
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the slept tab did not load again")
		}
		time.Sleep(200 * time.Millisecond)
	}
	u := ""
	onMain(func() { u = tabs[0].url })
	if !strings.Contains(u, "chat=0") {
		t.Fatalf("woken tab shows %q", u)
	}
}
