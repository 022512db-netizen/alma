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
	for host, want := range map[string]bool{"127.0.0.1": true, "[::1]": true, "192.168.1.9": true, "dev.local": true, "app.localhost": true, "8.8.8.8": false, "example.com": false} {
		if bpLocalHost(host) != want {
			t.Errorf("bpLocalHost(%q) = %v", host, !want)
		}
	}
}
