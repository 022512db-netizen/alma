package app

// A remote chat's localhost (Discord: Steven). An agent on a headless
// server runs `alma preview start` and hands back http://localhost:3000/…;
// in a desktop connected to that server, the in-app browser reached this
// Mac's port 3000 instead, since the web engines never send a loopback
// host through the tab's proxy (rc_net.go), and said "Could not connect
// to the server". So a loopback page in such a tab is forwarded, as
// ssh -L would: a listener on this computer's 127.0.0.1 whose every
// connection is carried over the computer's tunnel to its own
// 127.0.0.1:port. The same port when nothing here uses it, so the address
// reads as the agent wrote it; another one when something does.

import (
	"context"
	"io"
	"log"
	"net"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// rcLoopDial connects to addr from the computer host; tests replace it.
var rcLoopDial = func(ctx context.Context, host, addr string) (net.Conn, error) {
	return hoNetDial(ctx, rcNetOpen(host), addr)
}

// rcLoopForwards are the listeners, by computer and its port, for the
// app's run.
var rcLoopForwards = struct {
	sync.Mutex
	m map[string]int // "host\x00port" → this computer's port
}{m: map[string]int{}}

// rcLoopbackURL is u for a tab browsing through the computer host: a
// loopback address goes to that computer's loopback. Anything else, or
// no computer, is u.
func rcLoopbackURL(host, u string) string {
	if host == "" {
		return u
	}
	p, err := url.Parse(u)
	if err != nil || (p.Scheme != "http" && p.Scheme != "https") || !z4Loopback(p.Hostname()) {
		return u
	}
	port, err := strconv.Atoi(p.Port())
	if p.Port() == "" {
		port, err = 80, nil
		if p.Scheme == "https" {
			port = 443
		}
	}
	if err != nil || port < 1 || port > 65535 {
		return u
	}
	local, err := rcLoopForward(host, port)
	if err != nil {
		log.Printf("[browser] forward %s's port %d: %v", host, port, err)
		return u
	}
	name := p.Hostname()
	if ip := net.ParseIP(name); ip != nil && ip.To4() == nil {
		name = "127.0.0.1" // the listener is IPv4's
	}
	p.Host = net.JoinHostPort(name, strconv.Itoa(local))
	return p.String()
}

// rcLoopForward is the port on this computer that reaches the computer
// host's 127.0.0.1:port.
func rcLoopForward(host string, port int) (int, error) {
	key := host + "\x00" + strconv.Itoa(port)
	rcLoopForwards.Lock()
	defer rcLoopForwards.Unlock()
	if p, ok := rcLoopForwards.m[key]; ok {
		return p, nil
	}
	var ln net.Listener
	if !rcLoopInUse(port) {
		ln, _ = net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	}
	if ln == nil {
		var err error
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return 0, err
		}
	}
	local := ln.Addr().(*net.TCPAddr).Port
	rcLoopForwards.m[key] = local
	target := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go rcLoopCarry(c, host, target)
		}
	}()
	return local, nil
}

// rcLoopInUse tells whether something on this computer answers on port,
// on either loopback: localhost there would be it, not the forward.
func rcLoopInUse(port int) bool {
	for _, h := range []string{"127.0.0.1", "::1"} {
		c, err := net.DialTimeout("tcp", net.JoinHostPort(h, strconv.Itoa(port)), 150*time.Millisecond)
		if err == nil {
			c.Close()
			return true
		}
	}
	return false
}

// rcLoopCarry joins one connection to its twin on the computer.
func rcLoopCarry(c net.Conn, host, target string) {
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	r, err := rcLoopDial(ctx, host, target)
	cancel()
	if err != nil {
		return
	}
	defer r.Close()
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(r, c); done <- struct{}{} }()
	go func() { _, _ = io.Copy(c, r); done <- struct{}{} }()
	<-done
}
