package poppy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Where a Company's Session JWT may go (5.2): the endpoints poppy.json
// lists or the protocol derives, the request URLs its APIs describe, and
// pages of its website on exactly organization.domain. Nowhere else.

type destKind int

const (
	notDest  destKind = iota
	protocol          // never follow a redirect with the header
	website           // re-sign per hop while the host stays the same
)

func (k destKind) String() string {
	switch k {
	case protocol:
		return "endpoint"
	case website:
		return "website"
	}
	return "none"
}

// bare is the URL without query or fragment, as htu has it.
func bare(u *url.URL) string {
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host) + p
}

func bareString(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", false
	}
	return strings.TrimSuffix(bare(u), "/"), true
}

// listed is every endpoint poppy.json names, with whether paths below it
// count (conversation routes, 8.2) or only the URL itself.
func (c *Company) listed() (exact []string, prefix []string) {
	add := func(list *[]string, raw string) {
		if b, ok := bareString(raw); ok {
			*list = append(*list, b)
		}
	}
	if agent, ok := c.Doc["agent"].(map[string]any); ok {
		protos, _ := agent["protocols"].([]any)
		for _, p := range protos {
			m, _ := p.(map[string]any)
			// A "poppy" conversation endpoint; other types (UCP's entry
			// points at its profile) are description documents.
			if t, _ := m["type"].(string); t == "poppy" {
				if ep, _ := m["endpoint"].(string); ep != "" {
					add(&exact, ep)
					add(&prefix, ep)
				}
			}
		}
	}
	if tasks, ok := c.Doc["tasks"].(map[string]any); ok {
		if ep, _ := tasks["endpoint"].(string); ep != "" {
			add(&exact, ep)
		}
	}
	if web, ok := c.Doc["web"].(map[string]any); ok {
		if ep, _ := web["browser_session_endpoint"].(string); ep != "" {
			add(&exact, strings.TrimSuffix(ep, "/")+"/authorize")
		}
	}
	apis, _ := c.Doc["apis"].([]any)
	for _, a := range apis {
		m, _ := a.(map[string]any)
		if t, _ := m["type"].(string); t == "mcp" {
			if u, _ := m["url"].(string); u != "" {
				add(&exact, u)
			}
		}
	}
	// Extension endpoints listed in poppy.json itself.
	if ext, ok := c.Doc["extensions"].(map[string]any); ok {
		for _, entries := range ext {
			list, _ := entries.([]any)
			for _, e := range list {
				m, _ := e.(map[string]any)
				if ep, _ := m["endpoint"].(string); ep != "" {
					add(&exact, ep)
					add(&prefix, ep)
				}
			}
		}
	}
	return exact, prefix
}

// match decides whether u may carry this Company's Session header.
func (s *Service) match(ctx context.Context, c *Company, method string, u *url.URL) (destKind, error) {
	if u.Scheme != "https" || u.User != nil {
		return notDest, nil
	}
	target := strings.TrimSuffix(bare(u), "/")
	exact, prefix := c.listed()
	for _, e := range exact {
		if target == e {
			return protocol, nil
		}
	}
	for _, p := range prefix {
		if strings.HasPrefix(target, p+"/") {
			return protocol, nil
		}
	}
	s.mu.Lock()
	feedback := s.feedback[c.Identifier]
	s.mu.Unlock()
	if feedback != "" && target == feedback {
		return protocol, nil
	}
	if err := s.loadUCP(ctx, c); err != nil {
		return notDest, err
	}
	s.mu.Lock()
	ucp := c.ucp
	s.mu.Unlock()
	for _, ep := range ucp {
		if target == ep || strings.HasPrefix(target, ep+"/") {
			return protocol, nil
		}
	}
	if err := s.loadOpenAPI(ctx, c); err != nil {
		return notDest, err
	}
	s.mu.Lock()
	docs := c.openAPI
	s.mu.Unlock()
	for _, d := range docs {
		if d.matches(method, u) {
			return protocol, nil
		}
	}
	// Website pages: exactly organization.domain, not its well-known documents.
	if sameHost(u.Host, c.Domain) && !strings.HasPrefix(u.EscapedPath(), "/.well-known/") {
		return website, nil
	}
	return notDest, nil
}

// loadUCP reads the UCP profile (UCP extension 3) once per discovery: on
// organization.domain, no redirects, and its https service endpoints.
func (s *Service) loadUCP(ctx context.Context, c *Company) error {
	s.mu.Lock()
	ready := c.ucpReady
	s.mu.Unlock()
	if ready || c.Extensions == "" {
		return nil
	}
	profile := "https://" + strings.ToLower(c.Domain) + "/.well-known/ucp"
	var eps []string
	var version string
	f, err := s.getDoc(ctx, profile, false, docLimit)
	if err != nil {
		return fmt.Errorf("poppy: fetching %s: %w", profile, err)
	}
	if f.status == http.StatusOK {
		var p struct {
			UCP struct {
				Version           string            `json:"version"`
				SupportedVersions map[string]string `json:"supported_versions"`
				Services          map[string][]struct {
					Endpoint string `json:"endpoint"`
				} `json:"services"`
			} `json:"ucp"`
		}
		if json.Unmarshal(f.body, &p) == nil {
			version = selectUCPVersion(p.UCP.Version, p.UCP.SupportedVersions)
			for _, list := range p.UCP.Services {
				for _, svc := range list {
					if b, ok := bareString(svc.Endpoint); ok && !slices.Contains(eps, b) {
						eps = append(eps, b)
					}
				}
			}
		}
	}
	s.mu.Lock()
	c.ucp, c.ucpVersion, c.ucpReady = eps, version, true
	s.mu.Unlock()
	return nil
}

// openAPIDoc is one OpenAPI description reduced to its operations.
type openAPIDoc struct {
	ops []openAPIOp
}

type openAPIOp struct {
	base    *url.URL // a server URL, variables at their defaults
	path    []string // the path template's segments
	methods map[string]bool
}

func (d openAPIDoc) matches(method string, u *url.URL) bool {
	for _, op := range d.ops {
		if !strings.EqualFold(op.base.Host, u.Host) || op.base.Scheme != u.Scheme {
			continue
		}
		if len(op.methods) > 0 && !op.methods[strings.ToLower(method)] {
			continue
		}
		basePath := strings.Trim(op.base.Path, "/")
		reqPath := strings.Trim(u.Path, "/")
		if basePath != "" {
			if reqPath != basePath && !strings.HasPrefix(reqPath, basePath+"/") {
				continue
			}
			reqPath = strings.TrimPrefix(strings.TrimPrefix(reqPath, basePath), "/")
		}
		segs := []string{}
		if reqPath != "" {
			segs = strings.Split(reqPath, "/")
		}
		if len(segs) != len(op.path) {
			continue
		}
		ok := true
		for i, t := range op.path {
			if strings.HasPrefix(t, "{") && strings.HasSuffix(t, "}") {
				if segs[i] == "" {
					ok = false
					break
				}
				continue
			}
			if t != segs[i] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func (s *Service) loadOpenAPI(ctx context.Context, c *Company) error {
	s.mu.Lock()
	ready := c.openAPIReady
	s.mu.Unlock()
	if ready {
		return nil
	}
	var docs []openAPIDoc
	apis, _ := c.Doc["apis"].([]any)
	for _, a := range apis {
		m, _ := a.(map[string]any)
		if t, _ := m["type"].(string); t != "openapi" {
			continue
		}
		raw, _ := m["url"].(string)
		du, err := url.Parse(raw)
		if err != nil || du.Scheme != "https" {
			continue
		}
		f, err := s.getDoc(ctx, raw, false, openAPILimit)
		if err != nil {
			return fmt.Errorf("poppy: fetching the OpenAPI description %s: %w", raw, err)
		}
		if f.status != http.StatusOK {
			continue
		}
		if d, ok := parseOpenAPI(f.body, du); ok {
			docs = append(docs, d)
		}
	}
	s.mu.Lock()
	c.openAPI, c.openAPIReady = docs, true
	s.mu.Unlock()
	return nil
}

var httpMethods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

func parseOpenAPI(body []byte, docURL *url.URL) (openAPIDoc, bool) {
	var spec map[string]any
	if err := json.Unmarshal(body, &spec); err != nil {
		if err := yaml.Unmarshal(body, &spec); err != nil {
			return openAPIDoc{}, false
		}
	}
	top := serverURLs(spec["servers"], docURL)
	if len(top) == 0 {
		top = []*url.URL{docURL.ResolveReference(&url.URL{Path: "/"})}
	}
	var d openAPIDoc
	paths, _ := spec["paths"].(map[string]any)
	for p, item := range paths {
		pi, _ := item.(map[string]any)
		segs := []string{}
		if t := strings.Trim(p, "/"); t != "" {
			segs = strings.Split(t, "/")
		}
		pathServers := serverURLs(pi["servers"], docURL)
		if len(pathServers) == 0 {
			pathServers = top
		}
		for _, m := range httpMethods {
			op, ok := pi[m].(map[string]any)
			if !ok {
				continue
			}
			servers := serverURLs(op["servers"], docURL)
			if len(servers) == 0 {
				servers = pathServers
			}
			for _, base := range servers {
				if base.Scheme != "https" {
					continue
				}
				d.ops = append(d.ops, openAPIOp{base: base, path: segs, methods: map[string]bool{m: true}})
			}
		}
	}
	return d, true
}

// serverURLs resolves an OpenAPI servers list against the description's
// URL, with each variable at its default.
func serverURLs(v any, docURL *url.URL) []*url.URL {
	list, _ := v.([]any)
	var out []*url.URL
	for _, e := range list {
		m, _ := e.(map[string]any)
		raw, _ := m["url"].(string)
		if raw == "" {
			continue
		}
		vars, _ := m["variables"].(map[string]any)
		for name, def := range vars {
			dm, _ := def.(map[string]any)
			val, _ := dm["default"].(string)
			raw = strings.ReplaceAll(raw, "{"+name+"}", val)
		}
		if strings.Contains(raw, "{") {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		out = append(out, docURL.ResolveReference(u))
	}
	return out
}
