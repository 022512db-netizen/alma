package herdr

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestRemoteHostsDirectURL: the handoff window's direct road (Discord:
// jym). With nothing remembered it is the relay, while the candidates are
// learned over it; the next window then dials the host's LAN socket, or
// its tailnet address when no LAN host answers, as the sidebar's herdr
// tunnel does. It keeps to the roads Settings → Network leaves on, and
// leaves out a tailnet that tunnel found slower than the relay here.
func TestRemoteHostsDirectURL(t *testing.T) {
	rmtShorten(t)
	code := strings.Repeat("d", 43)
	relay := newRmtFake(t, code)
	lanHost := newRmtFake(t, code)
	lanPort := lanHost.srv.Listener.Addr().(*net.TCPAddr).Port
	relay.mu.Lock()
	relay.lan = `{"port":` + strconv.Itoa(lanPort) + `,"hosts":["127.0.0.1"],"tailnet":["100.101.7.3"]}`
	relay.mu.Unlock()
	lanAnswers, tailnetAnswers := true, false
	var probed []RemoteLan
	m := rmtHostsFor(t, relay, "0123456789abcdef", true, func(c RemoteLan, _ time.Duration) string {
		probed = append(probed, c)
		if c.Port != lanPort {
			return ""
		}
		if lanAnswers && len(c.Hosts) > 0 {
			return c.Hosts[0]
		}
		if tailnetAnswers && len(c.Tailnet) > 0 {
			return c.Tailnet[0]
		}
		return ""
	})
	var routes RemoteRoutes
	m.cfg.Routes = func() RemoteRoutes { return routes }
	origin := relay.srv.URL

	if u := m.DirectURL(origin, code); u != "" {
		t.Fatalf("nothing known yet: %q", u)
	}
	lan := "ws://127.0.0.1:" + strconv.Itoa(lanPort) + "/__alma_e2e__"
	tailnet := "ws://100.101.7.3:" + strconv.Itoa(lanPort) + "/__alma_e2e__"
	deadline := time.Now().Add(5 * time.Second)
	for {
		m.learning.Wait()
		if u := m.DirectURL(origin, code); u == lan {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("never learned the LAN: %q", u)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// No LAN host answers: the tailnet, which the herdr tunnel takes too
	// (before, the window went to the relay).
	lanAnswers, tailnetAnswers = false, true
	probed = nil
	if u := m.DirectURL(origin, code); u != tailnet {
		t.Fatalf("tailnet: %q", u)
	}
	if len(probed) != 1 || len(probed[0].Tailnet) != 1 {
		t.Fatalf("the tailnet was not probed: %+v", probed)
	}

	// Tailscale switched off in Settings → Network: the relay.
	routes = RemoteRoutes{NoTailnet: true}
	if u := m.DirectURL(origin, code); u != "" {
		t.Fatalf("tailnet switched off: %q", u)
	}
	m.learning.Wait()
	// The LAN switched off: the tailnet even when a LAN host answers.
	lanAnswers = true
	routes = RemoteRoutes{NoLan: true}
	if u := m.DirectURL(origin, code); u != tailnet {
		t.Fatalf("LAN switched off: %q", u)
	}
	// Both direct roads off: the relay, nothing probed.
	routes = RemoteRoutes{NoLan: true, NoTailnet: true}
	probed = nil
	if u := m.DirectURL(origin, code); u != "" || len(probed) != 0 {
		t.Fatalf("direct roads off: %q %+v", u, probed)
	}
	m.learning.Wait()
	routes = RemoteRoutes{}

	// The sidebar's tunnel found the tailnet slower than the relay here:
	// the relay, unless the relay is switched off.
	lanAnswers = false
	tun := NewRemoteTunnel(RemoteTunnelDeps{})
	tun.candKey = RemoteCandidateKey(code)
	tun.tailnetSlow["lan-a"] = time.Now()
	m.mu.Lock()
	m.tunnels["slow"] = tun
	m.mu.Unlock()
	if u := m.DirectURL(origin, code); u != "" {
		t.Fatalf("tailnet slower than the relay: %q", u)
	}
	m.learning.Wait()
	routes = RemoteRoutes{NoRelay: true}
	if u := m.DirectURL(origin, code); u != tailnet {
		t.Fatalf("relay off, slow tailnet: %q", u)
	}
	m.mu.Lock()
	delete(m.tunnels, "slow")
	m.mu.Unlock()

	// Off a local network: the relay; with the relay off, direct anyway.
	lanAnswers = true
	m.cfg.Network = func() RemoteNetwork { return RemoteNetwork{Key: "cafe"} }
	if u := m.DirectURL(origin, code); u != lan {
		t.Fatalf("relay off, off the LAN: %q", u)
	}
	routes = RemoteRoutes{}
	if u := m.DirectURL(origin, code); u != "" {
		t.Fatalf("off the LAN: %q", u)
	}
	lanAnswers, tailnetAnswers = false, false
	m.learning.Wait()
}
