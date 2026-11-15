package poppy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Discovery: spec section 3. A Company is the chosen poppy.json, checked
// against the host that served it and against its OAuth issuer.

// implemented are the protocol versions this agent speaks. 0.4 is what
// Shopify stores serve; its discovery and Session header are 1.0's.
var implemented = []string{"1.0", "0.4"}

const cacheTTL = 10 * time.Minute

// ErrNoDocument means the domain publishes no poppy.json: it isn't a
// Poppy Company, which is an answer, not a failure.
var ErrNoDocument = errors.New("poppy: the domain publishes no poppy.json")

// Company is one discovered, verified Company.
type Company struct {
	Domain       string         // organization.domain, as served
	Name         string         // organization.name
	DocVersion   string         // the chosen document's protocol_version
	Version      string         // what we send in Poppy-Version
	DocURL       string         // where the chosen document came from
	Doc          map[string]any // the chosen document
	Issuer       string         // "" without one
	Identifier   string         // issuer, or https://{lowercase domain}
	SignIn       bool           // issuer present and auth.disabled not set
	Extensions   string         // Poppy-Extensions value, "" for none
	fetchedAt    time.Time
	openAPI      []openAPIDoc // loaded on demand (dest.go)
	openAPIReady bool
	ucp          []string // UCP service endpoints (dest.go)
	ucpVersion   string   // the UCP version both sides speak; "" = none (ucp.go)
	ucpReady     bool
}

type version struct{ major, minor int }

func parseVersion(v string) (version, bool) {
	a, b, ok := strings.Cut(v, ".")
	if !ok {
		return version{}, false
	}
	ma, err1 := strconv.Atoi(a)
	mi, err2 := strconv.Atoi(b)
	if err1 != nil || err2 != nil || ma < 0 || mi < 0 {
		return version{}, false
	}
	return version{ma, mi}, true
}

func (v version) less(o version) bool {
	return v.major < o.major || (v.major == o.major && v.minor < o.minor)
}

// ours returns the implemented version compatible with v (3.4: same
// major, and before 1.0 the same minor).
func ours(v string) (string, bool) {
	pv, ok := parseVersion(v)
	if !ok {
		return "", false
	}
	for _, impl := range implemented {
		iv, _ := parseVersion(impl)
		if iv.major == pv.major && (pv.major != 0 || iv.minor == pv.minor) {
			return impl, true
		}
	}
	return "", false
}

// normalizeDomain accepts "example.com", "Example.com:8443" or a URL and
// returns the host[:port] to discover.
func normalizeDomain(in string) (string, error) {
	in = strings.TrimSpace(in)
	if strings.Contains(in, "://") {
		u, err := url.Parse(in)
		if err != nil || u.Host == "" {
			return "", fmt.Errorf("poppy: %q is not a domain", in)
		}
		in = u.Host
	}
	in = strings.TrimSuffix(strings.ToLower(in), ".")
	if in == "" || strings.ContainsAny(in, "/?#@ ") {
		return "", fmt.Errorf("poppy: %q is not a domain", in)
	}
	return strings.TrimSuffix(in, ":443"), nil
}

// servedHost is the URL's host with its port only when that isn't 443.
func servedHost(u *url.URL) string {
	h := strings.ToLower(u.Host)
	return strings.TrimSuffix(h, ":443")
}

func sameHost(a, b string) bool {
	return strings.EqualFold(strings.TrimSuffix(a, ":443"), strings.TrimSuffix(b, ":443"))
}

// Discover returns the Company at domain, from the cache unless fresh.
func (s *Service) Discover(ctx context.Context, domain string, fresh bool) (*Company, error) {
	d, err := normalizeDomain(domain)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if c := s.companies[d]; c != nil && !fresh && s.now().Sub(c.fetchedAt) < cacheTTL {
		s.mu.Unlock()
		return c, nil
	}
	s.mu.Unlock()
	c, err := s.discover(ctx, d)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.companies == nil {
		s.companies = map[string]*Company{}
	}
	s.companies[d] = c
	s.companies[strings.ToLower(c.Domain)] = c
	s.mu.Unlock()
	return c, nil
}

func (s *Service) discover(ctx context.Context, domain string) (*Company, error) {
	wellKnown := "https://" + domain + "/.well-known/poppy.json"
	f, err := s.getDoc(ctx, wellKnown, true, docLimit)
	if err != nil {
		return nil, fmt.Errorf("poppy: fetching %s: %w", wellKnown, err)
	}
	if f.status == http.StatusNotFound || f.status == http.StatusGone {
		return nil, ErrNoDocument
	}
	if f.status != http.StatusOK {
		return nil, fmt.Errorf("poppy: %s answered HTTP %d", wellKnown, f.status)
	}
	// Section 3: the last URL's path is exactly the well-known one, no query.
	if f.final.Path != "/.well-known/poppy.json" || f.final.RawQuery != "" || f.final.Scheme != "https" {
		return nil, fmt.Errorf("poppy: %s redirected to %s, which isn't a poppy.json location", wellKnown, f.final.Redacted())
	}
	host := servedHost(f.final)
	doc, err := parseDoc(f.body, host)
	if err != nil {
		return nil, err
	}

	// 3.4: the newest version compatible with one we implement.
	docVersion, _ := doc["protocol_version"].(string)
	chosen, chosenURL := "", f.final.String()
	candidates := map[string]string{docVersion: chosenURL}
	if sv, ok := doc["supported_versions"].(map[string]any); ok {
		for v, raw := range sv {
			if u, ok := raw.(string); ok {
				if _, dup := candidates[v]; !dup {
					candidates[v] = u
				}
			}
		}
	}
	var best version
	for v := range candidates {
		pv, ok := parseVersion(v)
		if _, compat := ours(v); !ok || !compat {
			continue
		}
		if chosen == "" || best.less(pv) {
			chosen, best = v, pv
		}
	}
	if chosen == "" {
		return nil, fmt.Errorf("poppy: %s serves protocol versions %s; Alma speaks %s", host, strings.Join(sortedKeys(candidates), ", "), strings.Join(implemented, ", "))
	}
	if chosen != docVersion {
		chosenURL = candidates[chosen]
		u, err := url.Parse(chosenURL)
		if err != nil || u.Scheme != "https" || !sameHost(u.Host, f.final.Host) {
			return nil, fmt.Errorf("poppy: the %s document %q isn't an https URL on %s", chosen, chosenURL, host)
		}
		vf, err := s.getDoc(ctx, chosenURL, false, docLimit)
		if err != nil {
			return nil, fmt.Errorf("poppy: fetching the %s document: %w", chosen, err)
		}
		if vf.status != http.StatusOK {
			return nil, fmt.Errorf("poppy: the %s document answered HTTP %d", chosen, vf.status)
		}
		vdoc, err := parseDoc(vf.body, host)
		if err != nil {
			return nil, err
		}
		if pv, _ := vdoc["protocol_version"].(string); pv != chosen {
			return nil, fmt.Errorf("poppy: the document listed for %s says protocol_version %q", chosen, pv)
		}
		if _, has := vdoc["supported_versions"]; has {
			return nil, fmt.Errorf("poppy: the %s document lists supported_versions of its own", chosen)
		}
		doc = vdoc
	}
	sent, _ := ours(chosen)

	org, _ := doc["organization"].(map[string]any)
	c := &Company{
		Domain:     org["domain"].(string),
		DocVersion: chosen,
		Version:    sent,
		DocURL:     chosenURL,
		Doc:        doc,
		fetchedAt:  s.now(),
	}
	c.Name, _ = org["name"].(string)

	auth, _ := doc["auth"].(map[string]any)
	declared, _ := auth["issuer"].(string)
	disabled, _ := auth["disabled"].(bool)
	issuer, err := s.findIssuer(ctx, c.Domain, declared)
	if err != nil {
		return nil, err
	}
	c.Issuer = issuer
	c.SignIn = issuer != "" && !disabled
	if issuer != "" {
		c.Identifier = issuer
	} else {
		c.Identifier = "https://" + strings.ToLower(c.Domain)
	}
	if hasExtension(doc, "ucp", "1") {
		c.Extensions = `"ucp";v="1"`
	}
	return c, nil
}

// parseDoc checks the fields every version shares: a JSON object whose
// organization.domain is the host that served it (3.1).
func parseDoc(body []byte, host string) (map[string]any, error) {
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("poppy: poppy.json from %s isn't a JSON object: %w", host, err)
	}
	if v, _ := doc["protocol_version"].(string); v == "" {
		return nil, fmt.Errorf("poppy: poppy.json from %s has no protocol_version", host)
	}
	org, _ := doc["organization"].(map[string]any)
	d, _ := org["domain"].(string)
	if d == "" {
		return nil, fmt.Errorf("poppy: poppy.json from %s has no organization.domain", host)
	}
	if !sameHost(d, host) {
		return nil, fmt.Errorf("poppy: poppy.json served by %s speaks for %s; it can't be used", host, d)
	}
	return doc, nil
}

// findIssuer is 3.2: the protected resource metadata names the issuer,
// and the issuer's metadata lists the domain. Errors never fall back to
// the domain identifier.
func (s *Service) findIssuer(ctx context.Context, domain, declared string) (string, error) {
	resource := "https://" + strings.ToLower(domain)
	prmURL := resource + "/.well-known/oauth-protected-resource"
	f, err := s.getDoc(ctx, prmURL, false, docLimit)
	if err != nil {
		return "", fmt.Errorf("poppy: fetching %s: %w", prmURL, err)
	}
	if f.status == http.StatusNotFound {
		if declared != "" {
			return "", fmt.Errorf("poppy: poppy.json names issuer %s, but %s has no protected resource metadata", declared, domain)
		}
		return "", nil
	}
	if f.status != http.StatusOK {
		return "", fmt.Errorf("poppy: %s answered HTTP %d", prmURL, f.status)
	}
	var prm struct {
		Resource             string `json:"resource"`
		AuthorizationServers []any  `json:"authorization_servers"`
	}
	if err := json.Unmarshal(f.body, &prm); err != nil {
		return "", fmt.Errorf("poppy: %s isn't valid metadata: %w", prmURL, err)
	}
	if !sameResource(prm.Resource, resource) {
		return "", fmt.Errorf("poppy: %s names resource %q, not %s", prmURL, prm.Resource, resource)
	}
	var servers []string
	for _, a := range prm.AuthorizationServers {
		str, ok := a.(string)
		if !ok {
			return "", fmt.Errorf("poppy: %s lists an authorization server that isn't a string", prmURL)
		}
		servers = append(servers, str)
	}
	var issuer string
	switch {
	case len(servers) == 0:
		if declared != "" {
			return "", fmt.Errorf("poppy: poppy.json names issuer %s, but %s lists no authorization server", declared, domain)
		}
		return "", nil
	case len(servers) == 1:
		if declared != "" && declared != servers[0] {
			return "", fmt.Errorf("poppy: poppy.json names issuer %s, but %s lists %s", declared, domain, servers[0])
		}
		issuer = servers[0]
	default:
		if declared == "" {
			return "", fmt.Errorf("poppy: %s lists %d authorization servers and poppy.json doesn't name one in auth.issuer", domain, len(servers))
		}
		found := false
		for _, a := range servers {
			found = found || a == declared
		}
		if !found {
			return "", fmt.Errorf("poppy: poppy.json names issuer %s, which %s doesn't list", declared, domain)
		}
		issuer = declared
	}

	iu, err := url.Parse(issuer)
	if err != nil || iu.Scheme != "https" || iu.Host == "" || iu.RawQuery != "" || iu.Fragment != "" {
		return "", fmt.Errorf("poppy: issuer %q isn't an https URL", issuer)
	}
	// RFC 8414 §3.1: the well-known segment goes between host and path.
	metaURL := "https://" + iu.Host + "/.well-known/oauth-authorization-server" + strings.TrimSuffix(iu.EscapedPath(), "/")
	mf, err := s.getDoc(ctx, metaURL, false, docLimit)
	if err != nil {
		return "", fmt.Errorf("poppy: fetching %s: %w", metaURL, err)
	}
	if mf.status != http.StatusOK {
		return "", fmt.Errorf("poppy: %s answered HTTP %d", metaURL, mf.status)
	}
	var meta struct {
		Issuer             string `json:"issuer"`
		ProtectedResources []any  `json:"protected_resources"`
	}
	if err := json.Unmarshal(mf.body, &meta); err != nil {
		return "", fmt.Errorf("poppy: %s isn't valid metadata: %w", metaURL, err)
	}
	if meta.Issuer != issuer {
		return "", fmt.Errorf("poppy: %s says issuer %q, not %q", metaURL, meta.Issuer, issuer)
	}
	for _, r := range meta.ProtectedResources {
		if str, ok := r.(string); ok && sameResource(str, resource) {
			return issuer, nil
		}
	}
	return "", fmt.Errorf("poppy: issuer %s doesn't list %s in protected_resources, so it doesn't vouch for this domain", issuer, resource)
}

// sameResource compares resource identifiers as RFC 9728 §3.3 does,
// after lowercasing scheme and host.
func sameResource(a, b string) bool {
	ua, err1 := url.Parse(a)
	ub, err2 := url.Parse(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host) &&
		ua.Path == ub.Path && ua.RawQuery == ub.RawQuery && ua.Fragment == ub.Fragment && ua.User == nil
}

func hasExtension(doc map[string]any, name, ver string) bool {
	ext, _ := doc["extensions"].(map[string]any)
	entries, _ := ext[name].([]any)
	for _, e := range entries {
		m, _ := e.(map[string]any)
		if v, _ := m["version"].(string); v == ver {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
