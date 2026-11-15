package poppy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"time"

	"github.com/yetone/alma/server-go/internal/providers"
)

// Fetching follows the spec's rules for URLs a Company gives us (section 3,
// 10.1): HTTPS only, no loopback / private / link-local addresses unless
// configured for testing, bounded bodies and time, no cookies.

const (
	docLimit      = 256 << 10 // poppy.json, metadata, UCP profile
	openAPILimit  = 4 << 20
	responseLimit = 4 << 20 // what a request hands back to the agent
	maxRedirects  = 5
	docTimeout    = 15 * time.Second
	reqTimeout    = 90 * time.Second
)

var errNotHTTPS = errors.New("poppy: not an https URL")

// guard refuses plain HTTP and, unless allowPrivate, hosts that resolve to
// an address inside this machine or its network. A host that doesn't
// resolve here (a proxy resolves it) passes; the proxy's network is not ours.
type guard struct {
	base         http.RoundTripper
	allowPrivate bool
}

func (g guard) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" {
		return nil, fmt.Errorf("%w: %s", errNotHTTPS, req.URL.Redacted())
	}
	if !g.allowPrivate {
		if err := checkHost(req.Context(), req.URL.Hostname()); err != nil {
			return nil, err
		}
	}
	return g.base.RoundTrip(req)
}

func checkHost(ctx context.Context, host string) error {
	if ip, err := netip.ParseAddr(host); err == nil {
		return checkIP(host, ip)
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil
	}
	for _, ip := range ips {
		if err := checkIP(host, ip); err != nil {
			return err
		}
	}
	return nil
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

func checkIP(host string, ip netip.Addr) error {
	ip = ip.Unmap()
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() || cgnat.Contains(ip) {
		return fmt.Errorf("poppy: %s resolves to %s, a local or private address", host, ip)
	}
	return nil
}

func (s *Service) transport() http.RoundTripper {
	base := s.Transport
	if base == nil {
		if s.DB != nil {
			base = providers.GlobalTransport{DB: s.DB}
		} else {
			t := http.DefaultTransport.(*http.Transport).Clone()
			base = t
		}
	}
	return guard{base: base, allowPrivate: s.AllowPrivate}
}

// client follows redirects only when follow is set (poppy.json discovery
// and website pages), and then only to https URLs (the guard refuses the
// rest).
func (s *Service) client(follow bool) *http.Client {
	return &http.Client{
		Transport: s.transport(),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if !follow {
				return http.ErrUseLastResponse
			}
			if len(via) >= maxRedirects {
				return errors.New("poppy: too many redirects")
			}
			if req.URL.Scheme != "https" {
				return fmt.Errorf("%w: redirect to %s", errNotHTTPS, req.URL.Redacted())
			}
			return nil
		},
	}
}

type fetched struct {
	status int
	body   []byte
	final  *url.URL
	header http.Header
}

// getDoc GETs a description document: no Session header, JSON accepted.
func (s *Service) getDoc(ctx context.Context, raw string, follow bool, limit int64) (*fetched, error) {
	ctx, cancel := context.WithTimeout(ctx, docTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.client(follow).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("poppy: %s is larger than %d bytes", raw, limit)
	}
	return &fetched{status: resp.StatusCode, body: body, final: resp.Request.URL, header: resp.Header}, nil
}

const userAgent = "Alma (+https://alma.now)"
