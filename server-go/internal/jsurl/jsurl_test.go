package jsurl

import (
	"encoding/json"
	"os"
	"testing"
)

type fixtures struct {
	Resolve []struct{ Base, Rel, Out string }
	Parse   []struct {
		Input, Href, Protocol, Hostname, Port, Pathname, Search string
		OK                                                      bool
		Get                                                     map[string]string
	}
	DecodeURIComponent []struct {
		S, Out string
		OK     bool
	} `json:"decodeURIComponent"`
	Base64URL []struct{ S, Out string } `json:"base64url"`
}

func load(t *testing.T) fixtures {
	b, err := os.ReadFile("testdata/fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	var f fixtures
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestResolveMatchesDomino(t *testing.T) {
	for _, c := range load(t).Resolve {
		if got := Resolve(c.Base, c.Rel); got != c.Out {
			t.Errorf("Resolve(%q, %q) = %q, want %q", c.Base, c.Rel, got, c.Out)
		}
	}
}

func TestParseMatchesNode(t *testing.T) {
	sureCount := 0
	for _, c := range load(t).Parse {
		u, ok, sure := Parse(c.Input)
		if !sure {
			continue
		}
		sureCount++
		if ok != c.OK {
			t.Errorf("Parse(%q) ok=%v, want %v", c.Input, ok, c.OK)
			continue
		}
		if !ok {
			continue
		}
		if u.Href() != c.Href || u.Protocol != c.Protocol || u.Hostname != c.Hostname || u.Port != c.Port {
			t.Errorf("Parse(%q) = %q %q %q %q, want %q %q %q %q", c.Input, u.Href(), u.Protocol, u.Hostname, u.Port,
				c.Href, c.Protocol, c.Hostname, c.Port)
		}
		if c.Protocol == "http:" || c.Protocol == "https:" {
			if u.Pathname != c.Pathname || u.Search != c.Search {
				t.Errorf("Parse(%q) path %q search %q, want %q %q", c.Input, u.Pathname, u.Search, c.Pathname, c.Search)
			}
			for _, k := range []string{"uddg", "u", "a", "b", "c", "d", "", "f", "q", "x", "中"} {
				got, has := u.Get(k)
				want, wantHas := c.Get[k]
				if got != want || has != wantHas {
					t.Errorf("Parse(%q).Get(%q) = %q,%v want %q,%v", c.Input, k, got, has, want, wantHas)
				}
			}
		}
	}
	if sureCount < 30 {
		t.Errorf("only %d cases answered", sureCount)
	}
}

func TestDecodeURIComponent(t *testing.T) {
	for _, c := range load(t).DecodeURIComponent {
		got, ok := DecodeURIComponent(c.S)
		if ok != c.OK || (ok && got != c.Out) {
			t.Errorf("DecodeURIComponent(%q) = %q,%v want %q,%v", c.S, got, ok, c.Out, c.OK)
		}
	}
}

func TestBase64URL(t *testing.T) {
	for _, c := range load(t).Base64URL {
		if got, sure := DecodeBase64URLUTF8(c.S); sure && got != c.Out {
			t.Errorf("DecodeBase64URLUTF8(%q) = %q, want %q", c.S, got, c.Out)
		}
	}
}

func TestTextDecode(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"\xEF\xBB\xBFabc", "abc"},
		{"a\xE4\xB8", "a�"},
		{"a\xE4\xB8b", "a�b"},
		{"\xFF\xFE", "��"},
		{"\xED\xA0\x80", "���"},
		{"\xF0\x9F\x98", "�"},
		{"\xC0\x80", "��"},
		{"中\xE4", "中�"},
	} {
		if got := TextDecode([]byte(c.in)); got != c.want {
			t.Errorf("TextDecode(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
