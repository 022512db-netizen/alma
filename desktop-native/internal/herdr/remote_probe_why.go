package herdr

import (
	"context"
	"errors"
	"net"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// When no direct road answers, the log says why for each address (Discord:
// jym: a Mac whose herdr tunnel to a computer on the same Wi-Fi never went
// direct, while the phone did, and the log said only "not reachable").
// Refused is nothing listening (or a firewall that answers); a timeout is a
// host that is not there or a firewall that drops; "no route to host" on a
// Mac, for an address on its own network, is macOS's Local Network privacy
// keeping Alma off the LAN.

// RemoteLocalNetworkError: macOS denies Alma the local network, so no LAN
// road can answer.
const RemoteLocalNetworkError = "macOS is keeping Alma off the local network. Turn Alma on in System Settings → Privacy & Security → Local Network, then try again."

// RemoteProbeWhy is the direct checks' failure, per address.
type RemoteProbeWhy struct {
	// Lines are "host: reason", LAN hosts first, in the candidates' order.
	Lines []string
	// LocalNetworkDenied: a private LAN address said "no route to host" on
	// macOS, which is how Local Network privacy refuses a connection.
	LocalNetworkDenied bool
}

func (w RemoteProbeWhy) String() string { return strings.Join(w.Lines, "; ") }

// rmtWhyDial dials one address for RemoteProbeDiagnose; a var for tests.
var rmtWhyDial = (&net.Dialer{}).DialContext

// rmtWhyGOOS is runtime.GOOS; a var so tests can be a Mac.
var rmtWhyGOOS = runtime.GOOS

// RemoteProbeDiagnose dials every candidate at once, each with timeout
// (the tailnet with at least rmtTailnetProbe), and says how each failed.
func RemoteProbeDiagnose(c RemoteLan, timeout time.Duration) RemoteProbeWhy {
	type res struct {
		i    int
		line string
		deny bool
	}
	hosts := append(append([]string(nil), c.Hosts...), c.Tailnet...)
	out := make([]res, 0, len(hosts))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, h := range hosts {
		d := timeout
		if i >= len(c.Hosts) {
			d = max(timeout, rmtTailnetProbe)
		}
		wg.Add(1)
		go func(i int, h string, d time.Duration) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), d)
			defer cancel()
			start := time.Now()
			conn, err := rmtWhyDial(ctx, "tcp", net.JoinHostPort(h, strconv.Itoa(c.Port)))
			r := res{i: i}
			if err == nil {
				conn.Close()
				r.line = h + ": answers now (" + time.Since(start).Round(time.Millisecond).String() + ")"
			} else {
				r.line = h + ": " + rmtWhyReason(err, d)
				r.deny = rmtWhyGOOS == "darwin" && errors.Is(err, syscall.EHOSTUNREACH) && rmtLanAddress(h)
			}
			mu.Lock()
			out = append(out, r)
			mu.Unlock()
		}(i, h, d)
	}
	wg.Wait()
	sort.Slice(out, func(a, b int) bool { return out[a].i < out[b].i })
	var w RemoteProbeWhy
	for _, r := range out {
		w.Lines = append(w.Lines, r.line)
		w.LocalNetworkDenied = w.LocalNetworkDenied || r.deny
	}
	return w
}

// rmtWhyReason is a dial error in a few words.
func rmtWhyReason(err error, d time.Duration) string {
	var dns *net.DNSError
	switch {
	case errors.As(err, &dns):
		return "name not found"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused (nothing listening, or a firewall)"
	case errors.Is(err, syscall.EHOSTUNREACH):
		return "no route to host"
	case errors.Is(err, syscall.ENETUNREACH):
		return "network unreachable"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, syscall.ETIMEDOUT):
		return "no answer in " + d.String()
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Err != nil {
		return op.Err.Error()
	}
	return err.Error()
}

// rmtLanAddress: a private IPv4 or a .local name, the addresses Local
// Network privacy guards (a tailnet 100.x goes through Tailscale's tunnel).
func rmtLanAddress(h string) bool {
	if strings.HasSuffix(strings.ToLower(h), ".local") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && rmtPrivateIPv4(ip)
}
