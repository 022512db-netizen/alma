package mcpoauth

import (
	"crypto/sha256"
	"encoding/base64"
	"regexp"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestParamsRoundTrip(t *testing.T) {
	p := parseParams("a=1&b=x+y&c=%7E%zz&&d")
	p.set("a", "2")
	p.append("e", "é ~*")
	p.set("f", "")
	if got, want := p.String(), "a=2&b=x+y&c=%7E%25zz&d=&e=%C3%A9+%7E*&f="; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	q := params{{"k", "1"}, {"k", "2"}, {"j", "3"}}
	q.set("k", "9")
	if q.String() != "k=9&j=3" {
		t.Fatalf("set: %s", q.String())
	}
}

func TestURL(t *testing.T) {
	u, ok := parseURL("http://example.com/a/b?x=1")
	if !ok {
		t.Fatal("parse")
	}
	if u.origin() != "http://example.com" || u.pathname() != "/a/b" || u.search() != "?x=1" || u.href() != "http://example.com/a/b?x=1" {
		t.Fatalf("%s %s %s %s", u.origin(), u.pathname(), u.search(), u.href())
	}
	if got := u.at("/.well-known/x/a/b").href(); got != "http://example.com/.well-known/x/a/b" {
		t.Fatal(got)
	}
	r, _ := parseURL("https://h.test")
	if r.pathname() != "/" || r.href() != "https://h.test/" {
		t.Fatal(r.href())
	}
	if _, ok := parseURL("http://a/../b"); ok {
		t.Fatal("dot segments must not be vouched for")
	}
}

func TestDecrypt(t *testing.T) {
	for _, s := range []string{"", "a", "héllo", "token-with/+_-chars"} {
		if got := decrypt(encrypt(s)); got != s {
			t.Fatalf("%q -> %q", s, got)
		}
	}
	if decrypt("aGk_LQ") != "hi?-" || decrypt("aGk=garbage") != "hi" {
		t.Fatalf("lenient: %q %q", decrypt("aGk_LQ"), decrypt("aGk=garbage"))
	}
}

func TestResourceAllowed(t *testing.T) {
	mk := func(s string) wurl { u, _ := parseURL(s); return u }
	cases := []struct {
		req, conf string
		ok        bool
	}{
		{"https://h/mcp", "https://h/mcp", true},
		{"https://h/mcp/sub", "https://h/mcp", true},
		{"https://h/mcp", "https://h/", true},
		{"https://h/mcpx", "https://h/mcp", false},
		{"https://h/mcp", "https://h/mcp/sub", false},
		{"https://h/mcp", "https://other/mcp", false},
	}
	for _, c := range cases {
		if got := resourceAllowed(mk(c.req), mk(c.conf)); got != c.ok {
			t.Errorf("%s vs %s: %v", c.req, c.conf, got)
		}
	}
}

func TestSelectClientAuthMethod(t *testing.T) {
	sec := &clientInfo{id: "c", secret: "s", hasSecret: true}
	pub := &clientInfo{id: "c"}
	cases := []struct {
		ci   *clientInfo
		sup  []string
		want string
	}{
		{sec, nil, "client_secret_post"},
		{pub, nil, "none"},
		{sec, []string{"client_secret_basic", "client_secret_post"}, "client_secret_basic"},
		{sec, []string{"client_secret_post"}, "client_secret_post"},
		{pub, []string{"client_secret_basic", "none"}, "none"},
		{&clientInfo{id: "c", secret: "s", hasSecret: true, authMethod: "client_secret_post"}, []string{"client_secret_basic", "client_secret_post"}, "client_secret_post"},
		{pub, []string{"private_key_jwt"}, "none"},
	}
	for i, c := range cases {
		if got := selectClientAuthMethod(c.ci, c.sup); got != c.want {
			t.Errorf("%d: %s want %s", i, got, c.want)
		}
	}
}

func TestParseTokens(t *testing.T) {
	parse := func(s string) (*tokens, error) {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return parseTokens(v)
	}
	tk, err := parse(`{"access_token":"a","token_type":"bearer","expires_in":"60","refresh_token":"r"}`)
	if err != nil || tk.expiresIn != 60 || !tk.hasExpires || tk.refreshToken != "r" || !tk.hasRefresh {
		t.Fatalf("%+v %v", tk, err)
	}
	if tk, err = parse(`{"access_token":"a","token_type":"x","expires_in":null}`); err != nil || tk.expiresIn != 0 || !tk.hasExpires {
		t.Fatalf("null: %+v %v", tk, err)
	}
	for _, bad := range []string{`{"token_type":"x"}`, `{"access_token":"a"}`, `{"access_token":"a","token_type":"x","expires_in":"soon"}`, `{"access_token":"a","token_type":"x","expires_in":[]}`, `{"access_token":"a","token_type":"x","scope":1}`, `[]`} {
		if _, err := parse(bad); err == nil {
			t.Errorf("%s: want an error", bad)
		}
	}
}

func TestParseErrorResponse(t *testing.T) {
	e := parseErrorResponse(&response{status: 400, body: []byte(`{"error":"invalid_grant","error_description":"gone"}`)})
	if oauthCode(e) != "invalid_grant" || e.Error() != "gone" {
		t.Fatalf("%v", e)
	}
	e = parseErrorResponse(&response{status: 400, body: []byte(`{"error":"weird"}`)})
	if oauthCode(e) != "server_error" || e.Error() != "" {
		t.Fatalf("unknown code: %v", e)
	}
	e = parseErrorResponse(&response{status: 502, body: []byte(`oops`)})
	if oauthCode(e) != "server_error" || !regexp.MustCompile(`^HTTP 502: Invalid OAuth error response: .*\. Raw body: oops$`).MatchString(e.Error()) {
		t.Fatalf("non-JSON: %v", e)
	}
}

func TestPKCE(t *testing.T) {
	v, c := pkce()
	if !regexp.MustCompile(`^[A-Za-z0-9._~-]{43}$`).MatchString(v) {
		t.Fatal(v)
	}
	sum := sha256.Sum256([]byte(v))
	if c != base64.RawURLEncoding.EncodeToString(sum[:]) {
		t.Fatal(c)
	}
}

func TestIsURL(t *testing.T) {
	for s, want := range map[string]bool{
		"https://a.test/x": true, "custom:thing": true, "javascript:alert(1)": false,
		"data:text/plain,x": false, "nope": false, "http://a/../b": false,
	} {
		if isURL(s) != want {
			t.Errorf("%s: %v", s, !want)
		}
	}
}
