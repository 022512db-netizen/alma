package mcpoauth

import (
	"errors"
	"net/url"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// wurl is a URL as `new URL()` holds it, for the http(s) URLs Go reads the
// same way WHATWG does (providers.ParseFetchURL). Anything else ends the
// flow with an "unsupported URL" error: the SDK would have gone on with it.
type wurl struct{ u *url.URL }

func parseURL(raw string) (wurl, bool) {
	u, ok := providers.ParseFetchURL(raw)
	if !ok {
		return wurl{}, false
	}
	return wurl{u: u}, true
}

func mustURL(raw string) (wurl, error) {
	w, ok := parseURL(raw)
	if !ok {
		return wurl{}, errors.New("server-go: unsupported URL " + raw)
	}
	return w, nil
}

// origin is url.origin.
func (w wurl) origin() string { return w.u.Scheme + "://" + w.u.Host }

// pathname is url.pathname.
func (w wurl) pathname() string {
	if p := w.u.EscapedPath(); p != "" {
		return p
	}
	return "/"
}

// search is url.search ("" for an empty query).
func (w wurl) search() string {
	if w.u.RawQuery == "" {
		return ""
	}
	return "?" + w.u.RawQuery
}

// href is url.href (these URLs carry no fragment).
func (w wurl) href() string {
	s := w.origin() + w.pathname()
	if w.u.RawQuery != "" || w.u.ForceQuery {
		s += "?" + w.u.RawQuery
	}
	return s
}

// at is new URL(path, w) for a path starting with "/" made of a pathname's
// characters: the origin with that path.
func (w wurl) at(path string) wurl {
	u := *w.u
	u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment = "", false, "", ""
	u.Path, _ = url.PathUnescape(path)
	u.RawPath = path
	return wurl{u: &u}
}

// ---- application/x-www-form-urlencoded (URLSearchParams) ----

type param struct{ k, v string }

type params []param

// parseParams is new URLSearchParams(query).
func parseParams(q string) params {
	var out params
	for _, seq := range strings.Split(q, "&") {
		if seq == "" {
			continue
		}
		k, v, _ := strings.Cut(seq, "=")
		out = append(out, param{formDecode(k), formDecode(v)})
	}
	return out
}

func formDecode(s string) string {
	s = strings.ReplaceAll(s, "+", " ")
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			b = append(b, unhex(s[i+1])<<4|unhex(s[i+2]))
			i += 2
			continue
		}
		b = append(b, s[i])
	}
	return jsonx.DecodeUTF8(b)
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	}
	return c - 'A' + 10
}

// set is searchParams.set: the first k replaced, the others removed.
func (p *params) set(k, v string) {
	out, done := (*p)[:0:0], false
	for _, kv := range *p {
		if kv.k != k {
			out = append(out, kv)
		} else if !done {
			out = append(out, param{k, v})
			done = true
		}
	}
	if !done {
		out = append(out, param{k, v})
	}
	*p = out
}

func (p *params) append(k, v string) { *p = append(*p, param{k, v}) }

// String is searchParams.toString().
func (p params) String() string {
	var b strings.Builder
	for i, kv := range p {
		if i > 0 {
			b.WriteByte('&')
		}
		formEncode(&b, kv.k)
		b.WriteByte('=')
		formEncode(&b, kv.v)
	}
	return b.String()
}

func formEncode(b *strings.Builder, s string) {
	const hexd = "0123456789ABCDEF"
	s = strings.ToValidUTF8(s, "�")
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '*', c == '-', c == '.', c == '_':
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			b.WriteByte('%')
			b.WriteByte(hexd[c>>4])
			b.WriteByte(hexd[c&15])
		}
	}
}

// withParams is the URL after url.searchParams changes: its query is the
// serialized params (none: no "?").
func (w wurl) withParams(p params) wurl {
	u := *w.u
	u.RawQuery = p.String()
	u.ForceQuery = false
	return wurl{u: &u}
}
