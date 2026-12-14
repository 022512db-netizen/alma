//go:build !js

package herdr

// Cancellable, bounded-timeout transport.Net for pion/webrtc PeerConnections.
//
// pion/ice's gatherCandidatesRelay calls net.DialTCP (and ResolveTCPAddr /
// ResolveUDPAddr) without a context or timeout. On macOS, a blackholed TURN
// TCP/TLS SYN blocks DialTCP for ~75s (tcp_keepinit), and Agent.Close() waits
// on <-agent.gatherCandidateDone — stalling PeerConnection.Close() for up to
// 75s on whichever goroutine closes it (including the UI main thread via
// ScreenLive.Close(), or the host bridge read loop via Z4RTCSend.Close()).
//
// Wrapping stdnet.Net with a per-PeerConnection context bounds every dial and
// DNS lookup and closes tracked relay sockets immediately when Close() runs.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pion/transport/v3"
	"github.com/pion/transport/v3/stdnet"
)

var (
	rtcDialTimeout    = 5 * time.Second
	rtcResolveTimeout = 5 * time.Second

	// rtcNetDialContext is the dial primitive used by rtcCancelNet; tests swap
	// it to simulate blackholed TURN servers deterministically.
	rtcNetDialContext = func(ctx context.Context, network string, laddr net.Addr, address string) (net.Conn, error) {
		d := net.Dialer{LocalAddr: laddr}
		return d.DialContext(ctx, network, address)
	}

	// rtcNetLookupIP is the DNS lookup primitive used by rtcCancelNet; tests
	// may swap it to simulate stalled DNS resolution deterministically.
	rtcNetLookupIP = func(ctx context.Context, network, host string) ([]net.IP, error) {
		return net.DefaultResolver.LookupIP(ctx, network, host)
	}
)

type rtcCancelNet struct {
	*stdnet.Net
	ctx         context.Context
	cancel      context.CancelFunc
	dialTimeout time.Duration
	resTimeout  time.Duration

	mu     sync.Mutex
	closed bool
	conns  map[io.Closer]struct{}
}

var _ transport.Net = (*rtcCancelNet)(nil)

func newRTCCancelNet() (*rtcCancelNet, func()) {
	base, err := stdnet.NewNet()
	if err != nil {
		return nil, func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	n := &rtcCancelNet{
		Net:         base,
		ctx:         ctx,
		cancel:      cancel,
		dialTimeout: rtcDialTimeout,
		resTimeout:  rtcResolveTimeout,
		conns:       map[io.Closer]struct{}{},
	}
	return n, n.Close
}

func (n *rtcCancelNet) ctxErr() error {
	if err := n.ctx.Err(); err != nil {
		return err
	}
	return context.Canceled
}

// Close cancels all in-flight dials and DNS lookups and closes tracked relay
// connections so pion/ice gathering exits promptly.
func (n *rtcCancelNet) Close() {
	n.cancel()
	n.mu.Lock()
	if n.closed {
		n.mu.Unlock()
		return
	}
	n.closed = true
	conns := make([]io.Closer, 0, len(n.conns))
	for c := range n.conns {
		conns = append(conns, c)
	}
	n.conns = nil
	n.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

func (n *rtcCancelNet) track(c io.Closer) (func(), bool) {
	n.mu.Lock()
	if n.closed {
		n.mu.Unlock()
		_ = c.Close()
		return nil, false
	}
	n.conns[c] = struct{}{}
	n.mu.Unlock()
	return func() {
		n.mu.Lock()
		delete(n.conns, c)
		n.mu.Unlock()
	}, true
}

func (n *rtcCancelNet) DialTCP(network string, laddr, raddr *net.TCPAddr) (transport.TCPConn, error) {
	if raddr == nil {
		return nil, &net.OpError{Op: "dial", Net: network, Err: errors.New("missing address")}
	}
	if err := n.ctx.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(n.ctx, n.dialTimeout)
	defer cancel()
	var la net.Addr
	if laddr != nil {
		la = laddr
	}
	conn, err := rtcNetDialContext(ctx, network, la, raddr.String())
	if err != nil {
		return nil, err
	}
	tc, ok := conn.(transport.TCPConn)
	if !ok {
		_ = conn.Close()
		return nil, fmt.Errorf("rtc dial %s: unexpected conn type %T", network, conn)
	}
	untrack, ok := n.track(tc)
	if !ok {
		return nil, n.ctxErr()
	}
	return &rtcTrackedTCPConn{TCPConn: tc, untrack: untrack}, nil
}

func (n *rtcCancelNet) Dial(network, address string) (net.Conn, error) {
	if err := n.ctx.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(n.ctx, n.dialTimeout)
	defer cancel()
	conn, err := rtcNetDialContext(ctx, network, nil, address)
	if err != nil {
		return nil, err
	}
	untrack, ok := n.track(conn)
	if !ok {
		return nil, n.ctxErr()
	}
	return &rtcTrackedConn{Conn: conn, untrack: untrack}, nil
}

func (n *rtcCancelNet) ListenPacket(network, address string) (net.PacketConn, error) {
	if err := n.ctx.Err(); err != nil {
		return nil, err
	}
	pc, err := n.Net.ListenPacket(network, address)
	if err != nil {
		return nil, err
	}
	untrack, ok := n.track(pc)
	if !ok {
		return nil, n.ctxErr()
	}
	return &rtcTrackedPacketConn{PacketConn: pc, untrack: untrack}, nil
}

func (n *rtcCancelNet) CreateDialer(d *net.Dialer) transport.Dialer {
	return rtcCancelDialer{n: n, d: d}
}

func (n *rtcCancelNet) ResolveTCPAddr(network, address string) (*net.TCPAddr, error) {
	if err := n.ctx.Err(); err != nil {
		return nil, err
	}
	host, portStr, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	port, err := n.lookupPort("tcp", portStr)
	if err != nil {
		return nil, err
	}
	ip, zone, err := n.resolveIP(network, host)
	if err != nil {
		return nil, err
	}
	return &net.TCPAddr{IP: ip, Port: port, Zone: zone}, nil
}

func (n *rtcCancelNet) ResolveUDPAddr(network, address string) (*net.UDPAddr, error) {
	if err := n.ctx.Err(); err != nil {
		return nil, err
	}
	host, portStr, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	port, err := n.lookupPort("udp", portStr)
	if err != nil {
		return nil, err
	}
	ip, zone, err := n.resolveIP(network, host)
	if err != nil {
		return nil, err
	}
	return &net.UDPAddr{IP: ip, Port: port, Zone: zone}, nil
}

func (n *rtcCancelNet) ResolveIPAddr(network, address string) (*net.IPAddr, error) {
	if err := n.ctx.Err(); err != nil {
		return nil, err
	}
	base, _, _ := strings.Cut(network, ":")
	ip, zone, err := n.resolveIP(base, address)
	if err != nil {
		return nil, err
	}
	return &net.IPAddr{IP: ip, Zone: zone}, nil
}

func (n *rtcCancelNet) lookupPort(network, portStr string) (int, error) {
	if portStr == "" {
		return 0, nil
	}
	if p, err := strconv.Atoi(portStr); err == nil {
		return p, nil
	}
	ctx, cancel := context.WithTimeout(n.ctx, n.resTimeout)
	defer cancel()
	return net.DefaultResolver.LookupPort(ctx, network, portStr)
}

func (n *rtcCancelNet) resolveIP(network, host string) (net.IP, string, error) {
	if host == "" {
		return nil, "", nil
	}
	h, zone, _ := strings.Cut(host, "%")
	if ip := net.ParseIP(h); ip != nil {
		switch network {
		case "tcp4", "udp4", "ip4":
			if v4 := ip.To4(); v4 != nil {
				return v4, "", nil
			}
			return nil, "", &net.AddrError{Err: "no suitable address found", Addr: host}
		case "tcp6", "udp6", "ip6":
			if ip.To4() == nil {
				return ip, zone, nil
			}
			return nil, "", &net.AddrError{Err: "no suitable address found", Addr: host}
		default:
			return ip, zone, nil
		}
	}
	ipNet := "ip"
	switch network {
	case "tcp4", "udp4", "ip4":
		ipNet = "ip4"
	case "tcp6", "udp6", "ip6":
		ipNet = "ip6"
	}
	ctx, cancel := context.WithTimeout(n.ctx, n.resTimeout)
	defer cancel()
	ips, err := rtcNetLookupIP(ctx, ipNet, host)
	if err != nil {
		return nil, "", err
	}
	if len(ips) == 0 {
		return nil, "", &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	return ips[0], "", nil
}

type rtcTrackedTCPConn struct {
	transport.TCPConn
	untrack func()
}

var _ transport.TCPConn = (*rtcTrackedTCPConn)(nil)

func (c *rtcTrackedTCPConn) Close() error {
	c.untrack()
	return c.TCPConn.Close()
}

type rtcTrackedConn struct {
	net.Conn
	untrack func()
}

func (c *rtcTrackedConn) Close() error {
	c.untrack()
	return c.Conn.Close()
}

type rtcTrackedPacketConn struct {
	net.PacketConn
	untrack func()
}

func (c *rtcTrackedPacketConn) Close() error {
	c.untrack()
	return c.PacketConn.Close()
}

type rtcCancelDialer struct {
	n *rtcCancelNet
	d *net.Dialer
}

func (d rtcCancelDialer) Dial(network, address string) (net.Conn, error) {
	if err := d.n.ctx.Err(); err != nil {
		return nil, err
	}
	timeout := d.n.dialTimeout
	var laddr net.Addr
	if d.d != nil {
		if d.d.Timeout > 0 && d.d.Timeout < timeout {
			timeout = d.d.Timeout
		}
		laddr = d.d.LocalAddr
	}
	ctx, cancel := context.WithTimeout(d.n.ctx, timeout)
	defer cancel()
	conn, err := rtcNetDialContext(ctx, network, laddr, address)
	if err != nil {
		return nil, err
	}
	untrack, ok := d.n.track(conn)
	if !ok {
		return nil, d.n.ctxErr()
	}
	return &rtcTrackedConn{Conn: conn, untrack: untrack}, nil
}
