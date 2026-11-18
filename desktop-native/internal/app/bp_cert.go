package app

import (
	"crypto/sha256"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// A dev server on this machine or the LAN often serves HTTPS with a
// self-signed certificate. As in T3Code #24425, the browser panel asks
// before trusting one, and a yes covers that origin (host and port) with
// that certificate until the app quits: its other pages, what they load
// and its WebSockets, never another port or a changed certificate. A
// public host's bad certificate still fails as in a browser.

type bpCertKey struct {
	origin string
	sum    [32]byte
}

type bpCertTrust struct {
	mu      sync.Mutex
	allowed map[bpCertKey]bool
	asking  map[bpCertKey]bool
}

var bpCerts = &bpCertTrust{allowed: map[bpCertKey]bool{}, asking: map[bpCertKey]bool{}}

// bpCertOrigin is e's scheme-less host:port, the port 443 when none.
func bpCertOrigin(raw, host string) string {
	port := "443"
	if u, err := url.Parse(raw); err == nil {
		if u.Hostname() != "" {
			host = u.Hostname()
		}
		if p := u.Port(); p != "" {
			port = p
		}
	}
	return net.JoinHostPort(strings.ToLower(host), port)
}

// bpLocalHost reports whether host is this machine or a private network:
// loopback and private addresses, a tailnet's (bpTailnet), localhost and
// .localhost, .local, .test, .internal, .lan and .home.arpa names.
func bpLocalHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || bpTailnet(host)
	}
	if host == "localhost" || bpTailnet(host) {
		return true
	}
	for _, s := range []string{".localhost", ".local", ".test", ".internal", ".lan", ".home.arpa"} {
		if strings.HasSuffix(host, s) {
			return true
		}
	}
	return false
}

// decide answers a certificate error at once, as the load waits on the
// main thread: true for an approved origin and certificate. Otherwise it
// returns false and, for a local host not yet being asked about, has ask
// put the question; ask calls back with the answer.
func (b *bpCertTrust) decide(e mygo.CertificateError, ask func(key bpCertKey, origin string)) bool {
	if len(e.Certificate) == 0 || !bpLocalHost(e.Host) {
		return false
	}
	key := bpCertKey{bpCertOrigin(e.URL, e.Host), sha256.Sum256(e.Certificate)}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.allowed[key] {
		return true
	}
	if !b.asking[key] {
		b.asking[key] = true
		go ask(key, key.origin)
	}
	return false
}

// answer records what was said about key.
func (b *bpCertTrust) answer(key bpCertKey, trust bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.asking, key)
	if trust {
		b.allowed[key] = true
	}
}

// bpWireCert has the tab's page ask before trusting a local server's
// certificate, and load again once it is trusted.
func (a *App) bpWireCert(t *bpTab) {
	v := t.view
	pg := v.Page()
	pg.SetCertificateErrorHandler(func(e mygo.CertificateError) bool {
		detail := e.Error
		return bpCerts.decide(e, func(key bpCertKey, origin string) {
			r, err := mygo.Dialog.Message(mygo.MessageOptions{
				Parent:  a.win,
				Type:    mygo.MessageWarning,
				Message: i18n.T("browser.certUntrusted", "{{origin}}'s certificate isn't trusted", "origin", origin),
				Detail:  strings.TrimSpace(detail + "\n\n" + i18n.T("browser.certTrustDetail", "Trust it only for a server you run, such as a local dev server. Alma trusts this certificate for this address until it quits.")),
				Buttons: []string{i18n.T("browser.certTrust", "Trust and Load"), i18n.T("common.cancel", "Cancel")},
			})
			trust := err == nil && r.Button == 0
			bpCerts.answer(key, trust)
			if trust && !v.IsDestroyed() {
				pg.Reload()
			}
		})
	})
}

// bpTailnetV4 and bpTailnetV6 are Tailscale's addresses: the CGNAT range
// 100.64.0.0/10 it hands its nodes, and its ULA prefix.
var (
	bpTailnetV4 = netip.MustParsePrefix("100.64.0.0/10")
	bpTailnetV6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

// bpTailnet reports whether host is on a tailnet: one of Tailscale's
// addresses or a MagicDNS name (*.ts.net). Neither is in public DNS or
// routed on the internet, so only this machine's own route reaches them,
// never a proxy.
func bpTailnet(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		return bpTailnetV4.Contains(ip) || bpTailnetV6.Contains(ip)
	}
	return host == "ts.net" || strings.HasSuffix(host, ".ts.net")
}
