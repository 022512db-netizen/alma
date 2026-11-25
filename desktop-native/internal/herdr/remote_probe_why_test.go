package herdr

import (
	"context"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestRemoteProbeDiagnose (Discord: jym): with no direct answer the log
// says how each address failed, and "no route to host" for a LAN address
// on a Mac is named as Local Network privacy.
func TestRemoteProbeDiagnose(t *testing.T) {
	// A real refusal: a port that was just closed.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	w := RemoteProbeDiagnose(RemoteLan{Port: port, Hosts: []string{"127.0.0.1"}}, 500*time.Millisecond)
	if len(w.Lines) != 1 || !strings.Contains(w.Lines[0], "refused") || w.LocalNetworkDenied {
		t.Fatalf("refused: %+v", w)
	}

	// Each failure as the system reports it, the order kept.
	saved, savedOS := rmtWhyDial, rmtWhyGOOS
	t.Cleanup(func() { rmtWhyDial, rmtWhyGOOS = saved, savedOS })
	unreach := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.EHOSTUNREACH)}
	rmtWhyDial = func(ctx context.Context, _, addr string) (net.Conn, error) {
		host, _, _ := net.SplitHostPort(addr)
		switch host {
		case "mypc1.local":
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}}
		case "192.168.5.11", "10.123.102.192":
			return nil, unreach
		}
		<-ctx.Done()
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: ctx.Err()}
	}
	cands := RemoteLan{Port: 23019, Hosts: []string{"mypc1.local", "10.123.102.192", "192.168.5.11"}, Tailnet: []string{"100.90.31.80"}}
	saveT := rmtTailnetProbe
	rmtTailnetProbe = 50 * time.Millisecond
	t.Cleanup(func() { rmtTailnetProbe = saveT })

	rmtWhyGOOS = "darwin"
	w = RemoteProbeDiagnose(cands, 20*time.Millisecond)
	want := []string{"mypc1.local: name not found", "10.123.102.192: no route to host", "192.168.5.11: no route to host", "100.90.31.80: no answer in 50ms"}
	if strings.Join(w.Lines, "|") != strings.Join(want, "|") || !w.LocalNetworkDenied {
		t.Fatalf("mac: %+v", w)
	}
	// A tailnet address alone is not the LAN: no Local Network blame.
	rmtWhyDial = func(context.Context, string, string) (net.Conn, error) { return nil, unreach }
	if w := RemoteProbeDiagnose(RemoteLan{Port: 1, Tailnet: []string{"100.90.31.80"}}, 20*time.Millisecond); w.LocalNetworkDenied {
		t.Fatalf("tailnet blamed: %+v", w)
	}
	// Elsewhere "no route" is only a route.
	rmtWhyGOOS = "linux"
	if w := RemoteProbeDiagnose(cands, 20*time.Millisecond); w.LocalNetworkDenied {
		t.Fatalf("linux: %+v", w)
	}
}

// TestRemoteTunnelLocalNetworkDenied: with the relay off and macOS keeping
// Alma off the LAN, the tunnel's error says where to turn it on; the log
// carries each address's failure either way.
func TestRemoteTunnelLocalNetworkDenied(t *testing.T) {
	cands := &RemoteLan{Port: 23019, Hosts: []string{"192.168.5.11"}}
	try := func(denied, relayOff bool) (error, []string) {
		var logs []string
		tun := NewRemoteTunnel(RemoteTunnelDeps{
			MakeClient: func(directURL string, _ time.Duration, _ func(state, err string)) *RemoteClient {
				return NewRemoteClient(RemoteClientOptions{ServerURL: "http://127.0.0.1:1", Code: strings.Repeat("c", 43), DirectURL: directURL, ConnectTimeout: 50 * time.Millisecond})
			},
			Probe:          func(RemoteLan, time.Duration) string { return "" },
			Network:        func() RemoteNetwork { return RemoteNetwork{Local: true, Key: "n"} },
			LoadCandidates: func() *RemoteLan { return cands },
			SaveCandidates: func(*RemoteLan) {},
			Routes:         func() RemoteRoutes { return RemoteRoutes{NoRelay: relayOff} },
			Log:            func(m string) { logs = append(logs, m) },
			Why: func(c RemoteLan, _ time.Duration) RemoteProbeWhy {
				return RemoteProbeWhy{Lines: []string{c.Hosts[0] + ": no route to host"}, LocalNetworkDenied: denied}
			},
		})
		saved := rmtRelayRetry
		rmtRelayRetry = nil
		defer func() { rmtRelayRetry = saved }()
		err := tun.Connect()
		tun.Close()
		return err, logs
	}
	err, logs := try(true, true)
	if err == nil || err.Error() != RemoteLocalNetworkError {
		t.Fatalf("denied, relay off: %v", err)
	}
	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "route: none (host not reachable on the LAN: 192.168.5.11:23019)") ||
		!strings.Contains(joined, "route: direct checks: 192.168.5.11: no route to host (macOS Local Network privacy") {
		t.Fatalf("log: %s", joined)
	}
	if err, _ := try(false, true); err == nil || err.Error() != RemoteRelayOffError {
		t.Fatalf("not denied, relay off: %v", err)
	}
	// Relay on: the reasons come after, the relay is not held up for them.
	_, logs = try(true, false)
	if !strings.Contains(strings.Join(logs, "\n"), "route: relay (host not reachable on the LAN: 192.168.5.11:23019)") {
		t.Fatalf("relay on: %s", strings.Join(logs, "\n"))
	}
}

// TestRemoteHostsDirectRoadRelayOff: the handoff window (Settings → Remote
// Access) with the relay switched off and no direct answer is an error,
// not the relay anyway (Discord: jym: "关掉中继也能显示，只是很慢").
func TestRemoteHostsDirectRoadRelayOff(t *testing.T) {
	rmtShorten(t)
	code := strings.Repeat("e", 43)
	relay := newRmtFake(t, code)
	m := rmtHostsFor(t, relay, "0123456789abcdef", true, func(RemoteLan, time.Duration) string { return "" })
	routes := RemoteRoutes{NoRelay: true}
	m.cfg.Routes = func() RemoteRoutes { return routes }
	denied := false
	m.cfg.Why = func(c RemoteLan, _ time.Duration) RemoteProbeWhy {
		return RemoteProbeWhy{Lines: []string{"x"}, LocalNetworkDenied: denied}
	}
	// Nothing remembered and no relay to learn over.
	if u, err := m.DirectRoad(relay.srv.URL, code); u != "" || err == nil || err.Error() != RemoteRelayOffError {
		t.Fatalf("nothing known: %q %v", u, err)
	}
	m.lanMu.Lock()
	all := m.readLan()
	all[RemoteCandidateKey(code)] = []byte(`{"port":23019,"hosts":["192.168.5.11"]}`)
	m.writeLan(all)
	m.lanMu.Unlock()
	if u, err := m.DirectRoad(relay.srv.URL, code); u != "" || err == nil || err.Error() != RemoteRelayOffError {
		t.Fatalf("no answer: %q %v", u, err)
	}
	denied = true
	if u, err := m.DirectRoad(relay.srv.URL, code); u != "" || err == nil || err.Error() != RemoteLocalNetworkError {
		t.Fatalf("denied: %q %v", u, err)
	}
	// The relay on: no error, the relay is the road.
	routes = RemoteRoutes{}
	if u, err := m.DirectRoad(relay.srv.URL, code); u != "" || err != nil {
		t.Fatalf("relay on: %q %v", u, err)
	}
	m.learning.Wait()
}
