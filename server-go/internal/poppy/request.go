package poppy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Request is one call to a Company endpoint or page, made for the agent.
type Request struct {
	Domain   string            `json:"domain"`
	Method   string            `json:"method"`
	URL      string            `json:"url"`
	Headers  map[string]string `json:"headers"`
	Body     string            `json:"body"`
	ThreadID string            `json:"threadId"`
}

// Response is what the agent gets back.
type Response struct {
	Status    int               `json:"status"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers"`
	Body      string            `json:"body"`
	Truncated bool              `json:"truncated,omitempty"`
	Kind      string            `json:"destination"`
	Note      string            `json:"note,omitempty"`
}

// ErrNotDestination is a URL this Company's Session header may not go to.
var ErrNotDestination = errors.New("poppy: not a Session destination")

// ErrBadRequest is a request the caller has to change.
var ErrBadRequest = errors.New("poppy: bad request")

// ErrNotOffered is something the Company's poppy.json doesn't list.
var ErrNotOffered = errors.New("poppy: not offered")

// headers the caller may not set: the Session headers are ours, and no
// token or cookie travels without the sign-in this version leaves out.
var reserved = map[string]bool{
	"poppy-session": true, "poppy-version": true, "poppy-extensions": true,
	"authorization": true, "cookie": true, "host": true, "content-length": true,
	"dpop": true, "signature": true, "signature-input": true, "signature-agent": true,
	"ucp-agent": true, "content-digest": true,
}

// Do sends r with the Session header, handling session_ended and
// version_unsupported once each as 5.5 and 3.4 say.
func (s *Service) Do(ctx context.Context, r Request) (*Response, error) {
	method := strings.ToUpper(strings.TrimSpace(r.Method))
	if method == "" {
		method = http.MethodGet
	}
	u, err := url.Parse(r.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, fmt.Errorf("%w: %q is not an https URL", ErrNotDestination, r.URL)
	}
	u.Fragment = ""
	domain := r.Domain
	if domain == "" {
		domain = u.Host
	}
	for k := range r.Headers {
		if reserved[strings.ToLower(k)] {
			return nil, fmt.Errorf("%w: the %s header is set by Alma, not the caller", ErrBadRequest, k)
		}
	}
	c, err := s.Discover(ctx, domain, false)
	if err != nil {
		return nil, err
	}
	kind, err := s.match(ctx, c, method, u)
	if err != nil {
		return nil, err
	}
	if kind == notDest {
		return nil, fmt.Errorf("%w: %s isn't an endpoint %s lists, a request its APIs describe, or a page on %s", ErrNotDestination, bare(u), c.Domain, c.Domain)
	}

	sess := s.session(c, r.ThreadID, false)
	resp, err := s.send(ctx, c, sess, kind, method, u, r)
	if err != nil {
		return nil, err
	}
	switch protocolError(resp) {
	case "session_ended":
		sess = s.session(c, r.ThreadID, true)
		again, err := s.send(ctx, c, sess, kind, method, u, r)
		if err != nil {
			return nil, err
		}
		again.Note = "the Session had ended; Alma started a new one and sent the request again"
		return again, nil
	case "version_unsupported":
		fresh, err := s.Discover(ctx, domain, true)
		if err != nil {
			return nil, err
		}
		if fresh.Version == c.Version {
			resp.Note = "the Company doesn't accept Poppy-Version " + c.Version + " and serves no other version Alma speaks"
			return resp, nil
		}
		if kind, err = s.match(ctx, fresh, method, u); err != nil || kind == notDest {
			resp.Note = "the Company moved to version " + fresh.DocVersion + ", where this URL isn't a destination"
			return resp, nil
		}
		sess = s.session(fresh, r.ThreadID, true)
		again, err := s.send(ctx, fresh, sess, kind, method, u, r)
		if err != nil {
			return nil, err
		}
		again.Note = "the Company changed protocol version; Alma started a new Session in " + fresh.Version
		return again, nil
	case "invalid_session":
		resp.Note = "the Company rejected Alma's Session header (invalid_session); a retry won't help"
	}
	return resp, nil
}

// protocolError is the error code of a 400 with a JSON body.
func protocolError(r *Response) string {
	if r.Status != http.StatusBadRequest {
		return ""
	}
	var body struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(r.Body), &body) != nil {
		return ""
	}
	return body.Error
}

func (s *Service) send(ctx context.Context, c *Company, sess session, kind destKind, method string, u *url.URL, r Request) (*Response, error) {
	ctx, cancel := context.WithTimeout(ctx, reqTimeout)
	defer cancel()
	client := s.client(false)
	cur := *u
	body := []byte(r.Body)
	signed := true
	// A UCP service: the platform profile in UCP-Agent and, for MCP, in meta.
	profile := ""
	if kind == protocol {
		profile = s.ucpProfile(c, u)
	}
	if profile != "" {
		body = withUCPMeta(body, profile)
	}
	for hop := 0; ; hop++ {
		req, err := http.NewRequestWithContext(ctx, method, cur.String(), bytesOrNil(body))
		if err != nil {
			return nil, err
		}
		for k, v := range r.Headers {
			req.Header.Set(k, v)
		}
		if req.Header.Get("User-Agent") == "" {
			req.Header.Set("User-Agent", userAgent)
		}
		if signed {
			jwt, err := s.sessionJWT(ctx, c, sess, method, bare(&cur))
			if err != nil {
				return nil, err
			}
			req.Header.Set("Poppy-Session", jwt)
			req.Header.Set("Poppy-Version", sess.version)
			if profile != "" {
				req.Header.Set("UCP-Agent", ucpAgentHeader(profile))
			}
			if sess.ext != "" {
				req.Header.Set("Poppy-Extensions", sess.ext)
			}
			s.signOperator(ctx, req, body, profile)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		loc := resp.Header.Get("Location")
		redirect := resp.StatusCode >= 300 && resp.StatusCode < 400 && loc != ""
		// Website pages follow GET/HEAD redirects, re-signing only while
		// the host is still organization.domain (5.2). A protocol endpoint's
		// redirect goes back to the agent unfollowed (section 3).
		if redirect && kind == website && (method == http.MethodGet || method == http.MethodHead) && hop < maxRedirects {
			next, err := cur.Parse(loc)
			resp.Body.Close()
			if err != nil || next.Scheme != "https" {
				return nil, fmt.Errorf("poppy: %s redirected to %q, which isn't https", cur.Redacted(), loc)
			}
			next.Fragment = ""
			cur = *next
			signed = signed && sameHost(cur.Host, c.Domain)
			continue
		}
		out, err := readResponse(resp)
		if err != nil {
			return nil, err
		}
		out.URL = cur.String()
		out.Kind = kind.String()
		if redirect && kind == protocol {
			out.Note = "a protocol endpoint redirected; Alma doesn't follow it with the Session header"
		}
		return out, nil
	}
}

func bytesOrNil(b []byte) io.Reader {
	if len(b) == 0 {
		return nil
	}
	return bytes.NewReader(b)
}

func readResponse(resp *http.Response) (*Response, error) {
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, responseLimit+1))
	if err != nil {
		return nil, err
	}
	out := &Response{Status: resp.StatusCode, Headers: map[string]string{}}
	if len(raw) > responseLimit {
		raw, out.Truncated = raw[:responseLimit], true
	}
	out.Body = string(raw)
	for k, v := range resp.Header {
		if strings.EqualFold(k, "Set-Cookie") {
			continue
		}
		out.Headers[strings.ToLower(k)] = strings.Join(v, ", ")
	}
	return out, nil
}

// Tasks is GET {tasks.endpoint} (section 9), with no access token. It
// remembers the feedback endpoint the answer names, which becomes a
// Session destination (5.2).
func (s *Service) Tasks(ctx context.Context, domain, thread string) (*Response, error) {
	c, err := s.Discover(ctx, domain, false)
	if err != nil {
		return nil, err
	}
	tasks, _ := c.Doc["tasks"].(map[string]any)
	ep, _ := tasks["endpoint"].(string)
	if ep == "" {
		return nil, fmt.Errorf("%w: %s lists no tasks endpoint", ErrNotOffered, c.Domain)
	}
	resp, err := s.Do(ctx, Request{Domain: domain, Method: http.MethodGet, URL: ep, ThreadID: thread})
	if err != nil {
		return nil, err
	}
	if resp.Status == http.StatusOK {
		var body struct {
			Feedback struct {
				Endpoint string `json:"endpoint"`
			} `json:"feedback"`
		}
		if json.Unmarshal([]byte(resp.Body), &body) == nil {
			if b, ok := bareString(body.Feedback.Endpoint); ok {
				s.mu.Lock()
				if s.feedback == nil {
					s.feedback = map[string]string{}
				}
				s.feedback[c.Identifier] = b
				s.mu.Unlock()
			}
		}
	}
	return resp, nil
}
