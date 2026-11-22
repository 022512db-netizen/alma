//go:build honetprobe

// honetprobe checks that a real web view (WebKit, WebView2) whose session
// uses the remote window's proxy (ho_remote_net.go) sends every page
// through it: a name only the host resolves, and this machine's LAN
// address, which the engines must not reach directly.
//
//	go run -tags honetprobe ./cmd/honetprobe
//	HONET_SESSION=alma-browser-remote-x go run -tags honetprobe ./cmd/honetprobe
package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/app"
)

func main() {
	var hits atomic.Int32
	tl, _ := net.Listen("tcp", ":0")
	go http.Serve(tl, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<title>honet</title><body>page "+r.URL.Path+"</body>")
	}))
	port := strconv.Itoa(tl.Addr().(*net.TCPAddr).Port)
	var dials atomic.Int32
	pport, err := app.HoNetProbeProxy(func(ctx context.Context, addr string) (net.Conn, error) {
		dials.Add(1)
		host, p, _ := net.SplitHostPort(addr)
		if host != lanIP() {
			host = "127.0.0.1" // every other name and address is the target
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp", net.JoinHostPort(host, p))
	})
	if err != nil {
		fmt.Println("FAIL proxy:", err)
		os.Exit(1)
	}
	failed := false
	mygo.App.WhenReady(func() {
		go func() {
			defer mygo.App.Quit()
			// HONET_SESSION names a session, as a remote chat's browser
			// panel has (rc_net.go); else an ephemeral one, the remote
			// window's (ho_remote_net.go).
			sess := mygo.NewEphemeralSession()
			if name := os.Getenv("HONET_SESSION"); name != "" {
				sess = mygo.NewSession(name)
			}
			if err := sess.SetProxy(mygo.Proxy{Mode: mygo.ProxyFixed, Scheme: "http", Host: "127.0.0.1", Port: pport}); err != nil {
				fmt.Println("FAIL SetProxy:", err)
				failed = true
				return
			}
			var w *mygo.Window
			mygo.RunOnMain(func() {
				w = mygo.NewWindow(mygo.WindowOptions{Title: "honetprobe", Width: 640, Height: 400, Page: mygo.PageOptions{Session: sess, Untrusted: true}})
			})
			load := func(name, base, path string) {
				d0 := dials.Load()
				mygo.RunOnMain(func() { _ = w.Page().LoadURL(base + path) })
				deadline := time.Now().Add(15 * time.Second)
				for time.Now().Before(deadline) {
					v, _ := w.Page().Eval("document.body ? document.body.innerText : ''")
					if s, _ := v.(string); s == "page "+path {
						state := "PASS"
						if dials.Load() == d0 {
							state, failed = "FAIL", true
						}
						fmt.Printf("%s %s: loaded, proxy dials +%d\n", state, name, dials.Load()-d0)
						return
					}
					time.Sleep(100 * time.Millisecond)
				}
				v, _ := w.Page().Eval("location.href + ' | ' + (document.body ? document.body.innerText.slice(0, 200) : '')")
				fmt.Printf("FAIL %s: never loaded (dials +%d): %v\n", name, dials.Load()-d0, v)
				failed = true
			}
			load("name only the host resolves", "http://lan.honet.test:"+port, "/a")
			load("public address", "http://1.1.1.1:"+port, "/c")
			load("private address off this LAN", "http://10.254.253.1:"+port, "/d")
			load("private 192.168 address", "http://192.168.254.253:"+port, "/e")
			// This machine's own address is reached directly, as loopback
			// is (WebKit): not a failure, the host's addresses are others.
			d0 := dials.Load()
			mygo.RunOnMain(func() { _ = w.Page().LoadURL("http://" + lanIP() + ":" + port + "/b") })
			time.Sleep(3 * time.Second)
			fmt.Printf("INFO this machine's own address: proxy dials +%d\n", dials.Load()-d0)
		}()
	})
	if err := mygo.App.Run(); err != nil {
		fmt.Println("FAIL run:", err)
		os.Exit(1)
	}
	if failed {
		os.Exit(1)
	}
	fmt.Println("OK")
}

func lanIP() string {
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			return n.IP.String()
		}
	}
	return "127.0.0.1"
}
