package app

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// The custom CA bundle (Settings → Network → CA certificate, for corporate
// TLS-intercepting proxies), as origin's electron/services/customCa.ts and
// getCustomCa (electron/network.ts:157-186) resolve and load it: the
// herdr relay socket's proxied connection trusts it on top of the system's
// roots, as createProxyNodeAgent(proxy, ca) does.

var x3CA struct {
	sync.Mutex
	setting string // network.caCertPath, trimmed
	path    string // the bundle loaded last
	pool    *x509.CertPool
}

// x3NetChanged takes settings.network on every settings load
// (app.go loadSettings, next to fxNetSetProxy).
func (a *App) x3NetChanged(network json.RawMessage) {
	var n struct {
		CACertPath any `json:"caCertPath"`
	}
	_ = json.Unmarshal(network, &n)
	s, _ := n.CACertPath.(string)
	x3CA.Lock()
	x3CA.setting = strings.TrimSpace(s)
	x3CA.path, x3CA.pool = "", nil // reloaded at the next use, as the cache resets
	x3CA.Unlock()
	a.x3WebProxyChanged()
}

// x3ExpandTilde is customCa.ts expandTilde.
func x3ExpandTilde(p, home string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(home, p[2:])
	}
	return p
}

// x3ResolveCAPath is resolveCaCertPath: the setting first, then
// SSL_CERT_FILE, REQUESTS_CA_BUNDLE and NODE_EXTRA_CA_CERTS.
func x3ResolveCAPath(setting string, getenv func(string) string) string {
	home, _ := os.UserHomeDir()
	for _, c := range []string{setting, getenv("SSL_CERT_FILE"), getenv("REQUESTS_CA_BUNDLE"), getenv("NODE_EXTRA_CA_CERTS")} {
		if c = strings.TrimSpace(c); c != "" {
			return x3ExpandTilde(c, home)
		}
	}
	return ""
}

// x3LoadCA is loadCaBundle: the system's roots plus the bundle's
// certificates; nil (default trust, warned) for an unreadable file or one
// with no PEM certificate.
func x3LoadCA(path string) *x509.CertPool {
	pem, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(pem), "BEGIN CERTIFICATE") {
		log.Printf("[Network] failed to load custom CA bundle from %s; using default trust", path)
		return nil
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pem) {
		log.Printf("[Network] failed to load custom CA bundle from %s; using default trust", path)
		return nil
	}
	return pool
}

// x3CustomTLS is the relay socket's TLS config with the custom CA, nil
// when none is configured (the default trust).
func x3CustomTLS() *tls.Config {
	x3CA.Lock()
	defer x3CA.Unlock()
	path := x3ResolveCAPath(x3CA.setting, os.Getenv)
	if path == "" {
		x3CA.path, x3CA.pool = "", nil
		return nil
	}
	if path != x3CA.path {
		x3CA.path, x3CA.pool = path, x3LoadCA(path)
	}
	if x3CA.pool == nil {
		return nil
	}
	return &tls.Config{RootCAs: x3CA.pool}
}
