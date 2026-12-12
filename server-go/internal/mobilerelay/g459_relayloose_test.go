package mobilerelay

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G459: Buffer.from(_, 'base64url') skips what is not base64, takes '+'
// and '/', stops at '=', and drops a lone last character; a truthy
// non-object mobileRelay reads as no section.
func TestG459NodeBase64(t *testing.T) {
	std := base64.StdEncoding.EncodeToString
	payload := []byte(`{"email":"me@x.test","n":"~~~???>>>"}`)
	for _, c := range []struct{ in, want string }{
		{base64.RawURLEncoding.EncodeToString(payload), string(payload)},
		{std(payload), string(payload)},
		{strings.TrimRight(std(payload), "="), string(payload)},
		{"QUJD\nRA", "ABCD"},
		{"QU*JD.RA", "ABCD"},
		{"QUJDR", "ABC"},
		{"QQ=QUJD", "A"},
		{"", ""},
	} {
		if got := string(nodeBase64(c.in)); got != c.want {
			t.Fatalf("%q: %q, want %q", c.in, got, c.want)
		}
	}
	key := "h." + std([]byte(`{"email":"me@x.test"}`)) + ".s"
	if e, ok := accountEmail(key); !ok || e != "me@x.test" {
		t.Fatalf("std alphabet: %v %v", e, ok)
	}
}

func TestG459StatusSection(t *testing.T) {
	key := "h." + base64.RawURLEncoding.EncodeToString([]byte(`{"email":"me@x.test"}`)) + ".s"
	for _, c := range []struct {
		st     string
		email  string
		signed bool
	}{
		{`{"mobileRelay":"on"}`, "", false},
		{`{"mobileRelay":true}`, "", false},
		{`{"mobileRelay":3}`, "", false},
		{`{"mobileRelay":[1]}`, "", false},
		{`{"mobileRelay":{"registrationKey":"` + key + `"}}`, "me@x.test", true},
	} {
		v, err := jsonx.Parse([]byte(c.st))
		if err != nil {
			t.Fatal(err)
		}
		st, _ := jsonx.AsObject(v)
		e, ok := StoredAccountEmail(st)
		if !ok || e != c.email {
			t.Fatalf("%s: email %q %v", c.st, e, ok)
		}
		signed, _, ok := StoredSignIn(st)
		if !ok || signed != c.signed {
			t.Fatalf("%s: signed %v %v", c.st, signed, ok)
		}
	}
}
