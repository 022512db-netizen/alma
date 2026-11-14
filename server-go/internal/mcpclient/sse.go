package mcpclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// sseError is SseError: "SSE error: <message>".
type sseError struct{ msg string }

func (e *sseError) Error() string { return "SSE error: " + e.msg }

// sseTransport is SSEClientTransport (the 2024-11-05 HTTP+SSE transport)
// on top of the eventsource package's EventSource.
type sseTransport struct {
	remote

	mu              sync.Mutex
	endpoint        *url.URL
	protocolVersion string
	closed          bool
}

func newSSE(r remote) *sseTransport {
	t := &sseTransport{remote: r}
	t.init()
	return t
}

func (t *sseTransport) setProtocolVersion(v string) {
	t.mu.Lock()
	t.protocolVersion = v
	t.mu.Unlock()
}

func (t *sseTransport) headers(ctx context.Context) (http.Header, error) {
	t.mu.Lock()
	pv := t.protocolVersion
	t.mu.Unlock()
	return t.commonHeaders(ctx, "", pv)
}

func (t *sseTransport) close() {
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
	t.cancel()
	if t.h.onClose != nil {
		t.h.onClose()
	}
}

// start opens the stream and waits for the endpoint event.
func (t *sseTransport) start(ctx context.Context) error {
	base, err := url.Parse(t.url)
	if err != nil {
		return err
	}
	ready := make(chan error, 1)
	var once sync.Once
	settle := func(err error) { once.Do(func() { ready <- err }) }
	go t.run(base, settle)
	select {
	case err := <-ready:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// run is the EventSource loop: connect, read, reconnect after 3s (or the
// server's retry:) until close. settle reports the first outcome.
func (t *sseTransport) run(base *url.URL, settle func(error)) {
	retry := 3000 * time.Millisecond
	lastEventID := ""
	authed := false
	for {
		if t.ctx.Err() != nil {
			settle(errConnectionClosed)
			return
		}
		h, err := t.headers(t.ctx)
		if err != nil {
			settle(err)
			return
		}
		h.Set("Accept", "text/event-stream")
		h.Set("Cache-Control", "no-store")
		if lastEventID != "" {
			h.Set("Last-Event-ID", lastEventID)
		}
		req, _ := http.NewRequestWithContext(t.ctx, http.MethodGet, base.String(), nil)
		req.Header = h
		resp, err := t.do(req)
		if err != nil {
			if t.ctx.Err() != nil {
				settle(errConnectionClosed)
				return
			}
			var ff *fetchFailed
			msg := err.Error()
			if errors.As(err, &ff) {
				msg = ff.flattened()
			}
			settle(&sseError{msg})
			if !t.wait(retry) {
				return
			}
			continue
		}
		if resp.StatusCode != 200 {
			resp.Body.Close()
			if resp.StatusCode == 401 && t.oauth != nil && !authed {
				rmu, scope, _ := wwwAuthenticate(resp)
				result, err := t.oauth.Auth(t.ctx, t.name, t.url, t.remote.headers, rmu, scope)
				if err != nil {
					settle(err)
					return
				}
				if result != "AUTHORIZED" {
					settle(errUnauthorized)
					return
				}
				authed = true
				continue
			}
			// A non-200 answer fails the connection for good.
			settle(&sseError{fmt.Sprintf("Non-200 status code (%d)", resp.StatusCode)})
			return
		}
		mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if mt != "text/event-stream" {
			resp.Body.Close()
			settle(&sseError{`Invalid content type, expected "text/event-stream"`})
			return
		}
		_ = readSSE(resp.Body, func(ev sseEvent) {
			if ev.id != "" {
				lastEventID = ev.id
			}
			switch ev.event {
			case "endpoint":
				ep, err := base.Parse(ev.data)
				if err != nil {
					settle(fmt.Errorf("Invalid URL"))
					go t.close()
					return
				}
				if origin(ep) != origin(base) {
					settle(fmt.Errorf("Endpoint origin does not match connection origin: %s", origin(ep)))
					go t.close()
					return
				}
				t.mu.Lock()
				t.endpoint = ep
				t.mu.Unlock()
				settle(nil)
			case "", "message":
				if msg, ok := parseMessage(ev.data); ok {
					t.h.onMessage(msg)
				}
			}
		}, func(ms int) { retry = time.Duration(ms) * time.Millisecond })
		resp.Body.Close()
		if !t.wait(retry) {
			return
		}
	}
}

func (t *sseTransport) wait(d time.Duration) bool {
	select {
	case <-t.ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// origin is URL.origin.
func origin(u *url.URL) string {
	host := u.Hostname()
	port := u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		host += ":" + port
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "null"
	}
	return u.Scheme + "://" + host
}

func (t *sseTransport) send(ctx context.Context, msg *jsonx.Object) error {
	return t.post(ctx, msg, false)
}

func (t *sseTransport) post(ctx context.Context, msg *jsonx.Object, authed bool) error {
	t.mu.Lock()
	ep := t.endpoint
	t.mu.Unlock()
	if ep == nil {
		return errors.New("Not connected")
	}
	h, err := t.headers(ctx)
	if err != nil {
		return err
	}
	h.Set("content-type", "application/json")
	req, err := http.NewRequestWithContext(t.ctx, http.MethodPost, ep.String(), bytes.NewReader(jsonx.Marshal(msg)))
	if err != nil {
		return err
	}
	req.Header = h
	resp, err := t.do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		if resp.StatusCode == 401 && t.oauth != nil && !authed {
			rmu, scope, _ := wwwAuthenticate(resp)
			result, err := t.oauth.Auth(ctx, t.name, t.url, t.remote.headers, rmu, scope)
			if err != nil {
				return err
			}
			if result != "AUTHORIZED" {
				return errUnauthorized
			}
			return t.post(ctx, msg, true)
		}
		return fmt.Errorf("Error POSTing to endpoint (HTTP %d): %s", resp.StatusCode, readText(resp))
	}
	return nil
}
