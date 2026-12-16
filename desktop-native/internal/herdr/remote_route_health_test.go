package herdr

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// rmtTailnetHosts is a host reachable through relay and, on the tailnet,
// at tailnet (two fakes of the same host); the tunnel's network is local,
// so the remembered tailnet address is probed.
func rmtTailnetHosts(t *testing.T, code, id string) (relay, tailnet *rmtFake, m *RemoteHosts) {
	relay = newRmtFake(t, code)
	tailnet = newRmtFake(t, code)
	port := tailnet.srv.Listener.Addr().String()
	port = port[strings.LastIndex(port, ":")+1:]
	lan := `{"port":` + port + `,"hosts":["192.0.2.1"],"tailnet":["127.0.0.1"]}`
	for _, h := range []*rmtFake{relay, tailnet} {
		h.mu.Lock()
		h.lan = lan
		h.mu.Unlock()
	}
	m = rmtHostsFor(t, relay, id, true, func(c RemoteLan, _ time.Duration) string {
		if len(c.Tailnet) > 0 {
			return c.Tailnet[0]
		}
		return ""
	})
	file := `{"` + RemoteCandidateKey(code) + `":` + lan + `}`
	if err := os.WriteFile(filepath.Join(m.cfg.DataDir, rmtLanFile), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	return relay, tailnet, m
}

func rmtSessions(f *rmtFake) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sessions
}

// After a restart nothing is known about the relay on this network: the
// relay is dialled beside the tailnet and the faster road is the one kept
// (Discord: pseudoyu — a 300ms+ tailnet was taken blind on every launch).
func TestRemoteTailnetRacesRelay(t *testing.T) {
	rmtShorten(t)

	// A far tailnet: the relay wins, and the tailnet is left out of the
	// direct checks for a while.
	code := strings.Repeat("a", 43)
	const id = "0123456789abcd01"
	relay, tailnet, m := rmtTailnetHosts(t, code, id)
	tailnet.mu.Lock()
	tailnet.helloDelay = 400 * time.Millisecond
	tailnet.mu.Unlock()
	if err := m.Connect(id); err != nil {
		t.Fatal(err)
	}
	st := rmtWaitStatus(t, m, id, func(s TunnelStatus) bool { return s.State == TunnelReady })
	if st.Route != "relay" {
		t.Fatalf("a slow tailnet beat the relay: %+v", st)
	}
	if len(tailnet.dialled()) == 0 {
		t.Fatal("the tailnet was not tried")
	}
	tun := m.tunnels[id]
	if got := tun.probeCands(RemoteLan{Port: 1, Hosts: []string{"192.0.2.1"}, Tailnet: []string{"127.0.0.1"}}, "lan-a"); len(got.Tailnet) != 0 {
		t.Fatal("the slower tailnet is still probed")
	}
	if n := rmtSessions(relay); n != 1 {
		t.Fatalf("relay sessions %d: the raced relay should be the one kept", n)
	}

	// A near tailnet: it wins, and the relay's round trip is remembered
	// for the checks that follow.
	code2 := strings.Repeat("b", 43)
	const id2 = "0123456789abcd02"
	relay2, _, m2 := rmtTailnetHosts(t, code2, id2)
	relay2.mu.Lock()
	relay2.helloDelay = 300 * time.Millisecond
	relay2.mu.Unlock()
	if err := m2.Connect(id2); err != nil {
		t.Fatal(err)
	}
	st = rmtWaitStatus(t, m2, id2, func(s TunnelStatus) bool { return s.State == TunnelReady })
	if st.Route != "direct" {
		t.Fatalf("a fast tailnet lost to a slower relay: %+v", st)
	}
	if rtt := m2.tunnels[id2].relayRTT("lan-a"); rtt < 300*time.Millisecond {
		t.Fatalf("relay round trip %v not kept", rtt)
	}
}

// On the tailnet, a heartbeat answered late while the host keeps sending
// is the road failing to keep up: the relay is timed now and taken when
// faster, though a request is still on the tailnet — that request finishes
// there, and the tailnet closes once it has (Discord: pseudoyu — the late
// answers went on for minutes, and a busy tunnel held the switch back).
func TestRemoteLateTailnetMovesToRelay(t *testing.T) {
	rmtShorten(t)
	code := strings.Repeat("c", 43)
	const id = "0123456789abcd03"
	relay, tailnet, m := rmtTailnetHosts(t, code, id)
	relay.mu.Lock()
	relay.helloDelay = 100 * time.Millisecond
	relay.mu.Unlock()
	if err := m.Connect(id); err != nil {
		t.Fatal(err)
	}
	st := rmtWaitStatus(t, m, id, func(s TunnelStatus) bool { return s.State == TunnelReady })
	if st.Route != "direct" {
		t.Fatalf("route %+v", st)
	}
	tun := m.tunnels[id]
	// Let afterReady's first look finish before the road turns slow.
	time.Sleep(200 * time.Millisecond)
	tailnet.mu.Lock()
	tailnet.lanDelay = 3 * time.Second
	tailnet.mu.Unlock()

	res, err := tun.Fetch(context.Background(), "GET", "/api/herdr/stream", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	tun.mu.Lock()
	epoch, old := tun.epoch, tun.client
	tun.mu.Unlock()
	tun.heartbeat(epoch, 600*time.Millisecond)

	st, _ = m.Status(id)
	if st.State != TunnelReady || st.Route != "relay" {
		t.Fatalf("stayed on a late tailnet: %+v", st)
	}
	// The request under way finishes on the road it started on.
	buf := make([]byte, 64)
	if _, err := res.Body.Read(buf); err != nil {
		t.Fatalf("the request in flight was cut: %v", err)
	}
	if old.State() != RemoteReady {
		t.Fatal("the tailnet closed before its request finished")
	}
	res.Body.Close()
	deadline := time.Now().Add(3 * time.Second)
	for old.State() == RemoteReady {
		if time.Now().After(deadline) {
			t.Fatal("the tailnet stayed open after its last request")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// New requests go through the relay.
	r2, err := tun.Fetch(context.Background(), "GET", "/api/herdr/info", nil, nil)
	if err != nil || rmtReadAll(t, r2) == "" {
		t.Fatal(err)
	}

	tun.mu.Lock()
	epoch = tun.epoch
	tun.mu.Unlock()
	if tun.tailnetRoad(epoch) {
		t.Fatal("the relay road taken for the tailnet")
	}
}

// A host the relay opens a socket to but which never answers (asleep,
// while the relay still holds its registration) gets 1 quick retry and then
// fails fast, instead of four 20s handshakes in a row (Discord: pseudoyu).
func TestRemoteSilentHostFailsFast(t *testing.T) {
	rmtShorten(t)
	savedSilentRetry := rmtSilentRetry
	rmtSilentRetry = 20 * time.Millisecond
	defer func() { rmtSilentRetry = savedSilentRetry }()
	code := strings.Repeat("d", 43)
	const id = "0123456789abcd04"
	relay := newRmtFake(t, code)
	relay.mu.Lock()
	relay.silent = true
	relay.mu.Unlock()
	m := rmtHostsFor(t, relay, id, false, nil)
	tun, err := m.tunnelFor(id)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	err = tun.Connect()
	took := time.Since(started)
	if err == nil || err.Error() != RemoteHostSilentError {
		t.Fatalf("err %v", err)
	}
	if took >= rmtRelayHandshake {
		t.Fatalf("waited %v, the whole handshake", took)
	}
	if n := len(relay.dialled()); n != 2 {
		t.Fatalf("dialled a silent host %d times, want 2 (initial + 1 quick retry)", n)
	}
	st, _ := m.Status(id)
	if st.State != TunnelError || st.Error != RemoteHostSilentError {
		t.Fatalf("status %+v", st)
	}
}

// The store started while its host can't be reached gets the proxy's 502
// (host_unreachable). That is no answer from the host's Alma: it is
// retried, not taken for an Alma too old for herdr, and the store connects
// as soon as the host is back (Discord: pseudoyu — it waited for the
// five-minute heal).
func TestRemoteStoreRetriesUnreachableHost(t *testing.T) {
	rmtShorten(t)
	code := strings.Repeat("e", 43)
	const id = "0123456789abcd05"
	relay := newRmtFake(t, code)
	relay.mu.Lock()
	relay.silent = true
	relay.mu.Unlock()
	m := rmtHostsFor(t, relay, id, false, nil)
	token, _, _, err := m.Info()
	if err != nil {
		t.Fatal(err)
	}
	b := BackendFor(id, m.Base(), token)
	res, err := http.Get(b.Base + "/api/herdr/info")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 502 || !strings.Contains(string(body), "host_unreachable") {
		t.Fatalf("proxy answered %d %s", res.StatusCode, body)
	}

	s := NewStore(b)
	s.Start()
	defer s.Stop()
	time.Sleep(1500 * time.Millisecond)
	if a := s.State().Available; a == AvailNo {
		t.Fatal("an unreachable host was taken for an Alma without herdr")
	}
	relay.mu.Lock()
	relay.silent = false
	relay.mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for s.State().Available != AvailYes {
		if time.Now().After(deadline) {
			t.Fatalf("store never connected: %+v", s.State().Available)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Behind a TUN proxy (Clash, Mihomo's gVisor stack) every LAN address
// answers TCP, though the host is not there: the handshake with it fails,
// and the tailnet that does reach the host is tried next instead of the
// relay; a redial on the same network skips the LAN address that failed
// (Discord: wk_apollo).
func TestRemoteLanHandshakeFailsTriesTailnet(t *testing.T) {
	rmtShorten(t)
	code := strings.Repeat("d", 43)
	const id = "0123456789abcd03"
	relay, tailnet, m := rmtTailnetHosts(t, code, id)
	relay.mu.Lock()
	relay.helloDelay = 300 * time.Millisecond
	relay.mu.Unlock()
	m.cfg.Probe = func(c RemoteLan, _ time.Duration) string {
		if len(c.Hosts) > 0 {
			return c.Hosts[0] // the TUN proxy answers for it
		}
		if len(c.Tailnet) > 0 {
			return c.Tailnet[0]
		}
		return ""
	}
	if err := m.Connect(id); err != nil {
		t.Fatal(err)
	}
	st := rmtWaitStatus(t, m, id, func(s TunnelStatus) bool { return s.State == TunnelReady })
	if st.Route != "direct" {
		t.Fatalf("the tailnet was not tried after the LAN handshake failed: %+v", st)
	}
	if len(tailnet.dialled()) == 0 {
		t.Fatal("the tailnet was not dialled")
	}
	tun := m.tunnels[id]
	if got := tun.withoutBad(RemoteLan{Port: 1, Hosts: []string{"192.0.2.1"}, Tailnet: []string{"127.0.0.1"}}, "lan-a"); len(got.Hosts) != 0 || len(got.Tailnet) != 1 {
		t.Fatalf("a redial still probes the LAN address whose handshake failed: %+v", got)
	}
	if got := tun.withoutBad(RemoteLan{Port: 1, Hosts: []string{"192.0.2.1"}}, "lan-b"); len(got.Hosts) != 1 {
		t.Fatalf("another network forgets nothing it never tried: %+v", got)
	}
}
