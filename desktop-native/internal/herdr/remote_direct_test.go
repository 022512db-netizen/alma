package herdr

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestRemoteHostsDirectURL: the handoff window's LAN road (Discord: jym).
// With nothing remembered it is the relay, while the candidates are learned
// over it; the next window then dials the host's LAN socket. Off a local
// network, or when no LAN host answers, it is the relay again.
func TestRemoteHostsDirectURL(t *testing.T) {
	rmtShorten(t)
	code := strings.Repeat("d", 43)
	relay := newRmtFake(t, code)
	lanHost := newRmtFake(t, code)
	lanPort := lanHost.srv.Listener.Addr().(*net.TCPAddr).Port
	relay.mu.Lock()
	relay.lan = `{"port":` + strconv.Itoa(lanPort) + `,"hosts":["127.0.0.1"],"tailnet":["100.101.7.3"]}`
	relay.mu.Unlock()
	answers := true
	var probed []RemoteLan
	m := rmtHostsFor(t, relay, "0123456789abcdef", true, func(c RemoteLan, _ time.Duration) string {
		probed = append(probed, c)
		if answers && c.Port == lanPort {
			return c.Hosts[0]
		}
		return ""
	})
	origin := relay.srv.URL

	if u := m.DirectURL(origin, code); u != "" {
		t.Fatalf("nothing known yet: %q", u)
	}
	want := "ws://127.0.0.1:" + strconv.Itoa(lanPort) + "/__alma_e2e__"
	deadline := time.Now().Add(5 * time.Second)
	for {
		m.learning.Wait()
		if u := m.DirectURL(origin, code); u == want {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("never learned the LAN: %q", u)
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, c := range probed {
		if len(c.Tailnet) != 0 {
			t.Fatalf("probed the tailnet: %+v", c)
		}
	}

	answers = false
	if u := m.DirectURL(origin, code); u != "" {
		t.Fatalf("no LAN host answers: %q", u)
	}
	answers = true
	m.cfg.Network = func() RemoteNetwork { return RemoteNetwork{} }
	if u := m.DirectURL(origin, code); u != "" {
		t.Fatalf("off the LAN: %q", u)
	}
	m.learning.Wait()
}
