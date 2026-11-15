package poppy

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Session headers on Alma's own MCP connections (mcpclient). A remote MCP
// server whose URL a Poppy Company lists (apis[type=mcp], a UCP service, a
// poppy endpoint) gets the Company's Session header on every request, as
// `alma poppy request` would send it. One MCP connection is one Session.

// mcpProbeTimeout caps the discovery an MCP connection waits for when its
// config names no Company: a server that isn't one shouldn't wait long.
const mcpProbeTimeout = 6 * time.Second

// MCPClient returns c, or a copy of c that signs requests when rawURL is a
// Session destination of a Poppy Company. domain is the server config's
// "poppy": a Company's domain, "off" for never, or "" to look at the URL's
// host and its parent domain.
func (s *Service) MCPClient(ctx context.Context, name, rawURL, domain string, c *http.Client) *http.Client {
	if strings.EqualFold(domain, "off") {
		return c
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return c
	}
	candidates := []string{domain}
	explicit := domain != ""
	if !explicit {
		candidates = mcpCandidates(u)
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, mcpProbeTimeout)
		defer cancel()
	}
	for _, d := range candidates {
		comp, err := s.discoverProbe(ctx, d, !explicit)
		if err != nil {
			if explicit {
				log.Printf("[poppy] MCP server %q: %v; connecting without Session headers", name, err)
			}
			continue
		}
		kind, err := s.match(ctx, comp, http.MethodPost, u)
		if err != nil || kind != protocol {
			if explicit {
				log.Printf("[poppy] MCP server %q: %s isn't an endpoint %s lists; connecting without Session headers", name, bare(u), comp.Domain)
			}
			continue
		}
		log.Printf("[poppy] MCP server %q sends Session headers to %s", name, comp.Domain)
		out := *c
		base := c.Transport
		if base == nil {
			base = http.DefaultTransport
		}
		out.Transport = &mcpTransport{s: s, domain: comp.Domain, thread: "mcp:" + name, base: base}
		return &out
	}
	return c
}

// mcpCandidates is the URL's host, then its parent (mcp.example.com ->
// example.com) when the host has a subdomain and no port.
func mcpCandidates(u *url.URL) []string {
	out := []string{u.Host}
	if u.Port() == "" {
		if labels := strings.Split(u.Hostname(), "."); len(labels) > 2 {
			out = append(out, strings.Join(labels[1:], "."))
		}
	}
	return out
}

// discoverProbe is Discover that, when quiet, remembers a domain without a
// usable poppy.json for the cache's lifetime, so reconnects don't fetch again.
func (s *Service) discoverProbe(ctx context.Context, domain string, quiet bool) (*Company, error) {
	key := strings.ToLower(domain)
	if quiet {
		s.mu.Lock()
		missed, ok := s.misses[key]
		s.mu.Unlock()
		if ok && s.now().Sub(missed) < cacheTTL {
			return nil, ErrNoDocument
		}
	}
	c, err := s.Discover(ctx, domain, false)
	if err != nil && quiet && ctx.Err() == nil {
		s.mu.Lock()
		if s.misses == nil {
			s.misses = map[string]time.Time{}
		}
		s.misses[key] = s.now()
		s.mu.Unlock()
	}
	return c, err
}

// mcpTransport signs each request that goes to a destination of the
// Company, and answers session_ended and version_unsupported once as Do does.
type mcpTransport struct {
	s      *Service
	domain string
	thread string
	base   http.RoundTripper
}

func (t *mcpTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// A redirect hop (req.Response set) never carries the header: protocol
	// endpoints aren't followed with it (section 3).
	if req.Response != nil || req.URL.Scheme != "https" {
		return t.base.RoundTrip(req)
	}
	ctx := req.Context()
	c, err := t.s.Discover(ctx, t.domain, false)
	if err != nil {
		return t.base.RoundTrip(req)
	}
	if kind, err := t.s.match(ctx, c, req.Method, req.URL); err != nil || kind != protocol {
		return t.base.RoundTrip(req)
	}
	resp, err := t.send(req, c, false, false)
	if err != nil {
		return nil, err
	}
	replayable := req.Body == nil || req.Body == http.NoBody || req.GetBody != nil
	switch code := peekProtocolError(resp); {
	case code == "session_ended" && replayable:
		resp.Body.Close()
		return t.send(req, c, true, true)
	case code == "version_unsupported" && replayable:
		fresh, err := t.s.Discover(ctx, t.domain, true)
		if err != nil || fresh.Version == c.Version {
			return resp, nil
		}
		if kind, err := t.s.match(ctx, fresh, req.Method, req.URL); err != nil || kind != protocol {
			return resp, nil
		}
		resp.Body.Close()
		return t.send(req, fresh, true, true)
	}
	return resp, nil
}

// send signs a copy of req. Signing fails only when Alma's identity service
// can't be reached; the request then goes out unsigned rather than not at all.
func (t *mcpTransport) send(req *http.Request, c *Company, renew, again bool) (*http.Response, error) {
	out := req.Clone(req.Context())
	if again && req.GetBody != nil {
		body, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		out.Body = body
	}
	for k := range out.Header {
		if lk := strings.ToLower(k); strings.HasPrefix(lk, "poppy-") || lk == "ucp-agent" || lk == "signature" || lk == "signature-input" || lk == "signature-agent" || lk == "content-digest" {
			out.Header.Del(k)
		}
	}
	// The body as sent: the operator signature digests it, and a UCP
	// service gets the platform profile in UCP-Agent and in each
	// tools/call's arguments.meta, the same URL in both.
	profile := t.s.ucpProfile(c, req.URL)
	var raw []byte
	if out.Body != nil && out.Body != http.NoBody {
		var err error
		raw, err = io.ReadAll(out.Body)
		out.Body.Close()
		if err != nil {
			return nil, err
		}
		if profile != "" {
			raw = withUCPMeta(raw, profile)
		}
		out.Body = io.NopCloser(bytes.NewReader(raw))
		out.ContentLength = int64(len(raw))
		out.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(raw)), nil }
	}
	if profile != "" {
		out.Header.Set("UCP-Agent", ucpAgentHeader(profile))
	}
	sess := t.s.session(c, t.thread, renew)
	jwt, err := t.s.sessionJWT(req.Context(), c, sess, req.Method, bare(req.URL))
	if err != nil {
		log.Printf("[poppy] %s: %v; sending without the Session header", c.Domain, err)
		return t.base.RoundTrip(out)
	}
	out.Header.Set("Poppy-Session", jwt)
	out.Header.Set("Poppy-Version", sess.version)
	if sess.ext != "" {
		out.Header.Set("Poppy-Extensions", sess.ext)
	}
	t.s.signOperator(req.Context(), out, raw, profile)
	return t.base.RoundTrip(out)
}

// peekProtocolError reads a 400's error code, leaving the body readable.
func peekProtocolError(resp *http.Response) string {
	if resp.StatusCode != http.StatusBadRequest {
		return ""
	}
	head, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head), resp.Body), resp.Body}
	if err != nil {
		return ""
	}
	var body struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(head, &body) != nil {
		return ""
	}
	return body.Error
}
