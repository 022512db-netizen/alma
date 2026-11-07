//go:build z4probe

// z4probe drives a real web view (WebKit, WebView2) of a browser session
// through Settings → Network's proxy changes, as the app applies them
// (x3WebProxyChanged → z4PageProxy), and checks each page load took the
// route the setting names, without reloading the app:
//
//	go run -tags z4probe ./cmd/z4probe
//
// MYGO_TEST_LEGACY_STORE_PROXY=1 takes macOS 13's way on a newer macOS.
package main

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/app"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func main() {
	if os.Getenv("Z4_PROBE") == "inpage" {
		inpage()
		return
	}
	if os.Getenv("Z4_PROBE") == "inspect" {
		inspect()
		return
	}
	var targetHits atomic.Int32
	tl, _ := net.Listen("tcp", ":0")
	go http.Serve(tl, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		if os.Getenv("Z4_VERBOSE") == "1" {
			fmt.Printf("  target %s %s from %s via %q\n", r.Method, r.URL.Path, r.RemoteAddr, r.Header.Get("Via"))
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<title>z4</title><body>page "+r.URL.Path+"</body>")
	}))
	// A name of no address: the engines reach private addresses directly
	// whatever the proxy, so the page asks for z4target.test, which the
	// proxies and the forwarder's direct route map to the target.
	name := "z4target.test"
	app.Z4ProbeHosts(map[string]string{name: "127.0.0.1"})
	if runtime.GOOS == "linux" {
		// WebKitGTK goes direct itself (no forwarder to map the name) and
		// sends private addresses through the proxy.
		name = lanIP()
	}
	target := "http://" + net.JoinHostPort(name, strconv.Itoa(tl.Addr().(*net.TCPAddr).Port))
	hp, hpHits := httpProxy("u", "p")
	sp, spHits := socks5("su", "sp")

	failed := false
	mygo.App.WhenReady(func() {
		go func() {
			defer mygo.App.Quit()
			sess := mygo.NewSession("z4probe")
			set := func(s herdr.RemoteProxySettings) {
				if err := app.Z4ProbeSetProxy(sess, s); err != nil {
					fmt.Println("SetProxy:", err)
				}
			}
			set(herdr.RemoteProxySettings{})
			w := mygo.NewWindow(mygo.WindowOptions{Title: "z4probe", Width: 640, Height: 400, Page: mygo.PageOptions{Session: sess}})
			app.Z4ProbeAuth(w.Page())
			load := func(name, path string) string {
				before := targetHits.Load()
				w.Page().LoadURL(target + path)
				deadline := time.Now().Add(15 * time.Second)
				for time.Now().Before(deadline) {
					v, _ := w.Page().Eval("document.body ? document.body.innerText : ''")
					if s, _ := v.(string); s == "page "+path {
						return s
					}
					time.Sleep(100 * time.Millisecond)
				}
				v, err := w.Page().Eval("location.href + ' | ' + (document.body ? document.body.innerText.slice(0, 200) : '')")
				fmt.Printf("FAIL %s: %s never loaded (target hits %d→%d): %v %v\n", name, path, before, targetHits.Load(), v, err)
				failed = true
				return ""
			}
			step := func(name, path string, s herdr.RemoteProxySettings, wantHP, wantSP int32, viaFwd bool) {
				set(s)
				h0, s0, f0 := hpHits.Load(), spHits.Load(), app.Z4ProbeForwarded()
				load(name, path)
				h1, s1, f1 := hpHits.Load(), spHits.Load(), app.Z4ProbeForwarded()
				ok := h1-h0 >= wantHP && s1-s0 >= wantSP && (wantHP > 0 || h1 == h0) && (wantSP > 0 || s1 == s0)
				if viaFwd && f1 == f0 {
					ok = false
				}
				state := "PASS"
				if !ok {
					state, failed = "FAIL", true
				}
				fmt.Printf("%s %s: http proxy +%d, socks +%d, forwarder +%d, target %d\n", state, name, h1-h0, s1-s0, f1-f0, targetHits.Load())
			}
			ph, pp, _ := net.SplitHostPort(hp)
			pport, _ := strconv.Atoi(pp)
			sh, spp, _ := net.SplitHostPort(sp)
			sport, _ := strconv.Atoi(spp)
			legacy := !mygo.SessionProxyLive()
			fmt.Println("live:", !legacy)
			direct := herdr.RemoteProxySettings{}
			viaFwd := runtime.GOOS != "linux"
			step("off (direct)", "/a", direct, 0, 0, viaFwd)
			step("http proxy, signed in", "/b", herdr.RemoteProxySettings{Enabled: true, Type: "http", Host: ph, Port: pport, Username: "u", Password: "p"}, 1, 0, viaFwd)
			step("socks5, signed in", "/c", herdr.RemoteProxySettings{Enabled: true, Type: "socks5", Host: sh, Port: sport, Username: "su", Password: "sp"}, 0, 1, viaFwd)
			step("off again", "/d", direct, 0, 0, viaFwd)
			// Direct again (and the system's settings, direct on a test
			// machine): the route didn't change, so the page may keep its
			// connection.
			step("enabled, no host (direct)", "/e", herdr.RemoteProxySettings{Enabled: true, Type: "http"}, 0, 0, false)
			step("system", "/f", herdr.RemoteProxySettings{Enabled: true, Type: "system"}, 0, 0, false)
			step("http proxy again", "/g", herdr.RemoteProxySettings{Enabled: true, Type: "https", Host: ph, Port: pport, Username: "u", Password: "p"}, 1, 0, viaFwd)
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

func httpProxy(user, pw string) (string, *atomic.Int32) {
	hits := &atomic.Int32{}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pw))
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if os.Getenv("Z4_VERBOSE") == "1" {
			fmt.Printf("  http proxy %s %s auth=%v\n", r.Method, r.Host, r.Header.Get("Proxy-Authorization") != "")
		}
		if r.Header.Get("Proxy-Authorization") != want {
			w.Header().Set("Proxy-Authenticate", `Basic realm="z4"`)
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		hits.Add(1)
		if r.Method == http.MethodConnect {
			up, err := net.Dial("tcp", mapAddr(r.Host))
			if err != nil {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Write([]byte("HTTP/1.1 200 OK\r\n\r\n"))
			go func() { io.Copy(up, c); up.Close() }()
			io.Copy(c, up)
			c.Close()
			return
		}
		r.RequestURI = ""
		r.Header.Del("Proxy-Authorization")
		r.URL.Host = mapAddr(r.URL.Host)
		resp, err := http.DefaultTransport.RoundTrip(r)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, vs := range resp.Header {
			w.Header()[k] = vs
		}
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
	}))
	return ln.Addr().String(), hits
}

func socks5(user, pw string) (string, *atomic.Int32) {
	hits := &atomic.Int32{}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				h := make([]byte, 2)
				io.ReadFull(r, h)
				m := make([]byte, h[1])
				io.ReadFull(r, m)
				if !strings.ContainsRune(string(m), 2) {
					c.Write([]byte{5, 0xff})
					return
				}
				c.Write([]byte{5, 2})
				io.ReadFull(r, h)
				u := make([]byte, h[1])
				io.ReadFull(r, u)
				n, _ := r.ReadByte()
				p := make([]byte, n)
				io.ReadFull(r, p)
				if string(u) != user || string(p) != pw {
					c.Write([]byte{1, 1})
					return
				}
				c.Write([]byte{1, 0})
				head := make([]byte, 4)
				io.ReadFull(r, head)
				var host string
				switch head[3] {
				case 1:
					b := make([]byte, 4)
					io.ReadFull(r, b)
					host = net.IP(b).String()
				case 3:
					l, _ := r.ReadByte()
					b := make([]byte, l)
					io.ReadFull(r, b)
					host = string(b)
				case 4:
					b := make([]byte, 16)
					io.ReadFull(r, b)
					host = net.IP(b).String()
				}
				pb := make([]byte, 2)
				io.ReadFull(r, pb)
				up, err := net.Dial("tcp", mapAddr(net.JoinHostPort(host, strconv.Itoa(int(pb[0])<<8|int(pb[1])))))
				if err != nil {
					c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
					return
				}
				hits.Add(1)
				c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
				go func() { io.Copy(up, r); up.Close() }()
				io.Copy(c, up)
			}(c)
		}
	}()
	return ln.Addr().String(), hits
}

// mapAddr is the target's name mapped to its address.
func mapAddr(addr string) string {
	if h, p, err := net.SplitHostPort(addr); err == nil && h == "z4target.test" {
		return net.JoinHostPort("127.0.0.1", p)
	}
	return addr
}

// lanIP is an IPv4 address of this machine that isn't loopback.
func lanIP() string {
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() {
			return n.IP.String()
		}
	}
	return "127.0.0.1"
}

// inspect checks element inspect's matched rules of a page whose sheet is
// another origin's (no CORS), and of the sheet that one @imports: the
// rule, its sheet's URL and line, as Electron's CDP gives them.
func inspect() {
	css := map[string]string{
		"/cdn.css":  "@import \"more.css\";\nbody { margin: 0 }\n\n.box {\n  color: rgb(1, 2, 3);\n}\n#x.box { padding: 4px }\n",
		"/more.css": "@import \"cdn.css\";\n.box { border-top: 2px solid red }\n",
	}
	cl, _ := net.Listen("tcp", "127.0.0.1:0")
	go http.Serve(cl, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		io.WriteString(w, css[r.URL.Path])
	}))
	sheet := "http://localhost:" + strconv.Itoa(cl.Addr().(*net.TCPAddr).Port) + "/cdn.css"
	more := "http://localhost:" + strconv.Itoa(cl.Addr().(*net.TCPAddr).Port) + "/more.css"
	pl, _ := net.Listen("tcp", "127.0.0.1:0")
	go http.Serve(pl, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<link rel="stylesheet" href="`+sheet+`"><style>p { margin: 1px }</style><p id="x" class="box">hi</p>`)
	}))
	page := "http://127.0.0.1:" + strconv.Itoa(pl.Addr().(*net.TCPAddr).Port) + "/"
	failed := false
	mygo.App.WhenReady(func() {
		go func() {
			defer mygo.App.Quit()
			w := mygo.NewWindow(mygo.WindowOptions{Title: "z4probe", Width: 640, Height: 400})
			w.Page().LoadURL(page)
			for i := 0; i < 100; i++ {
				v, _ := w.Page().Eval("getComputedStyle(document.getElementById('x')).color")
				if v == "rgb(1, 2, 3)" {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			blocked, _ := w.Page().Eval("(() => { try { document.styleSheets[0].cssRules; return false } catch { return true } })()")
			w.Page().Eval("window.__almaIabInspectPickedEls = [document.getElementById('x')]; 1")
			r, err := app.Z4ProbeProvenance(w.Page(), 0, page)
			fmt.Println("sheet blocked:", blocked)
			fmt.Println("provenance:", r, err)
			s, _ := r.(string)
			for _, want := range []string{
				`"selector":".box","source":"` + more + `:2","cssText":"border-top: 2px solid red"`,
				`"selector":".box","source":"` + sheet + `:4","cssText":"color: rgb(1, 2, 3);"`,
				`"selector":"#x.box","source":"` + sheet + `:7"`,
				`"selector":"p","source":"` + page + `:1"`,
			} {
				if !strings.Contains(s, want) {
					fmt.Println("FAIL missing", want)
					failed = true
				}
			}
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

// inpage checks the web view reports pushState, replaceState and #hash as
// in-page navigations (c4_browser.go's address bar and arrows follow them)
// and not as new pages, with CanGoBack after a push.
func inpage() {
	pl, _ := net.Listen("tcp", "127.0.0.1:0")
	go http.Serve(pl, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<p>spa</p>`)
	}))
	page := "http://127.0.0.1:" + strconv.Itoa(pl.Addr().(*net.TCPAddr).Port) + "/"
	failed := false
	mygo.App.WhenReady(func() {
		go func() {
			defer mygo.App.Quit()
			w := mygo.NewWindow(mygo.WindowOptions{Title: "z4probe", Width: 640, Height: 400})
			pg := w.Page()
			inPage := make(chan string, 16)
			var full atomic.Int32
			app.Z4OnInPageNav(pg, func(u string) { inPage <- u }, nil) // as c4_browser.go sees them
			pg.OnDidNavigate(func(string) { full.Add(1) })
			pg.LoadURL(page)
			for i := 0; i < 100; i++ {
				if v, _ := pg.Eval("document.readyState"); v == "complete" {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			time.Sleep(300 * time.Millisecond)
			base := full.Load()
			for _, c := range []struct{ js, want string }{
				{"history.pushState({}, '', '/a'); 1", page + "a"},
				{"history.replaceState({}, '', '/b'); 1", page + "b"},
				{"location.hash = 'h'; 1", page + "b#h"},
			} {
				pg.Eval(c.js)
				// Once per navigation, as Electron: x1 everywhere.
				got, n := "", 0
				for wait := 3 * time.Second; ; wait = 500 * time.Millisecond {
					select {
					case got = <-inPage:
						n++
						continue
					case <-time.After(wait):
					}
					break
				}
				state := "PASS"
				if got != c.want || n != 1 {
					state, failed = "FAIL", true
				}
				fmt.Printf("%s %s -> %q x%d (want %q)\n", state, c.js, got, n, c.want)
			}
			if n := full.Load() - base; n != 0 {
				fmt.Println("FAIL full navigations:", n)
				failed = true
			}
			if !pg.CanGoBack() {
				fmt.Println("FAIL CanGoBack after pushState")
				failed = true
			}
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
