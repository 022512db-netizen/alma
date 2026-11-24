package herdr

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestRemoteRoutes (Discord: pseudoyu): the roads switched off in
// Settings → Network are never probed, and with the relay off the tunnel
// tries every direct road left, on any network and right after a miss,
// and reports that instead of dialling the relay.
func TestRemoteRoutes(t *testing.T) {
	cands := &RemoteLan{Port: 23019, Hosts: []string{"192.168.1.9"}, Tailnet: []string{"100.101.7.3"}}
	type run struct {
		probed  []RemoteLan
		relayed bool
		err     error
	}
	try := func(r RemoteRoutes, local, failedBefore bool) run {
		var (
			mu  sync.Mutex
			out run
		)
		tun := NewRemoteTunnel(RemoteTunnelDeps{
			MakeClient: func(directURL string, timeout time.Duration, onState func(state, err string)) *RemoteClient {
				mu.Lock()
				out.relayed = directURL == ""
				mu.Unlock()
				// Never reached a real relay: a client on an unroutable origin.
				return NewRemoteClient(RemoteClientOptions{ServerURL: "http://127.0.0.1:1", Code: strings.Repeat("c", 43), DirectURL: directURL, ConnectTimeout: 50 * time.Millisecond})
			},
			Probe: func(c RemoteLan, _ time.Duration) string {
				mu.Lock()
				out.probed = append(out.probed, c)
				mu.Unlock()
				return ""
			},
			Network:        func() RemoteNetwork { return RemoteNetwork{Local: local, Key: "n"} },
			LoadCandidates: func() *RemoteLan { return cands },
			SaveCandidates: func(*RemoteLan) {},
			Routes:         func() RemoteRoutes { return r },
		})
		saved := rmtRelayRetry
		rmtRelayRetry = nil
		defer func() { rmtRelayRetry = saved }()
		if failedBefore {
			tun.failedHere("n")
		}
		out.err = tun.Connect()
		tun.Close()
		return out
	}

	// Everything on: both roads probed, then the relay.
	got := try(RemoteRoutes{}, true, false)
	if len(got.probed) != 1 || len(got.probed[0].Hosts) != 1 || len(got.probed[0].Tailnet) != 1 || !got.relayed {
		t.Fatalf("all on: %+v", got)
	}
	// LAN off: only the tailnet is probed.
	got = try(RemoteRoutes{NoLan: true}, true, false)
	if len(got.probed) != 1 || got.probed[0].Hosts != nil || !slices.Equal(got.probed[0].Tailnet, cands.Tailnet) {
		t.Fatalf("lan off: %+v", got)
	}
	// Tailscale off: only the LAN.
	got = try(RemoteRoutes{NoTailnet: true}, true, false)
	if len(got.probed) != 1 || got.probed[0].Tailnet != nil || !slices.Equal(got.probed[0].Hosts, cands.Hosts) {
		t.Fatalf("tailnet off: %+v", got)
	}
	// Both direct roads off: straight to the relay.
	got = try(RemoteRoutes{NoLan: true, NoTailnet: true}, true, false)
	if len(got.probed) != 0 || !got.relayed {
		t.Fatalf("direct off: %+v", got)
	}
	// Relay off: probed off the LAN and right after a miss; never relayed.
	got = try(RemoteRoutes{NoRelay: true}, false, true)
	if len(got.probed) != 1 || got.relayed || got.err == nil || got.err.Error() != RemoteRelayOffError {
		t.Fatalf("relay off: %+v", got)
	}
	// And as before with it on: no probe away from a local network.
	got = try(RemoteRoutes{}, false, false)
	if len(got.probed) != 0 || !got.relayed {
		t.Fatalf("away: %+v", got)
	}
}
