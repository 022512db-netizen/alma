package poppy

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// signer stands in for poppy.alma.now: it signs delegations with its key,
// and digests with the operator key.
type signer struct {
	srv  *httptest.Server
	priv *ecdsa.PrivateKey
	kid  string

	mu      sync.Mutex
	op      *ecdsa.PrivateKey
	opKid   string
	signs   int  // /sign calls
	sigDown bool // /sign answers 500
}

func (sg *signer) operator() (*ecdsa.PrivateKey, string) {
	sg.mu.Lock()
	defer sg.mu.Unlock()
	return sg.op, sg.opKid
}

func (sg *signer) rotate() {
	op, _ := newKey()
	jwk, _ := jwkOf(op)
	sg.mu.Lock()
	sg.op, sg.opKid = op, thumbprint(jwk)
	sg.mu.Unlock()
}

func (sg *signer) serveSign(w http.ResponseWriter, r *http.Request) {
	sg.mu.Lock()
	sg.signs++
	down, op, kid := sg.sigDown, sg.op, sg.opKid
	sg.mu.Unlock()
	if down {
		http.Error(w, "down", 500)
		return
	}
	var in struct {
		Digest string `json:"digest"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	d, err := b64.DecodeString(in.Digest)
	if err != nil || len(d) != 32 {
		http.Error(w, "digest", 400)
		return
	}
	rr, ss, _ := ecdsa.Sign(rand.Reader, op, d)
	sig := make([]byte, 64)
	rr.FillBytes(sig[:32])
	ss.FillBytes(sig[32:])
	json.NewEncoder(w).Encode(map[string]any{"signature": b64.EncodeToString(sig), "keyid": kid})
}

func newSigner(t *testing.T) *signer {
	t.Helper()
	priv, _ := newKey()
	jwk, _ := jwkOf(priv)
	sg := &signer{priv: priv, kid: thumbprint(jwk)}
	sg.rotate()
	sg.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/sign":
			sg.serveSign(w, r)
			return
		case r.URL.Path == "/.well-known/http-message-signatures-directory":
			_, kid := sg.operator()
			json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kid": kid}}})
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/delegations" {
			http.NotFound(w, r)
			return
		}
		var in struct {
			JWK map[string]any `json:"jwk"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if _, has := in.JWK["d"]; has {
			http.Error(w, "private", 400)
			return
		}
		now := time.Now().Unix()
		iat := now - now%3600
		dlg, _ := signES256(priv, delegationHeader{Alg: "ES256", Typ: "poppy-delegation+jwt", Kid: sg.kid},
			map[string]any{"iss": sg.srv.URL + "/agent.json", "cnf": map[string]any{"jwk": in.JWK}, "iat": iat, "exp": iat + 6*3600, "jti": randomID()})
		json.NewEncoder(w).Encode(map[string]any{"delegation": dlg, "expires_at": iat + 6*3600})
	}))
	t.Cleanup(sg.srv.Close)
	return sg
}

func verifyES256(pub *ecdsa.PublicKey, tok string) bool {
	parts := strings.Split(tok, ".")
	sig, err := b64.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		return false
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	return ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:]))
}

func pubFromJWK(m map[string]any) *ecdsa.PublicKey {
	x, _ := b64.DecodeString(m["x"].(string))
	y, _ := b64.DecodeString(m["y"].(string))
	return &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}
}

// seen is one request a Company endpoint verified.
type seen struct {
	path, version, ext string
	ucpAgent, body     string
	sig                sigCheck
	claims             sessionClaims
	header             sessionHeader
}

// company is a fake Company that verifies Session headers as 5.3 does.
type company struct {
	t       *testing.T
	srv     *httptest.Server
	sg      *signer
	host    string
	mu      sync.Mutex
	seen    []seen
	doc     func(host string) map[string]any
	extra   http.HandlerFunc // handles anything the test adds
	issuer  bool
	ended   map[string]bool                    // sids answered with session_ended
	ucp     func(host string) map[string]any   // /.well-known/ucp, when set
	capture func(r *http.Request, body []byte) // sees each verified request
}

func newCompany(t *testing.T, sg *signer) *company {
	c := &company{t: t, sg: sg, ended: map[string]bool{}}
	c.srv = httptest.NewTLSServer(http.HandlerFunc(c.serve))
	c.host = strings.TrimPrefix(c.srv.URL, "https://")
	t.Cleanup(c.srv.Close)
	c.doc = func(host string) map[string]any {
		return map[string]any{
			"protocol_version": "1.0",
			"organization":     map[string]any{"name": "Example", "domain": host},
			"agent":            map[string]any{"protocols": []any{map[string]any{"type": "poppy", "endpoint": "https://" + host + "/poppy/conversations"}}},
			"tasks":            map[string]any{"endpoint": "https://" + host + "/poppy/tasks"},
			"web":              map[string]any{"browser_session_endpoint": "https://" + host + "/poppy/browser-session"},
			"apis":             []any{map[string]any{"type": "openapi", "url": "https://" + host + "/openapi.yaml"}},
		}
	}
	return c
}

func (c *company) serve(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/.well-known/poppy.json":
		json.NewEncoder(w).Encode(c.doc(c.host))
		return
	case "/.well-known/oauth-protected-resource":
		if !c.issuer {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"resource": "https://" + c.host, "authorization_servers": []any{"https://" + c.host + "/auth"}})
		return
	case "/.well-known/oauth-authorization-server/auth":
		json.NewEncoder(w).Encode(map[string]any{"issuer": "https://" + c.host + "/auth", "protected_resources": []any{"https://" + strings.ToUpper(c.host[:1]) + c.host[1:]}})
		return
	case "/.well-known/ucp":
		if c.ucp == nil {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(c.ucp(c.host))
		return
	case "/openapi.yaml":
		fmt.Fprint(w, "openapi: 3.1.0\nservers:\n  - url: /v1\npaths:\n  /orders/{id}:\n    get: {}\n")
		return
	}
	if c.extra != nil && strings.HasPrefix(r.URL.Path, "/x/") {
		c.extra(w, r)
		return
	}
	s, ok := c.verify(r)
	if !ok {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":"invalid_session"}`)
		return
	}
	body, _ := io.ReadAll(r.Body)
	s.body = string(body)
	s.ucpAgent = r.Header.Get("UCP-Agent")
	op, _ := c.sg.operator()
	s.sig = checkSignature(r, body, &op.PublicKey)
	if c.capture != nil {
		c.capture(r, body)
	}
	c.mu.Lock()
	c.seen = append(c.seen, s)
	ended := c.ended[s.claims.Sid]
	c.mu.Unlock()
	if ended {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":"session_ended"}`)
		return
	}
	switch r.URL.Path {
	case "/poppy/tasks":
		fmt.Fprintf(w, `{"feedback":{"endpoint":"https://%s/poppy/feedback"}}`, c.host)
	case "/page":
		http.Redirect(w, r, "/page2", http.StatusFound)
	case "/poppy/conversations/c1/redirect":
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	default:
		fmt.Fprint(w, `{"ok":true}`)
	}
}

// verify is 5.2's order: delegation by the signer's key, then the Session
// JWT by the delegated key, then the claims for this request.
func (c *company) verify(r *http.Request) (seen, bool) {
	tok := r.Header.Get("Poppy-Session")
	if tok == "" {
		return seen{}, false
	}
	var h sessionHeader
	var cl sessionClaims
	if err := decodeJWT(tok, &h, &cl); err != nil || h.Typ != "poppy-session+jwt" || h.Alg != "ES256" {
		c.t.Errorf("bad session header %+v %v", h, err)
		return seen{}, false
	}
	var dh delegationHeader
	var dc delegationClaims
	if err := decodeJWT(h.PoppyDlg, &dh, &dc); err != nil || dh.Kid != c.sg.kid || !verifyES256(&c.sg.priv.PublicKey, h.PoppyDlg) {
		c.t.Errorf("delegation doesn't verify")
		return seen{}, false
	}
	if dc.Iss != cl.Iss || dc.Exp < time.Now().Unix() || dc.Exp-dc.Iat > 24*3600 {
		c.t.Errorf("delegation claims %+v", dc)
		return seen{}, false
	}
	jwk := publicJWK{Kty: "EC", Crv: "P-256", X: dc.Cnf.JWK["x"].(string), Y: dc.Cnf.JWK["y"].(string)}
	if h.Kid != thumbprint(jwk) || !verifyES256(pubFromJWK(dc.Cnf.JWK), tok) {
		c.t.Errorf("session JWT doesn't verify with the delegated key")
		return seen{}, false
	}
	wantHtu := "https://" + c.host + r.URL.EscapedPath()
	if cl.Htm != r.Method || cl.Htu != wantHtu || cl.Sid == "" || cl.Sub == "" || cl.Jti == "" || cl.Ath != "" {
		c.t.Errorf("claims %+v, want htm %s htu %s", cl, r.Method, wantHtu)
		return seen{}, false
	}
	return seen{path: r.URL.Path, version: r.Header.Get("Poppy-Version"), ext: r.Header.Get("Poppy-Extensions"), claims: cl, header: h}, true
}

func (c *company) last() seen {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.seen) == 0 {
		c.t.Fatal("no verified request")
	}
	return c.seen[len(c.seen)-1]
}

func newService(t *testing.T, sg *signer, dir string) *Service {
	if dir == "" {
		dir = t.TempDir()
	}
	return &Service{DataDir: dir, SignerURL: sg.srv.URL, Transport: sg.srv.Client().Transport, AllowPrivate: true}
}

func TestVersions(t *testing.T) {
	for v, want := range map[string]string{"1.0": "1.0", "1.3": "1.0", "0.4": "0.4", "0.5": "", "2.0": "", "x": ""} {
		if got, _ := ours(v); got != want {
			t.Errorf("ours(%q) = %q, want %q", v, got, want)
		}
	}
}

func TestDiscoverWithoutIssuer(t *testing.T) {
	sg := newSigner(t)
	co := newCompany(t, sg)
	s := newService(t, sg, "")
	c, err := s.Discover(context.Background(), co.host, false)
	if err != nil {
		t.Fatal(err)
	}
	if c.Identifier != "https://"+co.host || c.Issuer != "" || c.SignIn || c.Version != "1.0" {
		t.Fatalf("%+v", c)
	}
}

func TestDiscoverIssuer(t *testing.T) {
	sg := newSigner(t)
	co := newCompany(t, sg)
	co.issuer = true
	s := newService(t, sg, "")
	c, err := s.Discover(context.Background(), co.host, false)
	if err != nil {
		t.Fatal(err)
	}
	if c.Identifier != "https://"+co.host+"/auth" || !c.SignIn {
		t.Fatalf("%+v", c)
	}

	// auth.issuer naming a server the domain doesn't list.
	co.doc = func(host string) map[string]any {
		return map[string]any{"protocol_version": "1.0", "organization": map[string]any{"domain": host}, "auth": map[string]any{"issuer": "https://other.example"}}
	}
	if _, err := s.Discover(context.Background(), co.host, true); err == nil {
		t.Fatal("a mismatched auth.issuer was accepted")
	}
}

func TestDiscoverRejects(t *testing.T) {
	sg := newSigner(t)
	ctx := context.Background()
	cases := map[string]func(host string) map[string]any{
		"copied to another domain": func(string) map[string]any {
			return map[string]any{"protocol_version": "1.0", "organization": map[string]any{"domain": "example.com"}}
		},
		"no version Alma speaks": func(host string) map[string]any {
			return map[string]any{"protocol_version": "2.0", "organization": map[string]any{"domain": host}}
		},
		"supported_versions on another host": func(host string) map[string]any {
			return map[string]any{"protocol_version": "2.0", "organization": map[string]any{"domain": host},
				"supported_versions": map[string]any{"1.0": "https://example.com/poppy/1.0.json"}}
		},
	}
	for name, doc := range cases {
		co := newCompany(t, sg)
		co.doc = doc
		if _, err := newService(t, sg, "").Discover(ctx, co.host, false); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}

	// A redirect to a path that isn't the well-known one.
	co := newCompany(t, sg)
	co.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/poppy.json" {
			http.Redirect(w, r, "/uploads/poppy.json", http.StatusFound)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"protocol_version": "1.0", "organization": map[string]any{"domain": co.host}})
	})
	if _, err := newService(t, sg, "").Discover(ctx, co.host, false); err == nil || !strings.Contains(err.Error(), "isn't a poppy.json location") {
		t.Errorf("redirect to an upload: %v", err)
	}

	// No document at all.
	co2 := newCompany(t, sg)
	co2.srv.Config.Handler = http.NotFoundHandler()
	if _, err := newService(t, sg, "").Discover(ctx, co2.host, false); !errors.Is(err, ErrNoDocument) {
		t.Errorf("404: %v", err)
	}
}

func TestSupportedVersions(t *testing.T) {
	sg := newSigner(t)
	co := newCompany(t, sg)
	base := co.doc
	co.doc = func(host string) map[string]any {
		return map[string]any{"protocol_version": "2.1", "organization": map[string]any{"domain": host},
			"supported_versions": map[string]any{"1.0": "https://" + host + "/x/v1.json", "0.4": "https://" + host + "/x/v04.json"}}
	}
	co.extra = func(w http.ResponseWriter, r *http.Request) {
		d := base(co.host)
		if r.URL.Path == "/x/v04.json" {
			d["protocol_version"] = "0.4"
		}
		json.NewEncoder(w).Encode(d)
	}
	c, err := newService(t, sg, "").Discover(context.Background(), co.host, false)
	if err != nil {
		t.Fatal(err)
	}
	if c.DocVersion != "1.0" || !strings.HasSuffix(c.DocURL, "/x/v1.json") || c.Doc["agent"] == nil {
		t.Fatalf("chose %s from %s", c.DocVersion, c.DocURL)
	}
}

func TestSessionHeader(t *testing.T) {
	sg := newSigner(t)
	co := newCompany(t, sg)
	other := newCompany(t, sg)
	dir := t.TempDir()
	s := newService(t, sg, dir)
	ctx := context.Background()
	do := func(s *Service, co *company, method, path, thread string) *Response {
		t.Helper()
		resp, err := s.Do(ctx, Request{Domain: co.host, Method: method, URL: "https://" + co.host + path + "?q=1#frag", ThreadID: thread})
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	r := do(s, co, "POST", "/poppy/conversations", "t1")
	if r.Status != 200 || r.Kind != "endpoint" {
		t.Fatalf("%+v", r)
	}
	first := co.last()
	if first.version != "1.0" || first.claims.Aud != "https://"+co.host || first.claims.Iss != sg.srv.URL+"/agent.json" {
		t.Fatalf("%+v", first)
	}
	do(s, co, "GET", "/poppy/conversations/c1/events", "t1")
	second := co.last()
	if second.claims.Sid != first.claims.Sid || second.claims.Jti == first.claims.Jti {
		t.Fatal("one thread is one Session, with a fresh JWT per request")
	}
	do(s, co, "POST", "/poppy/conversations", "t2")
	if co.last().claims.Sid == first.claims.Sid || co.last().claims.Sub != first.claims.Sub {
		t.Fatal("another thread is another Session for the same User")
	}
	do(s, other, "POST", "/poppy/conversations", "t1")
	if other.last().claims.Sub == first.claims.Sub || other.last().header.Kid == first.header.Kid {
		t.Fatal("another Company sees another User ID and another delegated key")
	}

	// The User ID survives a restart; the Session doesn't.
	s2 := newService(t, sg, dir)
	do(s2, co, "POST", "/poppy/conversations", "t1")
	if co.last().claims.Sub != first.claims.Sub || co.last().claims.Sid == first.claims.Sid {
		t.Fatal("User IDs persist, Sessions don't")
	}

	// session_ended: a new sid, sent again once.
	co.mu.Lock()
	co.ended[first.claims.Sid] = true
	co.mu.Unlock()
	r = do(s, co, "POST", "/poppy/conversations/c1/messages", "t1")
	if r.Status != 200 || co.last().claims.Sid == first.claims.Sid || r.Note == "" {
		t.Fatalf("session_ended not handled: %+v", r)
	}

	// The OpenAPI operation, the tasks endpoint and the feedback it names,
	// browser-session authorize.
	if r := do(s, co, "GET", "/v1/orders/o7", ""); r.Status != 200 {
		t.Fatalf("%+v", r)
	}
	if _, err := s.Tasks(ctx, co.host, ""); err != nil {
		t.Fatal(err)
	}
	if r := do(s, co, "POST", "/poppy/feedback", ""); r.Kind != "endpoint" {
		t.Fatalf("feedback endpoint: %+v", r)
	}
	if r := do(s, co, "POST", "/poppy/browser-session/authorize", ""); r.Kind != "endpoint" {
		t.Fatalf("authorize: %+v", r)
	}
}

func TestDestinations(t *testing.T) {
	sg := newSigner(t)
	co := newCompany(t, sg)
	other := newCompany(t, sg)
	s := newService(t, sg, "")
	ctx := context.Background()

	for _, u := range []string{
		"https://" + other.host + "/poppy/conversations", // another host
		"https://" + co.host + "/.well-known/poppy.json", // a description document
		"http://" + co.host + "/page",                    // not https
	} {
		if _, err := s.Do(ctx, Request{Domain: co.host, URL: u}); !errors.Is(err, ErrNotDestination) {
			t.Errorf("%s: %v", u, err)
		}
	}
	if _, err := s.Do(ctx, Request{Domain: co.host, URL: "https://" + co.host + "/page", Headers: map[string]string{"Authorization": "Bearer x"}}); err == nil {
		t.Error("an Authorization header from the caller was sent")
	}

	// A website page: the redirect on the same host is signed again.
	count := func() int { co.mu.Lock(); defer co.mu.Unlock(); return len(co.seen) }
	n := count()
	r, err := s.Do(ctx, Request{Domain: co.host, URL: "https://" + co.host + "/page"})
	if err != nil || r.Kind != "website" || r.Status != 200 || !strings.HasSuffix(r.URL, "/page2") {
		t.Fatalf("%+v %v", r, err)
	}
	if count() != n+2 || co.last().path != "/page2" {
		t.Fatal("the redirect target wasn't signed for")
	}

	// A protocol endpoint's redirect comes back unfollowed.
	r, err = s.Do(ctx, Request{Domain: co.host, Method: "POST", URL: "https://" + co.host + "/poppy/conversations/c1/redirect"})
	if err != nil || r.Status != http.StatusTemporaryRedirect || r.Note == "" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestPrivateAddressesRefused(t *testing.T) {
	sg := newSigner(t)
	co := newCompany(t, sg)
	s := newService(t, sg, "")
	s.AllowPrivate = false
	_, err := s.Discover(context.Background(), co.host, false)
	if err == nil || !strings.Contains(err.Error(), "local or private") {
		t.Fatalf("loopback discovery: %v", err)
	}
}

func TestDelegationChecked(t *testing.T) {
	sg := newSigner(t)
	s := newService(t, sg, "")
	s.SignerURL = sg.srv.URL + "/"
	// A signer that answers for another client_id is refused.
	bad := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var in struct {
			JWK map[string]any `json:"jwk"`
		}
		json.Unmarshal(body, &in)
		now := time.Now().Unix()
		dlg, _ := signES256(sg.priv, delegationHeader{Alg: "ES256", Typ: "poppy-delegation+jwt", Kid: sg.kid},
			map[string]any{"iss": "https://evil.example/agent.json", "cnf": map[string]any{"jwk": in.JWK}, "iat": now, "exp": now + 3600, "jti": "j"})
		json.NewEncoder(w).Encode(map[string]any{"delegation": dlg})
	}))
	defer bad.Close()
	s.SignerURL = bad.URL
	if _, err := s.delegatedKey(context.Background(), "u1"); err == nil {
		t.Fatal("a delegation for another client_id was accepted")
	}
}

func TestMCPSessionHeaders(t *testing.T) {
	sg := newSigner(t)
	co := newCompany(t, sg)
	plain := co.doc
	co.doc = func(host string) map[string]any {
		d := plain(host)
		d["apis"] = []any{map[string]any{"type": "mcp", "url": "https://" + host + "/mcp"}}
		return d
	}
	s := newService(t, sg, "")
	ctx := context.Background()
	base := co.srv.Client()
	post := func(c *http.Client, path string) int {
		t.Helper()
		req, _ := http.NewRequest("POST", "https://"+co.host+path, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`))
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}

	c := s.MCPClient(ctx, "shop", "https://"+co.host+"/mcp", "", base)
	if c == base {
		t.Fatal("the Company's MCP endpoint should get Session headers")
	}
	if post(c, "/mcp") != 200 {
		t.Fatal("signed MCP request refused")
	}
	first := co.last()
	if first.path != "/mcp" || first.claims.Htm != "POST" || first.claims.Aud != "https://"+co.host {
		t.Fatalf("%+v", first)
	}
	post(c, "/mcp")
	if co.last().claims.Sid != first.claims.Sid {
		t.Fatal("one MCP connection is one Session")
	}

	// session_ended: a new Session, the request (and its body) sent again.
	co.mu.Lock()
	co.ended[first.claims.Sid] = true
	co.mu.Unlock()
	if post(c, "/mcp") != 200 || co.last().claims.Sid == first.claims.Sid {
		t.Fatal("session_ended not handled on the MCP connection")
	}

	// Not an MCP endpoint the Company lists, switched off, or no Company.
	if s.MCPClient(ctx, "x", "https://"+co.host+"/other", "", base) != base {
		t.Fatal("an unlisted URL got Session headers")
	}
	if s.MCPClient(ctx, "shop", "https://"+co.host+"/mcp", "off", base) != base {
		t.Fatal(`"poppy": false should switch it off`)
	}
	none := httptest.NewTLSServer(http.NotFoundHandler())
	defer none.Close()
	if s.MCPClient(ctx, "n", none.URL+"/mcp", "", base) != base {
		t.Fatal("no poppy.json, no Session headers")
	}
	s.mu.Lock()
	_, missed := s.misses[strings.ToLower(strings.TrimPrefix(none.URL, "https://"))]
	s.mu.Unlock()
	if !missed {
		t.Fatal("a host without poppy.json should be remembered")
	}
}

// ucpCompany lists the UCP extension and an MCP UCP service at /ucp/mcp.
func ucpCompany(t *testing.T, sg *signer, version string, supported map[string]string) *company {
	co := newCompany(t, sg)
	plain := co.doc
	co.doc = func(host string) map[string]any {
		d := plain(host)
		d["extensions"] = map[string]any{"ucp": []any{map[string]any{"version": "1", "endpoint": "https://" + host + "/.well-known/ucp"}}}
		return d
	}
	co.ucp = func(host string) map[string]any {
		return map[string]any{"ucp": map[string]any{
			"version":            version,
			"supported_versions": supported,
			"services": map[string]any{"dev.ucp.shopping": []any{
				map[string]any{"version": version, "transport": "mcp", "endpoint": "https://" + host + "/ucp/mcp"},
			}},
		}}
	}
	return co
}

func TestUCPAgent(t *testing.T) {
	sg := newSigner(t)
	co := ucpCompany(t, sg, "2026-08-25", nil)
	s := newService(t, sg, "")
	ctx := context.Background()
	profile := sg.srv.URL + "/ucp/2026-08-25.json"
	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_checkout","arguments":{"meta":{"idempotency-key":"k1"},"checkout":{"line_items":[]}}}}`

	// alma poppy request: header and meta name the same profile.
	resp, err := s.Do(ctx, Request{Domain: co.host, Method: "POST", URL: "https://" + co.host + "/ucp/mcp", Body: call})
	if err != nil || resp.Status != 200 {
		t.Fatalf("%+v %v", resp, err)
	}
	checkUCP := func(got seen) {
		t.Helper()
		if got.ucpAgent != `profile="`+profile+`"` {
			t.Fatalf("UCP-Agent = %q", got.ucpAgent)
		}
		var msg struct {
			Params struct {
				Arguments struct {
					Meta     map[string]any `json:"meta"`
					Checkout map[string]any `json:"checkout"`
				} `json:"arguments"`
			} `json:"params"`
		}
		if err := json.Unmarshal([]byte(got.body), &msg); err != nil {
			t.Fatal(err)
		}
		meta := msg.Params.Arguments.Meta
		agent, _ := meta["ucp-agent"].(map[string]any)
		if agent["profile"] != profile || meta["idempotency-key"] != "k1" || msg.Params.Arguments.Checkout == nil {
			t.Fatalf("meta not set beside the rest: %s", got.body)
		}
	}
	checkUCP(co.last())

	// Not a UCP service: no UCP-Agent, the body untouched.
	if _, err := s.Do(ctx, Request{Domain: co.host, Method: "POST", URL: "https://" + co.host + "/poppy/conversations", Body: call}); err != nil {
		t.Fatal(err)
	}
	if got := co.last(); got.ucpAgent != "" || got.body != call {
		t.Fatalf("a non-UCP endpoint got UCP data: %+v", got)
	}
	if _, err := s.Do(ctx, Request{Domain: co.host, Method: "POST", URL: "https://" + co.host + "/ucp/mcp", Body: call, Headers: map[string]string{"UCP-Agent": `profile="https://evil.example/p.json"`}}); err == nil {
		t.Fatal("the caller set UCP-Agent")
	}

	// An MCP connection: the same, and initialize (not a tools/call) keeps its body.
	c := s.MCPClient(ctx, "shop", "https://"+co.host+"/ucp/mcp", "", co.srv.Client())
	mcpPost := func(body string) seen {
		t.Helper()
		req, _ := http.NewRequest("POST", "https://"+co.host+"/ucp/mcp", strings.NewReader(body))
		r, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return co.last()
	}
	checkUCP(mcpPost(call))
	initMsg := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{}}`
	if got := mcpPost(initMsg); got.body != initMsg || got.ucpAgent == "" {
		t.Fatalf("initialize: %+v", got)
	}

	// A business on a newer version that still supports ours; one that doesn't.
	newer := ucpCompany(t, sg, "2027-01-01", map[string]string{"2026-08-25": "https://x/.well-known/ucp/2026-08-25"})
	if _, err := s.Do(ctx, Request{Domain: newer.host, Method: "POST", URL: "https://" + newer.host + "/ucp/mcp", Body: call}); err != nil {
		t.Fatal(err)
	}
	if newer.last().ucpAgent != `profile="`+profile+`"` {
		t.Fatalf("supported_versions not used: %q", newer.last().ucpAgent)
	}
	none := ucpCompany(t, sg, "2027-01-01", nil)
	if _, err := s.Do(ctx, Request{Domain: none.host, Method: "POST", URL: "https://" + none.host + "/ucp/mcp", Body: call}); err != nil {
		t.Fatal(err)
	}
	if got := none.last(); got.ucpAgent != "" || got.body != call {
		t.Fatalf("no shared version, yet UCP data: %+v", got)
	}
}
