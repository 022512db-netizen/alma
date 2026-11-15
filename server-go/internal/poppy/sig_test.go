package poppy

import (
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/base64"
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// sigCheck is what a Company's edge found in a request's operator signature.
type sigCheck struct {
	present bool
	err     string   // "" when it verified
	covered []string // component names, without parameters
	agent   string   // Signature-Agent
	params  map[string]string
}

var (
	sigInputRe = regexp.MustCompile(`^sig1=\(([^)]*)\)(.*)$`)
	sigRe      = regexp.MustCompile(`^sig1=:([A-Za-z0-9+/=]+):$`)
	paramRe    = regexp.MustCompile(`;([a-z]+)=("[^"]*"|[0-9]+)`)
)

// checkSignature verifies r's signature the way a UCP verifier and a Web
// Bot Auth edge do, written apart from sig.go so the two can't share a bug:
// RFC 9421 base from the request as received, Content-Digest against the
// body, UCP's coverage rules plus Poppy's, the tag, and the time window.
func checkSignature(r *http.Request, body []byte, pub *ecdsa.PublicKey) sigCheck {
	in := r.Header.Get("Signature-Input")
	out := sigCheck{present: in != "" || r.Header.Get("Signature") != "", agent: r.Header.Get("Signature-Agent"), params: map[string]string{}}
	if !out.present {
		out.err = "unsigned"
		return out
	}
	m := sigInputRe.FindStringSubmatch(in)
	sm := sigRe.FindStringSubmatch(r.Header.Get("Signature"))
	if m == nil || sm == nil {
		out.err = "malformed"
		return out
	}
	for _, p := range paramRe.FindAllStringSubmatch(m[2], -1) {
		out.params[p[1]] = strings.Trim(p[2], `"`)
	}
	var lines []string
	for _, comp := range strings.Fields(m[1]) {
		name := strings.Trim(strings.SplitN(comp, ";", 2)[0], `"`)
		out.covered = append(out.covered, name)
		var v string
		switch name {
		case "@method":
			v = r.Method
		case "@authority":
			v = strings.ToLower(r.Host)
		case "@path":
			v = r.URL.EscapedPath()
		case "@query":
			v = "?" + r.URL.RawQuery
		case "signature-agent":
			if comp != `"signature-agent";key="sig1"` || !strings.HasPrefix(out.agent, "sig1=") {
				out.err = "signature-agent not bound to sig1"
				return out
			}
			v = strings.TrimPrefix(out.agent, "sig1=")
		default:
			if r.Header.Get(name) == "" {
				out.err = "covers a missing " + name
				return out
			}
			v = r.Header.Get(name)
		}
		lines = append(lines, comp+": "+v)
	}
	lines = append(lines, `"@signature-params": `+strings.TrimPrefix(in, "sig1="))
	need := []string{"@method", "@authority", "@path", "poppy-session"}
	if r.URL.RawQuery != "" {
		need = append(need, "@query")
	}
	for _, h := range []string{"authorization", "ucp-agent", "signature-agent", "idempotency-key"} {
		if r.Header.Get(h) != "" {
			need = append(need, h)
		}
	}
	if len(body) > 0 {
		need = append(need, "content-digest", "content-type")
		sum := sha256.Sum256(body)
		if r.Header.Get("Content-Digest") != "sha-256=:"+base64.StdEncoding.EncodeToString(sum[:])+":" {
			out.err = "digest_mismatch"
			return out
		}
	}
	for _, n := range need {
		if !slices.Contains(out.covered, n) {
			out.err = "coverage_insufficient: " + n
			return out
		}
	}
	created, _ := strconv.ParseInt(out.params["created"], 10, 64)
	expires, _ := strconv.ParseInt(out.params["expires"], 10, 64)
	now := time.Now().Unix()
	nonce, _ := b64.DecodeString(out.params["nonce"])
	switch {
	case out.params["tag"] != "web-bot-auth":
		out.err = "tag"
	case created > now+5 || expires <= now || expires-created > 24*3600:
		out.err = "expired"
	case len(nonce) != 64:
		out.err = "nonce"
	case out.params["keyid"] != thumbprint(publicJWK{Kty: "EC", Crv: "P-256", X: b64.EncodeToString(pub.X.FillBytes(make([]byte, 32))), Y: b64.EncodeToString(pub.Y.FillBytes(make([]byte, 32)))}):
		out.err = "key_not_found"
	}
	if out.err != "" {
		return out
	}
	sig, _ := base64.StdEncoding.DecodeString(sm[1])
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	if len(sig) != 64 || !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		out.err = "signature_invalid"
	}
	return out
}

func TestOperatorSignature(t *testing.T) {
	sg := newSigner(t)
	co := ucpCompany(t, sg, "2026-08-25", nil)
	s := newService(t, sg, "")
	ctx := context.Background()
	profile := sg.srv.URL + "/ucp/2026-08-25.json"
	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_checkout","arguments":{"checkout":{}}}}`
	ok := func(got seen) sigCheck {
		t.Helper()
		if got.sig.err != "" {
			t.Fatalf("%s: signature %s (covered %v, agent %q)", got.path, got.sig.err, got.sig.covered, got.sig.agent)
		}
		return got.sig
	}

	// A UCP request with a body, a query and an Idempotency-Key: one
	// signature covering both protocols' components, keys in the profile.
	resp, err := s.Do(ctx, Request{Domain: co.host, Method: "POST", URL: "https://" + co.host + "/ucp/mcp?x=1&y=2", Body: call,
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": "k1"}})
	if err != nil || resp.Status != 200 {
		t.Fatalf("%+v %v", resp, err)
	}
	sc := ok(co.last())
	if sc.agent != `sig1="`+profile+`";type=jwks_uri` {
		t.Fatalf("Signature-Agent = %q", sc.agent)
	}
	for _, c := range []string{"@query", "ucp-agent", "idempotency-key", "content-digest", "content-type", "poppy-session", "signature-agent"} {
		if !slices.Contains(sc.covered, c) {
			t.Fatalf("%s not covered: %v", c, sc.covered)
		}
	}

	// A page on the website: no body, no UCP; the directory form.
	if _, err := s.Do(ctx, Request{Domain: co.host, Method: "GET", URL: "https://" + co.host + "/page2"}); err != nil {
		t.Fatal(err)
	}
	if sc := ok(co.last()); sc.agent != `sig1="`+sg.srv.URL+`"` || slices.Contains(sc.covered, "content-digest") || slices.Contains(sc.covered, "ucp-agent") {
		t.Fatalf("page signature: %+v", sc)
	}
	// Redirect hops on the domain are signed again, each for its own path.
	if _, err := s.Do(ctx, Request{Domain: co.host, Method: "GET", URL: "https://" + co.host + "/page"}); err != nil {
		t.Fatal(err)
	}
	if got := co.last(); got.path != "/page2" {
		t.Fatalf("redirect not followed: %s", got.path)
	} else {
		ok(got)
	}

	// An MCP connection signs the body it sends, meta included.
	c := s.MCPClient(ctx, "shop", "https://"+co.host+"/ucp/mcp", "", co.srv.Client())
	req, _ := http.NewRequest("POST", "https://"+co.host+"/ucp/mcp", strings.NewReader(call))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Signature", "sig1=:Zm9v:") // not the caller's to set
	r, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if got := co.last(); !strings.Contains(got.body, `"ucp-agent"`) {
		t.Fatalf("meta missing: %s", got.body)
	} else {
		ok(got)
	}

	// The caller can't set the signature's headers.
	for _, h := range []string{"Signature", "Signature-Input", "Signature-Agent", "Content-Digest"} {
		if _, err := s.Do(ctx, Request{Domain: co.host, Method: "GET", URL: "https://" + co.host + "/page2", Headers: map[string]string{h: "x"}}); err == nil {
			t.Fatalf("the caller set %s", h)
		}
	}
}

// A verifier that rebuilds the base from a changed request must fail: the
// check isn't vacuous.
func TestOperatorSignatureTampering(t *testing.T) {
	sg := newSigner(t)
	co := ucpCompany(t, sg, "2026-08-25", nil)
	s := newService(t, sg, "")
	var captured *http.Request
	var capturedBody []byte
	co.capture = func(r *http.Request, body []byte) {
		captured, capturedBody = r.Clone(context.Background()), body
	}
	if _, err := s.Do(context.Background(), Request{Domain: co.host, Method: "POST", URL: "https://" + co.host + "/ucp/mcp/orders?q=1", Body: `{"a":1}`,
		Headers: map[string]string{"Content-Type": "application/json"}}); err != nil {
		t.Fatal(err)
	}
	if captured == nil {
		t.Fatal("not received")
	}
	op, _ := sg.operator()
	if sc := checkSignature(captured, capturedBody, &op.PublicKey); sc.err != "" {
		t.Fatalf("untouched request: %s", sc.err)
	}
	type mutation struct {
		name string
		f    func(r *http.Request, body *[]byte)
		want string
	}
	for _, m := range []mutation{
		{"body", func(r *http.Request, b *[]byte) { *b = []byte(`{"a":2}`) }, "digest_mismatch"},
		{"method", func(r *http.Request, b *[]byte) { r.Method = "PUT" }, "signature_invalid"},
		{"path", func(r *http.Request, b *[]byte) { r.URL.Path = "/ucp/mcp/other" }, "signature_invalid"},
		{"ucp-agent", func(r *http.Request, b *[]byte) { r.Header.Set("UCP-Agent", `profile="https://evil.example/p.json"`) }, "signature_invalid"},
		{"query", func(r *http.Request, b *[]byte) { r.URL.RawQuery = "q=2" }, "signature_invalid"},
		{"host", func(r *http.Request, b *[]byte) { r.Host = "evil.example" }, "signature_invalid"},
		{"session", func(r *http.Request, b *[]byte) { r.Header.Set("Poppy-Session", r.Header.Get("Poppy-Session")+"x") }, "signature_invalid"},
		{"content-type", func(r *http.Request, b *[]byte) { r.Header.Set("Content-Type", "text/plain") }, "signature_invalid"},
		{"agent", func(r *http.Request, b *[]byte) { r.Header.Set("Signature-Agent", `sig1="https://evil.example"`) }, "signature_invalid"},
		{"added idempotency key", func(r *http.Request, b *[]byte) { r.Header.Set("Idempotency-Key", "k") }, "coverage_insufficient: idempotency-key"},
	} {
		r := captured.Clone(context.Background()) // copies URL and headers
		body := append([]byte(nil), capturedBody...)
		m.f(r, &body)
		if got := checkSignature(r, body, &op.PublicKey).err; got != m.want {
			t.Errorf("%s: got %q, want %q", m.name, got, m.want)
		}
	}
	// Another key doesn't verify it.
	other, _ := newKey()
	if got := checkSignature(captured, capturedBody, &other.PublicKey).err; got != "key_not_found" {
		t.Errorf("another key: %q", got)
	}
}

// The signature is a SHOULD: a signing service that's down leaves requests
// unsigned but sent, and isn't asked again for a minute.
func TestOperatorSignatureFallback(t *testing.T) {
	sg := newSigner(t)
	co := newCompany(t, sg)
	s := newService(t, sg, "")
	now := time.Now().Add(-2 * sigBackoff)
	s.Now = func() time.Time { return now }
	ctx := context.Background()
	get := func() seen {
		t.Helper()
		resp, err := s.Do(ctx, Request{Domain: co.host, Method: "GET", URL: "https://" + co.host + "/page2"})
		if err != nil || resp.Status != 200 {
			t.Fatalf("%+v %v", resp, err)
		}
		return co.last()
	}
	sg.mu.Lock()
	sg.sigDown = true
	sg.mu.Unlock()
	if got := get(); got.sig.present || got.sig.agent != "" {
		t.Fatalf("signature headers without a signature: %+v", got.sig)
	}
	calls := func() int { sg.mu.Lock(); defer sg.mu.Unlock(); return sg.signs }
	before := calls()
	get()
	if calls() != before {
		t.Fatal("asked the signing service again within the backoff")
	}
	sg.mu.Lock()
	sg.sigDown = false
	sg.mu.Unlock()
	now = time.Now()
	if got := get(); got.sig.err != "" {
		t.Fatalf("after the backoff: %s", got.sig.err)
	}

	// The operator key rotates: the next request signs with the new keyid.
	sg.rotate()
	if got := get(); got.sig.err != "" {
		t.Fatalf("after rotation: %s", got.sig.err)
	}
}
