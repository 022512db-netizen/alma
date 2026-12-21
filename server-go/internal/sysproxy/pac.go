package sysproxy

// A PAC file (macOS "Automatic Proxy Configuration", Windows' AutoConfigURL,
// Linux's auto_proxy) is evaluated where the system has a JavaScript engine
// Alma can reach without one of its own: macOS's JavaScriptCore through
// osascript (pac_darwin.go). Clash, Surge and the like set one in their PAC
// mode, and "Follow system proxy" went direct under it and timed out
// (Discord: TheSiren). Elsewhere, or when the script cannot be fetched or
// run, the manual proxies are used as before.

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// EvalPAC runs script's FindProxyForURL(url, host) for each target
// ({url, host}) and returns its answers in order.
type EvalPAC func(ctx context.Context, script string, targets [][2]string) ([]string, error)

// evalPAC is this OS's evaluator, nil where there is none.
var evalPAC EvalPAC

type pacHit struct {
	uri string
	ok  bool
	at  time.Time
}

// pacKey is what the script is asked about: scheme://host[:port]/, as
// Chromium strips an https URL's path before the script sees it; one
// answer then serves every request to the host.
func pacKey(target string) (key, host string, ok bool) {
	u, err := url.Parse(target)
	if err != nil || u.Hostname() == "" {
		return "", "", false
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "ws":
		scheme = "http"
	case "wss":
		scheme = "https"
	}
	host = strings.ToLower(u.Hostname())
	return scheme + "://" + strings.ToLower(u.Host) + "/", host, true
}

// ParsePACResult reads FindProxyForURL's answer ("PROXY h:p; SOCKS5 h:p;
// DIRECT"): the first entry Alma can use, "" for DIRECT. ok is false when
// nothing in it is usable (an empty or broken answer).
func ParsePACResult(s string) (uri string, ok bool) {
	for _, e := range strings.Split(s, ";") {
		f := strings.Fields(e)
		if len(f) == 0 {
			continue
		}
		kind := strings.ToUpper(f[0])
		if kind == "DIRECT" {
			return "", true
		}
		if len(f) < 2 {
			continue
		}
		var scheme string
		switch kind {
		case "PROXY", "HTTP":
			scheme = "http"
		case "HTTPS":
			scheme = "https"
		case "SOCKS", "SOCKS4", "SOCKS5":
			scheme = "socks5"
		default:
			continue
		}
		if p := ParseProxy(scheme+"://"+f[1], scheme); p != nil {
			return p.URI(), true
		}
	}
	return "", false
}

// fetchPAC reads the script: straight from the network (a PAC URL is not
// itself proxied), or from disk for a file: URL.
func fetchPAC(ctx context.Context, raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if u.Scheme == "file" {
		b, err := os.ReadFile(u.Path)
		return string(b), err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("PAC %s: HTTP %d", raw, res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	return string(b), err
}

// pac is the PAC file's proxy for target; ok false sends the caller to the
// manual proxies (no evaluator, the script unreachable or broken).
func (r *Resolver) pac(ctx context.Context, pacURL, target string) (string, bool) {
	eval := r.PAC
	if eval == nil {
		eval = evalPAC
	}
	if eval == nil {
		return "", false
	}
	key, host, ok := pacKey(target)
	if !ok {
		return "", false
	}
	if implicit(host) {
		return "", true
	}
	now, ttl := r.clock()
	r.pacMu.Lock()
	if r.pacURL != pacURL || now.Sub(r.pacAt) >= ttl {
		fetch := r.FetchPAC
		if fetch == nil {
			fetch = fetchPAC
		}
		script, err := fetch(ctx, pacURL)
		if err != nil || strings.TrimSpace(script) == "" {
			r.pacNote(fmt.Sprintf("unreadable (%v): its manual proxies are used", err))
			script = ""
		}
		r.pacURL, r.pacAt, r.pacScript, r.pacHits = pacURL, now, script, map[string]pacHit{}
	}
	script := r.pacScript
	if h, ok := r.pacHits[key]; ok && now.Sub(h.at) < ttl {
		r.pacMu.Unlock()
		return h.uri, h.ok
	}
	r.pacMu.Unlock()
	if script == "" {
		return "", false
	}
	ectx, cancel := context.WithTimeout(ctx, 10*time.Second)
	out, err := eval(ectx, script, [][2]string{{key, host}})
	cancel()
	hit := pacHit{at: now}
	if err == nil && len(out) == 1 {
		hit.uri, hit.ok = ParsePACResult(out[0])
	}
	if !hit.ok {
		r.pacNote(fmt.Sprintf("answered %q (%v) for %s: its manual proxies are used", strings.Join(out, ","), err, host))
	}
	r.pacMu.Lock()
	if r.pacScript == script && r.pacHits != nil {
		r.pacHits[key] = hit
	}
	r.pacMu.Unlock()
	return hit.uri, hit.ok
}

// pacNote logs a PAC trouble once until it changes.
func (r *Resolver) pacNote(s string) {
	r.noteMu.Lock()
	defer r.noteMu.Unlock()
	if s != r.pacLogged {
		log.Printf("[sysproxy] the PAC file is %s", s)
		r.pacLogged = s
	}
}
