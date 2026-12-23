package providers

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// lanRetry is the transport of a LAN host reached through the proxy on
// this computer first. Clash and Surge answer CONNECT (and SOCKS5) with
// success before they dial, so a server their rules cannot reach looks
// connected and then closes without a byte: every request failed with
// "EOF" and the direct route was never tried (Discord: panda). Such a
// request goes once more, direct, and the address stays on that route for
// lanViaProxyTTL.
type lanRetry struct {
	*http.Transport
	proxy string // proxyHostPort, as lanFallbackDial keys its memory
}

func (t lanRetry) RoundTrip(req *http.Request) (*http.Response, error) {
	k := lanKey(t.proxy, lanAddr(req.URL))
	if lanOnSecond(k) {
		return t.Transport.RoundTrip(req)
	}
	hasBody := req.Body != nil && req.Body != http.NoBody
	if hasBody && req.GetBody == nil {
		b, err := io.ReadAll(req.Body)
		req.Body.Close()
		if err != nil {
			return nil, err
		}
		req = req.Clone(req.Context())
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(b)), nil }
		req.Body, _ = req.GetBody()
	}
	res, err := t.Transport.RoundTrip(req)
	// On the second route now: the proxy did not even connect, and the
	// error is the direct one.
	if err == nil || !closedUnanswered(err) || req.Context().Err() != nil || lanOnSecond(k) {
		return res, err
	}
	again := req
	if hasBody {
		body, berr := req.GetBody()
		if berr != nil {
			return nil, err
		}
		again = req.Clone(req.Context())
		again.Body = body
	}
	lanRemember(k)
	return t.Transport.RoundTrip(again)
}

// lanAddr is the address the transport dials for u.
func lanAddr(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	return net.JoinHostPort(u.Hostname(), port)
}

func lanKey(proxy, addr string) string { return proxy + " " + addr }

// lanOnSecond is whether k's connections skip the first route for now.
func lanOnSecond(k string) bool {
	lanSecond.Lock()
	defer lanSecond.Unlock()
	at, ok := lanSecond.m[k]
	return ok && time.Since(at) < lanViaProxyTTL
}

func lanRemember(k string) {
	lanSecond.Lock()
	defer lanSecond.Unlock()
	if lanSecond.m == nil {
		lanSecond.m = map[string]time.Time{}
	}
	lanSecond.m[k] = time.Now()
}

func lanForget(k string) {
	lanSecond.Lock()
	defer lanSecond.Unlock()
	delete(lanSecond.m, k)
}

// closedUnanswered is whether err is the connection closing before the
// server said anything.
func closedUnanswered(err error) bool {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno == syscall.ECONNRESET || errno == syscall.EPIPE ||
			errno == 10053 || errno == 10054 // WSAECONNABORTED, WSAECONNRESET
	}
	return errors.Is(err, io.EOF) || strings.Contains(err.Error(), "server closed idle connection")
}
