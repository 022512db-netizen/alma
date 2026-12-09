package mcpoauth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The port of @modelcontextprotocol/sdk 1.24.3's client/auth.js auth(), for
// the provider mcp-oauth-service.ts gives it (no fetchFn, no
// validateResourceURL, no addClientAuthentication, no prepareTokenRequest,
// no clientMetadataUrl).

const protocolVersion = "2025-11-25" // LATEST_PROTOCOL_VERSION

// oauthError is an OAuthError subclass: code is its errorCode.
type oauthError struct{ code, msg string }

func (e *oauthError) Error() string { return e.msg }

var oauthCodes = map[string]bool{
	"invalid_request": true, "invalid_client": true, "invalid_grant": true, "unauthorized_client": true,
	"unsupported_grant_type": true, "invalid_scope": true, "access_denied": true, "server_error": true,
	"temporarily_unavailable": true, "unsupported_response_type": true, "unsupported_token_type": true,
	"invalid_token": true, "method_not_allowed": true, "too_many_requests": true,
	"invalid_client_metadata": true, "insufficient_scope": true, "invalid_target": true,
}

func oauthCode(err error) string {
	var e *oauthError
	if errors.As(err, &e) {
		return e.code
	}
	return ""
}

// response is a fetch Response, read whole.
type response struct {
	status int
	body   []byte
}

func (r *response) ok() bool { return r.status >= 200 && r.status < 300 }

// errFetch is undici's TypeError for a request that got no response.
var errFetch = errors.New("fetch failed")

func (m *Manager) fetch(ctx context.Context, method, u string, headers [][2]string, body []byte) (*response, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, errFetch
	}
	// A connection's own headers first (the fetchFn of a 401's auth);
	// one the SDK sets too is appended to, as Headers does.
	extra, _ := ctx.Value(headersKey{}).([][2]string)
	for _, h := range extra {
		req.Header.Add(h[0], h[1])
	}
	for _, h := range headers {
		if v := req.Header.Values(h[0]); len(v) > 0 {
			req.Header.Set(h[0], strings.Join(v, ", ")+", "+h[1])
			continue
		}
		req.Header.Set(h[0], h[1])
	}
	// undici's defaults (Go's transport adds and undoes gzip itself).
	for _, d := range [][2]string{{"Accept", "*/*"}, {"Accept-Language", "*"}, {"Sec-Fetch-Mode", "cors"}, {"User-Agent", "node"}} {
		if req.Header.Get(d[0]) == "" {
			req.Header.Set(d[0], d[1])
		}
	}
	resp, err := m.HTTP.Do(req)
	if err != nil {
		return nil, errFetch
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, errFetch
	}
	return &response{status: resp.StatusCode, body: b}, nil
}

// jsonBody is response.json().
func (r *response) json() (any, error) {
	v, err := jsonx.Parse(r.body)
	if err != nil {
		return nil, errors.New("SyntaxError: Unexpected token in JSON")
	}
	return v, nil
}

// fetchWithCorsRetry: a TypeError retries without the headers, then gives
// no response.
func (m *Manager) fetchWithCorsRetry(ctx context.Context, u string, headers [][2]string) *response {
	r, err := m.fetch(ctx, http.MethodGet, u, headers, nil)
	if err == nil {
		return r
	}
	if headers != nil {
		return m.fetchWithCorsRetry(ctx, u, nil)
	}
	return nil
}

// parseErrorResponse turns a failed response into an OAuthError.
func parseErrorResponse(r *response) error {
	body := string(jsonx.DecodeUTF8(r.body))
	v, err := jsonx.Parse(r.body)
	if err == nil {
		var o *jsonx.Object
		if o, err = parseObject(v, errorFields); err == nil {
			code := o.Val("error").(string)
			desc, _ := o.Val("error_description").(string)
			if !oauthCodes[code] {
				code = "server_error"
			}
			return &oauthError{code: code, msg: desc}
		}
	} else {
		err = errors.New("SyntaxError: Unexpected token in JSON")
	}
	return &oauthError{code: "server_error", msg: "HTTP " + strconv.Itoa(r.status) + ": Invalid OAuth error response: " + err.Error() + ". Raw body: " + body}
}

// clientInfo is OAuthClientInformationMixed.
type clientInfo struct {
	id         string
	secret     string
	hasSecret  bool
	authMethod string // token_endpoint_auth_method, from a registration

	issuedAt, secretExpires       float64
	hasIssuedAt, hasSecretExpires bool
}

// authOpts is the rest of auth()'s options: authorizationCode, and the
// resourceMetadataUrl (its href) and scope a 401 named.
type authOpts struct {
	code    *string
	metaURL string
	scope   string
}

// auth is auth(provider, {serverUrl, authorizationCode, resourceMetadataUrl, scope}).
func (m *Manager) auth(ctx context.Context, p *provider, serverURL wurl, opt authOpts) (string, error) {
	res, err := m.authInternal(ctx, p, serverURL, opt)
	if err == nil {
		return res, nil
	}
	switch oauthCode(err) {
	case "invalid_client", "unauthorized_client":
		if err := p.invalidate("all"); err != nil {
			return "", err
		}
		return m.authInternal(ctx, p, serverURL, opt)
	case "invalid_grant":
		if err := p.invalidate("tokens"); err != nil {
			return "", err
		}
		return m.authInternal(ctx, p, serverURL, opt)
	}
	return "", err
}

// discoverPRM is discoverOAuthProtectedResourceMetadata: nil on any error
// (authInternal ignores them).
// metaURL is the resourceMetadataUrl a 401 named: asked alone, with no
// fallback.
func (m *Manager) discoverPRM(ctx context.Context, issuer wurl, metaURL string) *jsonx.Object {
	const wk = "oauth-protected-resource"
	hdr := [][2]string{{"MCP-Protocol-Version", protocolVersion}}
	var r *response
	if metaURL != "" {
		r = m.fetchWithCorsRetry(ctx, metaURL, hdr)
	} else {
		pathname := strings.TrimSuffix(issuer.pathname(), "/")
		u := issuer.at("/.well-known/" + wk + pathname)
		r = m.fetchWithCorsRetry(ctx, u.href()+issuer.search(), hdr)
		if r == nil || r.status >= 400 && r.status < 500 && issuer.pathname() != "/" {
			r = m.fetchWithCorsRetry(ctx, issuer.at("/.well-known/"+wk).href(), hdr)
		}
	}
	if r == nil || !r.ok() {
		return nil
	}
	v, err := r.json()
	if err != nil {
		return nil
	}
	o, err := parseObject(v, prmFields)
	if err != nil {
		return nil
	}
	return o
}

// discoverASMetadata is discoverAuthorizationServerMetadata.
func (m *Manager) discoverASMetadata(ctx context.Context, as wurl) (*metadata, error) {
	type try struct{ url, typ string }
	var urls []try
	if as.pathname() == "/" {
		urls = []try{{"/.well-known/oauth-authorization-server", "oauth"}, {"/.well-known/openid-configuration", "oidc"}}
	} else {
		p := strings.TrimSuffix(as.pathname(), "/")
		urls = []try{
			{"/.well-known/oauth-authorization-server" + p, "oauth"},
			{"/.well-known/openid-configuration" + p, "oidc"},
			{p + "/.well-known/openid-configuration", "oidc"},
		}
	}
	hdr := [][2]string{{"MCP-Protocol-Version", protocolVersion}, {"Accept", "application/json"}}
	for _, t := range urls {
		u := as.at(t.url).href()
		r := m.fetchWithCorsRetry(ctx, u, hdr)
		if r == nil {
			continue
		}
		if !r.ok() {
			if r.status >= 400 && r.status < 500 {
				continue
			}
			what := "OAuth"
			if t.typ == "oidc" {
				what = "OpenID provider"
			}
			return nil, errors.New("HTTP " + strconv.Itoa(r.status) + " trying to load " + what + " metadata from " + u)
		}
		v, err := r.json()
		if err != nil {
			return nil, err
		}
		fields := oauthMetaFields
		if t.typ == "oidc" {
			fields = oidcMetaFields
		}
		o, err := parseObject(v, fields)
		if err != nil {
			return nil, err
		}
		return toMetadata(o), nil
	}
	return nil, nil
}

func (m *Manager) authInternal(ctx context.Context, p *provider, serverURL wurl, opt authOpts) (string, error) {
	code := opt.code
	prm := m.discoverPRM(ctx, serverURL, opt.metaURL)
	var asURL wurl
	if prm != nil {
		if a := strs(prm.Val("authorization_servers")); len(a) > 0 {
			u, err := mustURL(a[0])
			if err != nil {
				return "", err
			}
			asURL = u
		}
	}
	if asURL.u == nil {
		asURL = serverURL.at("/")
	}
	// selectResourceURL
	var resource string
	if prm != nil {
		res, err := mustURL(prm.Val("resource").(string))
		if err != nil {
			return "", err
		}
		if !resourceAllowed(serverURL, res) {
			return "", errors.New("Protected resource " + prm.Val("resource").(string) + " does not match expected " + serverURL.href() + " (or origin)")
		}
		resource = res.href()
	}
	meta, err := m.discoverASMetadata(ctx, asURL)
	if err != nil {
		return "", err
	}
	ci, err := p.clientInformation()
	if err != nil {
		return "", err
	}
	if ci == nil {
		if code != nil {
			return "", errors.New("Existing OAuth client information is required when exchanging an authorization code")
		}
		if ci, err = m.registerClient(ctx, asURL, meta); err != nil {
			return "", err
		}
		if err := p.saveClientInformation(ci); err != nil {
			return "", err
		}
	}
	if code != nil {
		verifier, err := p.codeVerifier()
		if err != nil {
			return "", err
		}
		form := params{{"grant_type", "authorization_code"}, {"code", *code}, {"code_verifier", verifier}, {"redirect_uri", m.redirectURL()}}
		stored, err := p.clientInformation()
		if err != nil {
			return "", err
		}
		t, err := m.tokenRequest(ctx, asURL, meta, form, stored, resource)
		if err != nil {
			return "", err
		}
		if err := p.saveTokens(t); err != nil {
			return "", err
		}
		return "AUTHORIZED", nil
	}
	if refresh, err := p.refreshToken(); err != nil {
		return "", err
	} else if refresh != "" {
		t, err := m.tokenRequest(ctx, asURL, meta, params{{"grant_type", "refresh_token"}, {"refresh_token", refresh}}, ci, resource)
		if err == nil {
			if !t.hasRefresh {
				t.refreshToken, t.hasRefresh = refresh, true
			}
			if err := p.saveTokens(t); err != nil {
				return "", err
			}
			return "AUTHORIZED", nil
		}
		if c := oauthCode(err); c != "" && c != "server_error" {
			return "", err
		}
	}
	state := p.getState()
	scope := opt.scope
	if scope == "" && prm != nil {
		scope = strings.Join(strs(prm.Val("scopes_supported")), " ")
	}
	authURL, verifier, err := m.startAuthorization(asURL, meta, ci, state, scope, resource)
	if err != nil {
		return "", err
	}
	if err := p.saveCodeVerifier(verifier); err != nil {
		return "", err
	}
	if err := p.redirect(authURL); err != nil {
		return "", err
	}
	return "REDIRECT", nil
}

// resourceAllowed is checkResourceAllowed(resourceUrlFromServerUrl(serverUrl), configured).
func resourceAllowed(requested, configured wurl) bool {
	if requested.origin() != configured.origin() {
		return false
	}
	rp, cp := requested.pathname(), configured.pathname()
	if len(rp) < len(cp) {
		return false
	}
	if !strings.HasSuffix(rp, "/") {
		rp += "/"
	}
	if !strings.HasSuffix(cp, "/") {
		cp += "/"
	}
	return strings.HasPrefix(rp, cp)
}

func (m *Manager) registerClient(ctx context.Context, as wurl, meta *metadata) (*clientInfo, error) {
	reg := as.at("/register").href()
	if meta != nil {
		if meta.registrationEndpoint == "" {
			return nil, errors.New("Incompatible auth server: does not support dynamic client registration")
		}
		u, err := mustURL(meta.registrationEndpoint)
		if err != nil {
			return nil, err
		}
		reg = u.href()
	}
	r, err := m.fetch(ctx, http.MethodPost, reg, [][2]string{{"Content-Type", "application/json"}}, jsonx.Marshal(m.clientMetadata()))
	if err != nil {
		return nil, err
	}
	if !r.ok() {
		return nil, parseErrorResponse(r)
	}
	v, err := r.json()
	if err != nil {
		return nil, err
	}
	o, err := parseObject(v, clientInfoFields)
	if err != nil {
		return nil, err
	}
	ci := &clientInfo{id: o.Val("client_id").(string)}
	ci.secret, ci.hasSecret = o.Val("client_secret").(string)
	ci.authMethod, _ = o.Val("token_endpoint_auth_method").(string)
	ci.issuedAt, ci.hasIssuedAt = o.Val("client_id_issued_at").(float64)
	ci.secretExpires, ci.hasSecretExpires = o.Val("client_secret_expires_at").(float64)
	return ci, nil
}

func (m *Manager) clientMetadata() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("redirect_uris", []any{m.redirectURL()})
	o.Set("client_name", "Alma Desktop")
	o.Set("client_uri", "https://github.com/user/alma")
	o.Set("token_endpoint_auth_method", "none")
	o.Set("grant_types", []any{"authorization_code", "refresh_token"})
	o.Set("response_types", []any{"code"})
	return o
}

// selectClientAuthMethod.
func selectClientAuthMethod(ci *clientInfo, supported []string) string {
	if len(supported) == 0 {
		if ci.hasSecret {
			return "client_secret_post"
		}
		return "none"
	}
	switch ci.authMethod {
	case "client_secret_basic", "client_secret_post", "none":
		if contains(supported, ci.authMethod) {
			return ci.authMethod
		}
	}
	if ci.hasSecret && contains(supported, "client_secret_basic") {
		return "client_secret_basic"
	}
	if ci.hasSecret && contains(supported, "client_secret_post") {
		return "client_secret_post"
	}
	if contains(supported, "none") {
		return "none"
	}
	if ci.hasSecret {
		return "client_secret_post"
	}
	return "none"
}

// tokenRequest is executeTokenRequest.
func (m *Manager) tokenRequest(ctx context.Context, as wurl, meta *metadata, form params, ci *clientInfo, resource string) (*tokens, error) {
	tokenURL := as.at("/token").href()
	if meta != nil && meta.tokenEndpoint != "" {
		u, err := mustURL(meta.tokenEndpoint)
		if err != nil {
			return nil, err
		}
		tokenURL = u.href()
	}
	hdr := [][2]string{{"Content-Type", "application/x-www-form-urlencoded"}, {"Accept", "application/json"}}
	if resource != "" {
		form.set("resource", resource)
	}
	if ci != nil {
		var supported []string
		if meta != nil {
			supported = meta.authMethods
		}
		switch selectClientAuthMethod(ci, supported) {
		case "client_secret_basic":
			if ci.secret == "" {
				return nil, errors.New("client_secret_basic authentication requires a client_secret")
			}
			cred := ci.id + ":" + ci.secret
			for _, r := range cred {
				if r > 0xff {
					return nil, errors.New("Invalid character")
				}
			}
			latin := make([]byte, 0, len(cred))
			for _, r := range cred {
				latin = append(latin, byte(r))
			}
			hdr = append(hdr, [2]string{"Authorization", "Basic " + base64.StdEncoding.EncodeToString(latin)})
		case "client_secret_post":
			form.set("client_id", ci.id)
			if ci.secret != "" {
				form.set("client_secret", ci.secret)
			}
		default:
			form.set("client_id", ci.id)
		}
	}
	r, err := m.fetch(ctx, http.MethodPost, tokenURL, hdr, []byte(form.String()))
	if err != nil {
		return nil, err
	}
	if !r.ok() {
		return nil, parseErrorResponse(r)
	}
	v, err := r.json()
	if err != nil {
		return nil, err
	}
	return parseTokens(v)
}

// pkce is pkce-challenge's default: 43 characters of the unreserved set
// and their S256 challenge.
func pkce() (verifier, challenge string) {
	const set = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~"
	b := make([]byte, 43)
	var r [1]byte
	for i := range b {
		for {
			_, _ = rand.Read(r[:])
			if int(r[0]) < 256-256%len(set) {
				break
			}
		}
		b[i] = set[int(r[0])%len(set)]
	}
	sum := sha256.Sum256(b)
	return string(b), base64.RawURLEncoding.EncodeToString(sum[:])
}

func (m *Manager) startAuthorization(as wurl, meta *metadata, ci *clientInfo, state, scope, resource string) (string, string, error) {
	authURL := as.at("/authorize")
	if meta != nil {
		u, err := mustURL(meta.authorizationEndpoint)
		if err != nil {
			return "", "", err
		}
		authURL = u
		if !contains(meta.responseTypes, "code") {
			return "", "", errors.New("Incompatible auth server: does not support response type code")
		}
		if meta.challengeMethods != nil && !contains(meta.challengeMethods, "S256") {
			return "", "", errors.New("Incompatible auth server: does not support code challenge method S256")
		}
	}
	verifier, challenge := pkce()
	q := parseParams(authURL.u.RawQuery)
	q.set("response_type", "code")
	q.set("client_id", ci.id)
	q.set("code_challenge", challenge)
	q.set("code_challenge_method", "S256")
	q.set("redirect_uri", m.redirectURL())
	if state != "" {
		q.set("state", state)
	}
	if scope != "" {
		q.set("scope", scope)
	}
	if strings.Contains(scope, "offline_access") {
		q.append("prompt", "consent")
	}
	if resource != "" {
		q.set("resource", resource)
	}
	return authURL.withParams(q).href(), verifier, nil
}
