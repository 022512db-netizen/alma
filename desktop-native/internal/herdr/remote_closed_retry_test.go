package herdr

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"
)

// A road this side closes under a read (a network change, a reconnect)
// sends the read again on the road that replaces it, instead of the proxy's
// 502 "Client disconnected" (Discord: xiaoyumuxi).
func TestRemoteReadSurvivesClosedRoad(t *testing.T) {
	rmtShorten(t)
	code := strings.Repeat("f", 43)
	const id = "0123456789abcd07"
	relay := newRmtFake(t, code)
	m := rmtHostsFor(t, relay, id, false, nil)
	tun, err := m.tunnelFor(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := tun.Connect(); err != nil {
		t.Fatal(err)
	}
	relay.mu.Lock()
	relay.lanDelay = 400 * time.Millisecond
	relay.mu.Unlock()
	go func() {
		time.Sleep(100 * time.Millisecond)
		tun.mu.Lock()
		c := tun.client
		tun.mu.Unlock()
		c.Close()
	}()
	res, err := tun.Fetch(context.Background(), "GET", "/__alma_lan__", nil, nil)
	if err != nil {
		t.Fatalf("read failed with the road closed under it: %v", err)
	}
	_, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.Status != 404 {
		t.Fatalf("status %d", res.Status)
	}
}

func TestRemoteTailnetKept(t *testing.T) {
	for _, c := range []struct {
		prev, next string
		want       bool
	}{
		{"en0=192.168.1.5,utun4=100.101.1.2", "en0=192.168.1.5,utun4=100.101.1.2,utun9=198.18.0.1", true},
		{"en0=192.168.1.5,utun4=100.101.1.2", "en0=10.0.0.7,utun4=100.101.1.2", true},
		{"en0=192.168.1.5,utun4=100.101.1.2", "en0=192.168.1.5", false},
		{"en0=192.168.1.5", "en0=192.168.1.5,utun4=100.101.1.2", false},
		{"en0=192.168.1.5,utun4=100.101.1.2", "offline", false},
	} {
		if got := rmtTailnetKept(c.prev, c.next); got != c.want {
			t.Errorf("rmtTailnetKept(%q, %q) = %v", c.prev, c.next, got)
		}
	}
	if rmtSafeRetry("POST") || !rmtSafeRetry("get") {
		t.Fatal("rmtSafeRetry")
	}
}
