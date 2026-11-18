package app

import (
	"testing"

	"github.com/egoist/mygo"
)

// A local server's untrusted certificate is asked about once, and a yes
// covers that origin with that certificate only (T3Code #24425).
func TestBpCertTrust(t *testing.T) {
	b := &bpCertTrust{allowed: map[bpCertKey]bool{}, asking: map[bpCertKey]bool{}}
	asked := make(chan bpCertKey, 4)
	ask := func(k bpCertKey, _ string) { asked <- k }
	cert := []byte("der-a")
	e := mygo.CertificateError{URL: "https://localhost:18443/", Host: "localhost", Certificate: cert}
	if b.decide(e, ask) {
		t.Fatal("trusted before asking")
	}
	k := <-asked
	if b.decide(e, ask) || len(asked) != 0 {
		t.Fatal("asked twice while the first question was open")
	}
	b.answer(k, true)
	if !b.decide(mygo.CertificateError{URL: "https://localhost:18443/other", Host: "localhost", Certificate: cert}, ask) {
		t.Fatal("approval didn't cover the origin")
	}
	if !b.decide(mygo.CertificateError{URL: "wss://localhost:18443/hmr", Host: "localhost", Certificate: cert}, ask) {
		t.Fatal("approval didn't cover the origin's socket")
	}
	if b.decide(mygo.CertificateError{URL: "wss://localhost:18444/hmr", Host: "localhost", Certificate: cert}, ask) {
		t.Fatal("approval leaked to another port")
	}
	<-asked
	if b.decide(mygo.CertificateError{URL: "https://localhost:18443/", Host: "localhost", Certificate: []byte("der-b")}, ask) {
		t.Fatal("approval leaked to another certificate")
	}
	<-asked
	if b.decide(mygo.CertificateError{URL: "https://example.com/", Host: "example.com", Certificate: cert}, ask) || len(asked) != 0 {
		t.Fatal("a public host was asked about")
	}
	for host, want := range map[string]bool{"127.0.0.1": true, "[::1]": true, "192.168.1.9": true, "dev.local": true, "app.localhost": true, "8.8.8.8": false, "example.com": false, "100.101.102.103": true, "[fd7a:115c:a1e0::5]": true, "nas.tail1234.ts.net": true, "100.128.0.1": false} {
		if bpLocalHost(host) != want {
			t.Errorf("bpLocalHost(%q) = %v", host, !want)
		}
	}
}

// An address typed without a scheme opens as a browser's address bar
// would: plain http for IPs, single-label and .local names and any port
// but 443, so a tailnet machine's dev server opens (Discord: soulz).
func TestBpAddress(t *testing.T) {
	for in, want := range map[string]string{
		"":                           "",
		"https://x.dev/a":            "https://x.dev/a",
		"about:blank":                "about:blank",
		"localhost:5173":             "http://localhost:5173",
		"127.0.0.1:3000/x":           "http://127.0.0.1:3000/x",
		"100.101.102.103":            "http://100.101.102.103",
		"100.101.102.103:8080/app":   "http://100.101.102.103:8080/app",
		"[fd7a:115c:a1e0::1]:3000":   "http://[fd7a:115c:a1e0::1]:3000",
		"nas:5000":                   "http://nas:5000",
		"nas.tail1234.ts.net:8080/x": "http://nas.tail1234.ts.net:8080/x",
		"nas.tail1234.ts.net":        "https://nas.tail1234.ts.net",
		"printer.local":              "http://printer.local",
		"example.com":                "https://example.com",
		"example.com:443/a":          "https://example.com:443/a",
		"example.com/search?q=1":     "https://example.com/search?q=1",
	} {
		if got := bpAddress(in); got != want {
			t.Errorf("bpAddress(%q) = %q, want %q", in, got, want)
		}
	}
}
