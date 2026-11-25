package app

// openRemoteHandoffWindow (electron/remoteHandoffWindow.ts): the
// connected renderer (out/renderer/connected.html) in its own window, on
// an ephemeral session, as an untrusted page. It gets no Go bindings, opens
// no windows, navigates nowhere and never reaches this computer's loopback
// services; closing it drops its cookies, storage and cache (the host's
// work goes on). The renderer's own E2E bridge tunnels its fetches and
// WebSockets to the host over the relay.
//
// Electron also intercepts the partition's native http(s) loads (<img>,
// <audio>, PDF iframes, download links) of the E2E sentinel and of
// host-produced loopback /api/ URLs, and serves them through a main-process
// RelayE2EClient. mygo cannot handle http(s), so hoPreload does it in the
// page: such URLs are fetched through the bridge (window.fetch) and swapped
// for blob: URLs, and loopback loads that would reach this machine are
// blocked by content rules.

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo"
)

const (
	hoScheme = "alma-handoff"
	hoTitle  = "Alma — Project handoff"
)

var (
	hoProtoMu  sync.Mutex
	hoProtoDir string // the renderer directory the scheme serves
	hoProtoErr error
	hoProtoSet bool
)

// hoRendererDir finds the Electron renderer build holding connected.html:
// ALMA_CONNECTED_DIR; the packaged app's Resources/renderer (or
// Resources/app/out/renderer); out/renderer of a checkout above the
// working directory.
func hoRendererDir() (string, error) {
	if v := strings.TrimSpace(os.Getenv("ALMA_CONNECTED_DIR")); v != "" && hoHasPage(v) {
		return v, nil
	}
	exe, _ := os.Executable()
	if d := HandoffPageInBundle(exe); d != "" {
		return d, nil
	}
	wd, _ := os.Getwd()
	for d := wd; ; d = filepath.Dir(d) {
		if r := filepath.Join(d, "out", "renderer"); hoHasPage(r) {
			return r, nil
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	return "", errors.New("The project handoff page (connected.html) is missing from this build of Alma.")
}

func hoHasPage(d string) bool {
	st, err := os.Stat(filepath.Join(d, "connected.html"))
	return err == nil && !st.IsDir()
}

// HandoffPageInBundle is the directory holding connected.html in the app
// whose executable is exe, or "" (almapack stages it there:
// cmd/almapack/stage_connected.go; --self-test checks it).
func HandoffPageInBundle(exe string) string {
	dir := filepath.Dir(exe)
	for _, d := range []string{
		filepath.Join(dir, "..", "Resources", "renderer"),
		filepath.Join(dir, "..", "Resources", "app", "out", "renderer"),
		filepath.Join(dir, "renderer"),
		filepath.Join(dir, "resources", "renderer"),
	} {
		if hoHasPage(d) {
			return d
		}
	}
	return ""
}

// hoServe serves the renderer directory read-only, and nothing else.
func hoServe(w http.ResponseWriter, r *http.Request) {
	hoProtoMu.Lock()
	dir := hoProtoDir
	hoProtoMu.Unlock()
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p := path.Clean("/" + r.URL.Path)
	if p == "/" {
		p = "/connected.html"
	}
	f := filepath.Join(dir, filepath.FromSlash(p))
	if dir == "" || !strings.HasPrefix(f, filepath.Clean(dir)+string(filepath.Separator)) {
		http.NotFound(w, r)
		return
	}
	if st, err := os.Stat(f); err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, f)
}

// hoEnsureScheme registers alma-handoff:// once, before the first handoff
// window is created.
func hoEnsureScheme() error {
	dir, err := hoRendererDir()
	if err != nil {
		return err
	}
	hoProtoMu.Lock()
	defer hoProtoMu.Unlock()
	hoProtoDir = dir
	if !hoProtoSet {
		hoProtoErr = mygo.Protocol.HandleFunc(hoScheme, hoServe)
		hoProtoSet = true
	}
	return hoProtoErr
}

// hoRules blocks the page's loads of this computer's loopback services
// (Electron answers them 403), except a loopback relay the link names.
func hoRules(p hoPairing) string {
	var rules []string
	for _, scheme := range []string{"https?", "wss?"} {
		for _, host := range []string{`localhost`, `127\\.0\\.0\\.1`, `\\[::1\\]`} {
			rules = append(rules, fmt.Sprintf(`{"trigger":{"url-filter":"^%s://%s[:/]"},"action":{"type":"block"}}`, scheme, host))
		}
	}
	if strings.HasPrefix(p.relayOrigin, "http://") {
		rest := strings.TrimPrefix(p.relayOrigin, "http://")
		hostPort, _, _ := strings.Cut(rest, "/")
		esc := strings.NewReplacer(`.`, `\\.`, `[`, `\\[`, `]`, `\\]`).Replace(hostPort)
		for _, scheme := range []string{"http", "ws"} {
			rules = append(rules, fmt.Sprintf(`{"trigger":{"url-filter":"^%s://%s/"},"action":{"type":"ignore-previous-rules"}}`, scheme, esc))
		}
	}
	return "[" + strings.Join(rules, ",") + "]"
}

// hoOpen is openRemoteHandoffWindow: it reports nil once the page loaded
// (after which a remembered link may be saved), or why it did not. done
// runs on the UI loop.
func (a *App) hoOpen(link string, done func(err error)) {
	fail := func(err error) { a.update(func() { done(err) }) }
	p, ok := hoParsePairing(link)
	if !ok {
		fail(errors.New("Use an end-to-end encrypted Alma pairing link from your own host (Remote Access settings)."))
		return
	}
	if a.win == nil {
		fail(errors.New("Alma's main window is not ready."))
		return
	}
	go func() {
		if err := hoEnsureScheme(); err != nil {
			fail(err)
			return
		}
		// The host's direct road (LAN, then tailnet), as the sidebar's
		// herdr host takes it and Settings → Network leaves it on
		// (Discord: jym): the relay only when none answers. With the
		// relay switched off and no direct answer the window says so;
		// it went through the relay anyway, slowly, against the setting.
		direct, err := hdmRemote().DirectRoad(p.relayOrigin, p.code)
		if err != nil {
			fail(err)
			return
		}
		p.direct = direct
		sum := strings.NewReplacer("-", "", "_", "").Replace(p.code)
		rules, err := mygo.CompileContentRules("alma-handoff-"+sum[:12], hoRules(p))
		if err != nil {
			fail(err)
			return
		}
		a.win.Update(func() { a.hoCreate(p, rules, done) })
	}()
}

// hoCreate makes the window on the main thread.
func (a *App) hoCreate(p hoPairing, rules *mygo.ContentRules, done func(err error)) {
	page := hoScheme + "://localhost/connected.html"
	sess := mygo.NewEphemeralSession()
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:           hoTitle,
		Width:           1280,
		Height:          860,
		MinWidth:        800,
		MinHeight:       600,
		AutoHideMenuBar: true,
		Hidden:          true,
		Page: mygo.PageOptions{
			PreloadScript: hoPreload + c3HoPreload + hoIMEPreload, // c3_handoff.go: CSS url(), srcset, detached media
			Session:       sess,
			Untrusted:     true,
			ContentRules:  []*mygo.ContentRules{rules},
		},
	})
	a.gd1HostWindowCreated(p.code, w) // gd1_launch.go: a remembered host's title, tracking
	var once sync.Once
	finish := func(err error) { once.Do(func() { a.update(func() { done(err) }) }) }
	pg := w.Page()
	pg.SetWindowOpenHandler(func(r mygo.WindowOpenRequest) *mygo.WindowOptions {
		// No window opens here; a web link the user clicked opens in this
		// computer's browser, as a link in this computer's chat does (the
		// page's in-app browser has no <webview> to show it: Discord:
		// _hyvex_a).
		// Its link to browse through the host opens a window whose
		// pages go out from the host (ho_remote_net.go).
		if page, ok := hoNetTarget(r); ok {
			a.hoOpenThroughHost(p, page)
			return nil
		}
		if hoOpensOutside(r) {
			go func() { _ = mygo.Shell.OpenExternal(r.URL) }()
		}
		return nil
	})
	pg.OnWillNavigate(func(e *mygo.NavigateEvent) {
		// will-navigate is always prevented; a fragment change of the page
		// itself is not a navigation there.
		u, _, _ := strings.Cut(e.URL, "#")
		if u != page {
			e.PreventDefault()
		}
	})
	pg.OnWillDownload(func(e *mygo.DownloadEvent) {
		// Electron's default: ask where to save on this computer.
		dst, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: w, DefaultPath: e.Path, CreateDirectories: true})
		if err != nil || dst == "" {
			e.PreventDefault()
			return
		}
		e.Path = dst
	})
	w.OnReadyToShow(func() { w.Show() })
	pg.OnDidFinishLoad(func() {
		w.Show()
		finish(nil)
	})
	pg.OnDidFailLoad(func(err *mygo.LoadError) {
		w.Close()
		finish(err)
	})
	w.OnClosed(func() {
		finish(errors.New("The project handoff window was closed before it loaded."))
		go func() { _ = sess.ClearData(mygo.SiteDataAll) }()
	})
	if err := pg.LoadURL(page + "#" + hoHash(p)); err != nil {
		w.Close()
		finish(err)
	}
}

// hoPreload runs before connected.html's scripts. It keeps the native
// fetch for the E2E bridge to capture, then makes every later
// window.fetch route host-produced loopback /api/ URLs through the tunnel,
// and turns media and download links of the tunnel into blob: URLs.
const hoPreload = `(() => {
  const SENT = 'https://alma-e2e.local';
  const LOOP = /^https?:\/\/(localhost|127\.0\.0\.1|\[::1\])(:\d+)?\/api\//i;
  const nativeFetch = window.fetch;
  let current = nativeFetch;
  const wrapped = new WeakMap();
  const tunnelURL = s => { const u = new URL(s); return SENT + u.pathname + u.search; };
  const rewrite = input => {
    try {
      if (typeof input === 'string' && LOOP.test(input)) return tunnelURL(input);
      if (input instanceof URL && LOOP.test(input.href)) return tunnelURL(input.href);
      if (input instanceof Request && LOOP.test(input.url)) return new Request(tunnelURL(input.url), input);
    } catch (_) {}
    return input;
  };
  Object.defineProperty(window, 'fetch', {
    configurable: true,
    enumerable: true,
    get() {
      if (current === nativeFetch) return nativeFetch;
      let w = wrapped.get(current);
      if (!w) {
        const f = current;
        w = function (input, init) { return f.call(this, rewrite(input), init); };
        wrapped.set(f, w);
      }
      return w;
    },
    set(v) { current = v; },
  });
  const isTunnel = s => typeof s === 'string' && (s.startsWith(SENT + '/') || LOOP.test(s));
  const blobs = new Map();
  const toBlob = s => {
    let p = blobs.get(s);
    if (!p) {
      p = window.fetch(s).then(r => { if (!r.ok) throw new Error('HTTP ' + r.status); return r.blob(); }).then(b => URL.createObjectURL(b));
      blobs.set(s, p);
      p.catch(() => blobs.delete(s));
    }
    return p;
  };
  const ATTRS = ['src', 'poster', 'data', 'href'];
  const fix = el => {
    if (!(el instanceof Element)) return;
    for (const a of ATTRS) {
      if (a === 'href' && el.localName !== 'link' && el.localName !== 'image') continue;
      const v = el.getAttribute(a);
      if (!isTunnel(v)) continue;
      toBlob(v).then(u => { if (el.getAttribute(a) === v) el.setAttribute(a, u); }, () => {});
    }
  };
  const scan = n => {
    if (!(n instanceof Element)) return;
    fix(n);
    n.querySelectorAll('[src],[poster],object[data],link[href],image[href]').forEach(fix);
  };
  const start = () => {
    new MutationObserver(records => {
      for (const r of records) {
        if (r.type === 'attributes') fix(r.target);
        else r.addedNodes.forEach(scan);
      }
    }).observe(document.documentElement, { subtree: true, childList: true, attributes: true, attributeFilter: ATTRS });
    scan(document.documentElement);
  };
  if (document.documentElement) start();
  else document.addEventListener('readystatechange', start, { once: true });
  // <a download> of a tunnel URL: download its bytes to this computer.
  document.addEventListener('click', e => {
    const a = e.target instanceof Element ? e.target.closest('a[href][download]') : null;
    if (!a || !isTunnel(a.getAttribute('href'))) return;
    e.preventDefault();
    const href = a.getAttribute('href');
    const name = a.getAttribute('download') || decodeURIComponent(new URL(href).pathname.split('/').pop() || 'download');
    toBlob(href).then(u => {
      const t = document.createElement('a');
      t.href = u;
      t.download = name;
      document.body.appendChild(t);
      t.click();
      t.remove();
    }, () => {});
  }, true);
})();`

// hoIMEPreload keeps the key that ends an input method's composition the
// input method's. WebKit (the handoff window on macOS and Linux) ends the
// composition before it dispatches that key: the Return that picks a
// pinyin candidate reaches the page as a keydown of Enter with isComposing
// false, and the renderer's composer, which looks only at isComposing
// (Chromium sets it there), took it for Send. That keydown still carries
// keyCode 229, the input method's; it goes no further than the window, so
// no handler of the page acts on it. The input method's own handling of
// the key (its default action) is untouched.
const hoIMEPreload = `
;(() => {
  const ENDS = new Set(['Enter', 'NumpadEnter', 'Escape', 'Tab']);
  window.addEventListener('keydown', e => {
    if (e.keyCode === 229 && !e.isComposing && (ENDS.has(e.code) || ENDS.has(e.key))) e.stopImmediatePropagation();
  }, true);
})();`

// hoOpensOutside reports whether a window the handoff page asked for is a
// web link the user clicked, to open in this computer's browser: http(s)
// only, never a script's own pop-up, another scheme, or this computer's
// loopback services (the host's localhost is not this one's).
func hoOpensOutside(r mygo.WindowOpenRequest) bool {
	if !r.UserInitiated {
		return false
	}
	u, err := url.Parse(r.URL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	h := strings.ToLower(u.Hostname())
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return false
	}
	if ip := net.ParseIP(h); ip != nil && (ip.IsLoopback() || ip.IsUnspecified()) {
		return false
	}
	return true
}
