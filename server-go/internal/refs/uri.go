package refs

import (
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Kinds is REFERENCE_KINDS (shared/lib/references/core.ts), in order.
var Kinds = []string{
	"date", "thread", "message", "snippet", "file", "project", "host", "skill", "agent", "mission",
	"plan", "prompt", "mcp", "model", "memory", "artifact", "tool", "task", "provider", "cron",
	"module", "mail", "rearview", "crystal", "bundle", "scratch",
}

const (
	scheme       = "alma://"
	maxURILength = 4096
)

// utf16Len is a JS string's length.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// encodeSegment is core.ts's encodeSegment: encodeURIComponent, with
// ()!'* escaped too, so only A-Z a-z 0-9 - _ . ~ stay as they are.
func encodeSegment(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}

// decodeSegment is decodeURIComponent, keeping the segment when it throws
// (a bad escape or bytes that are not UTF-8).
func decodeSegment(s string) string {
	d, err := url.PathUnescape(s)
	if err != nil || !utf8.ValidString(d) {
		return s
	}
	return d
}

// FormatURI is formatReferenceUri.
func FormatURI(kind string, segments ...string) string {
	parts := make([]string, 0, len(segments))
	for _, s := range segments {
		if s != "" {
			parts = append(parts, encodeSegment(s))
		}
	}
	return scheme + kind + "/" + strings.Join(parts, "/")
}

// hostLower is the JS toLowerCase of a URI host, as far as matching a kind
// goes: U+0130 lower-cases to two code points in JS ("i̇"), which no kind
// contains, while Go would give a plain "i".
func hostLower(s string) (string, bool) {
	if strings.ContainsRune(s, 'İ') {
		return "", false
	}
	return strings.ToLower(s), true
}

// ParseURI is parseReferenceUri for a string: the canonical URI and its
// kind, ok=false where Node returns null.
func ParseURI(raw string) (uri, kind string, ok bool) {
	if raw == "" || utf16Len(raw) > maxURILength {
		return "", "", false
	}
	t := jsonx.TrimJS(raw)
	if len(t) < len(scheme) || !strings.EqualFold(t[:len(scheme)], scheme) {
		return "", "", false
	}
	rest := t[len(scheme):]
	if i := strings.IndexAny(rest, "#?"); i >= 0 {
		rest = rest[:i]
	}
	raws := strings.Split(rest, "/")
	host, hok := hostLower(raws[0])
	if !hok {
		return "", "", false
	}
	var segs []string
	for _, s := range raws[1:] {
		if s != "" {
			segs = append(segs, decodeSegment(s))
		}
	}
	known := false
	for _, k := range Kinds {
		if k == host {
			known = true
			break
		}
	}
	if !known {
		return "", "", false
	}
	switch host {
	case "thread":
		if len(segs) == 0 || segs[0] == "new" {
			return "", "", false
		}
		if len(segs) >= 3 && segs[1] == "message" {
			return FormatURI("thread", segs[0], "message", segs[2]), "message", true
		}
		return FormatURI("thread", segs[0]), "thread", true
	case "message":
		if len(segs) < 2 {
			return "", "", false
		}
		return FormatURI("thread", segs[0], "message", segs[1]), "message", true
	case "file", "plan", "mcp":
		if len(segs) < 1 {
			return "", "", false
		}
	case "model", "tool":
		if len(segs) < 2 {
			return "", "", false
		}
	case "artifact":
		if len(segs) < 3 {
			return "", "", false
		}
	default:
		if len(segs) != 1 || segs[0] == "" {
			return "", "", false
		}
	}
	return FormatURI(host, segs...), host, true
}

// URISegments splits a canonical URI (ParseURI's) into its kind and decoded
// segments: parseReferenceUri's kind and segments for it.
func URISegments(canon string) (host string, segs []string) {
	raws := strings.Split(strings.TrimPrefix(canon, scheme), "/")
	for _, s := range raws[1:] {
		if s != "" {
			segs = append(segs, decodeSegment(s))
		}
	}
	return raws[0], segs
}
