package app

import (
	"strings"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestMobileRelayProbeHints(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	probe := func(connect, first, rtt float64, version string) *api.MobileRelayProbe {
		r := &api.MobileRelayProbe{}
		r.Relay = &struct {
			Host        string   `json:"host"`
			OK          bool     `json:"ok"`
			Error       string   `json:"error"`
			DNSMs       *float64 `json:"dnsMs"`
			ConnectMs   *float64 `json:"connectMs"`
			TLSMs       *float64 `json:"tlsMs"`
			FirstByteMs *float64 `json:"firstByteMs"`
			TotalMs     *float64 `json:"totalMs"`
			Version     string   `json:"version"`
			Edition     string   `json:"edition"`
		}{Host: "relay.example.com", OK: true, ConnectMs: f(connect), FirstByteMs: f(first), Version: version}
		r.Tunnel = &struct {
			State string   `json:"state"`
			RTTMs *float64 `json:"rttMs"`
			Error string   `json:"error"`
		}{State: "connected", RTTMs: f(rtt)}
		return r
	}
	has := func(hints []string, sub string) bool {
		for _, h := range hints {
			if strings.Contains(h, sub) {
				return true
			}
		}
		return false
	}
	if h := mobileRelayProbeHints(probe(20, 40, 30, "1.5.2")); len(h) != 1 || !has(h, "bandwidth") {
		t.Errorf("fast relay: %q", h)
	}
	if h := mobileRelayProbeHints(probe(200, 420, 210, "1.5.2")); !has(h, "far from") || has(h, "to answer") || has(h, "bandwidth") {
		t.Errorf("far relay: %q", h)
	}
	if h := mobileRelayProbeHints(probe(20, 400, 30, "1.5.2")); !has(h, "to answer") {
		t.Errorf("slow relay: %q", h)
	}
	if h := mobileRelayProbeHints(probe(20, 40, 900, "1.4.0")); !has(h, "saturated") || !has(h, "1.4.0") {
		t.Errorf("busy old relay: %q", h)
	}
	for v, want := range map[string]bool{"1.4.0": true, "v1.4": true, "1.5.0": false, "2.0.0": false, "0.9": true, "dev": false} {
		if got := mrVersionBefore(v, 1, 5); got != want {
			t.Errorf("mrVersionBefore(%q) = %v", v, got)
		}
	}
}
