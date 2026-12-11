package teammember

// G226: the member's TeamClient as the loopback routes see it, while Go
// holds the socket. client.ts status() reports a state and a lastError
// that the socket's events set; Go keeps the same two through the same
// events, so GET /api/team/status answers in Go. A lastError whose text
// is Node's own (a ws or fetch error message) is not reproduced: the
// state is then unknown and the read stays Node's.
//
// The member-relayed GETs (channels, messages, search, policy, members)
// are TeamClient.request: Relay sends them to the host as Node does.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

const tokenRejected = "Token rejected by host (revoked?)"

// clientState is TeamClient's state and lastError.
type clientState struct {
	state   string
	lastErr *string
	// unknown: lastError holds a text only Node would have written.
	unknown bool
}

func (w *Watcher) setState(f func(c *clientState)) {
	w.mu.Lock()
	f(&w.client)
	w.mu.Unlock()
}

// noteConnecting is connect(): connecting, lastError kept.
func (w *Watcher) noteConnecting() {
	w.setState(func(c *clientState) { c.state = "connecting" })
}

// noteOpen is the socket's open event.
func (w *Watcher) noteOpen() {
	w.setState(func(c *clientState) { c.state, c.lastErr, c.unknown = "connected", nil, false })
}

// noteTransient is noteTransient(message) of a socket that retries;
// known=false for a message only Node writes.
func (w *Watcher) noteTransient(msg string, known bool) {
	w.setState(func(c *clientState) {
		m := msg
		c.state, c.lastErr, c.unknown = "connecting", &m, !known
	})
}

// noteError is noteError(message).
func (w *Watcher) noteError(msg string) {
	w.setState(func(c *clientState) {
		m := msg
		c.state, c.lastErr, c.unknown = "error", &m, false
	})
}

// noteClosed is the close event: a connected socket reads "reconnecting".
func (w *Watcher) noteClosed() {
	w.setState(func(c *clientState) {
		if c.state == "connected" {
			c.state = "connecting"
		}
	})
}

// noteGone: the watcher stopped for a reason Node's TeamClient has no
// counterpart for; its state is no longer told.
func (w *Watcher) noteGone() {
	w.setState(func(c *clientState) { c.unknown = true })
}

// noteStatus is request()'s 401.
func (w *Watcher) noteStatus(code int) {
	if code == http.StatusUnauthorized {
		w.noteError(tokenRejected)
	}
}

// ClientState is status()'s state and lastError (nil or a string); ok is
// false while the state is one Go cannot tell.
func (w *Watcher) ClientState() (state string, lastError any, ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.client.unknown {
		return "", nil, false
	}
	if w.client.lastErr != nil {
		return w.client.state, *w.client.lastErr, true
	}
	return w.client.state, nil, true
}

// dialFailed reads a failed handshake as the ws events would: a non-101
// answer (no redirect followed) is unexpected-response, anything else an
// error event whose message is ws's own.
func (w *Watcher) dialFailed(resp *http.Response, err error, hostURL string) {
	if resp != nil && resp.StatusCode != http.StatusSwitchingProtocols && (resp.Request == nil || resp.Request.Response == nil) {
		if resp.StatusCode == http.StatusUnauthorized {
			w.noteError(tokenRejected)
		} else {
			w.noteTransient(fmt.Sprintf("Host responded %d", resp.StatusCode), true)
		}
		return
	}
	if msg := connectRefused(err, hostURL); msg != "" {
		w.noteTransient(msg, true)
		return
	}
	w.noteTransient("", false)
}

// connectRefused is the error event ws emits for a connect that failed
// (G291), when Go can write its message as Node does: a LAN host (no
// proxy agent) given as an IPv4 address, so net.connect dials that one
// address and its error is "connect ECONNREFUSED 10.0.0.5:4567". A
// hostname may resolve to several addresses (autoSelectFamily's
// aggregate error); "" leaves the text to Node.
func connectRefused(err error, hostURL string) string {
	if err == nil || !PrivateHost(hostURL) {
		return ""
	}
	u, perr := url.Parse(hostURL)
	if perr != nil {
		return ""
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || ip.To4() == nil || strings.Contains(u.Hostname(), ":") {
		return ""
	}
	port := u.Port()
	if port == "" {
		switch u.Scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		default:
			return ""
		}
	}
	code := ""
	switch {
	case isErrno(err, syscall.ECONNREFUSED, 10061): // WSAECONNREFUSED
		code = "ECONNREFUSED"
	case isErrno(err, syscall.EHOSTUNREACH, 10065): // WSAEHOSTUNREACH
		code = "EHOSTUNREACH"
	case isErrno(err, syscall.ENETUNREACH, 10051): // WSAENETUNREACH
		code = "ENETUNREACH"
	default:
		return ""
	}
	return "connect " + code + " " + ip.To4().String() + ":" + port
}

// isErrno is errors.Is(err, e), or Windows' own number for it.
func isErrno(err error, e syscall.Errno, winsock uintptr) bool {
	if errors.Is(err, e) {
		return true
	}
	var n syscall.Errno
	return errors.As(err, &n) && uintptr(n) == winsock
}

// socketGone is a read that failed in the connection under the socket:
// it ended (EOF) or the network failed, not a frame ws would reject.
func socketGone(err error) bool {
	var op *net.OpError
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) || errors.As(err, &op)
}

// RelayResult is TeamClient.request's outcome: the host's JSON, or the
// error fail() sends (Status, Message).
type RelayResult struct {
	Data    any
	Status  int
	Message string
}

// ErrRelayNode: an outcome whose answer Go does not reproduce (a
// transport error's text, an odd host answer); Node's route sends it.
var ErrRelayNode = errors.New("teammember: relay left to Node")

// Relay is TeamClient.request('GET', path) for this membership.
func (w *Watcher) Relay(ctx context.Context, m *Membership, path string) (RelayResult, error) {
	rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, m.HostURL+path, nil)
	if err != nil {
		return RelayResult{}, ErrRelayNode
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+m.Token)
	res, err := w.cfg.HTTP(m.HostURL).Do(req)
	if err != nil {
		if ctx.Err() == nil && errors.Is(rctx.Err(), context.DeadlineExceeded) {
			// AbortSignal.timeout's TimeoutError: describeFetchError says "timed out".
			return RelayResult{Status: 502, Message: "Host unreachable — timed out"}, nil
		}
		return RelayResult{}, ErrRelayNode
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, readLimit+1))
	if err != nil || len(body) > readLimit {
		return RelayResult{}, ErrRelayNode
	}
	data, ok := relayJSON(body)
	if !ok {
		return RelayResult{}, ErrRelayNode
	}
	if res.StatusCode >= 200 && res.StatusCode <= 299 {
		return RelayResult{Data: data, Status: 200}, nil
	}
	if res.StatusCode < 400 || res.StatusCode > 599 {
		return RelayResult{}, ErrRelayNode
	}
	w.noteStatus(res.StatusCode)
	msg := fmt.Sprintf("Host returned %d", res.StatusCode)
	if o, isObj := jsonx.AsObject(data); isObj {
		switch e := o.Val("error").(type) {
		case string:
			if e != "" {
				msg = e
			}
		case nil:
		case bool:
			if e {
				return RelayResult{}, ErrRelayNode
			}
		case float64:
			if e != 0 {
				return RelayResult{}, ErrRelayNode
			}
		default:
			return RelayResult{}, ErrRelayNode // String(object) is Node's
		}
	}
	return RelayResult{Status: res.StatusCode, Message: msg}, nil
}

// relayJSON is res.json().catch(() => ({})): a body that does not parse
// is {}. ok=false for one Go might read differently (not UTF-8).
func relayJSON(body []byte) (any, bool) {
	body = bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(body) {
		return nil, false
	}
	v, err := jsonx.Parse(body)
	if err != nil {
		return jsonx.NewObject(), true
	}
	return v, true
}
