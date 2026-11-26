package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Settings > Web Search > Cookie Management > Import reads the clipboard.
// main.ts only took cookie-editor JSON (JSON.parse), so anything else on
// the clipboard failed with a bare "SyntaxError: invalid character 'c'
// looking for beginning of value" — a Cookie header copied from DevTools
// ("cookie: a1=…; web_session=…"), Cookie-Editor's "Header String" export,
// a "Copy as cURL" command, or a Netscape cookies.txt.
//
// brCkParseImport takes all of them. JSON keeps main.ts's rules (an array,
// entries without name/value/domain skipped; {"cookies": [...]} is
// unwrapped too). A header string names no domain: its cookies go to
// .xiaohongshu.com, the site this card manages, for a year, so they
// outlive a restart as the browser's own login cookies do.

var errBrCkFormat = errors.New("Invalid cookie format: expected Cookie-Editor JSON, a Cookie header or cookies.txt")

func brCkParseImport(text string, now time.Time) ([]api.BrToolCookie, error) {
	text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	switch {
	case strings.HasPrefix(text, "[") || strings.HasPrefix(text, "{"):
		return brCkParseJSON(text)
	case brCkLooksNetscape(text):
		return brCkParseNetscape(text)
	}
	header := text
	if strings.HasPrefix(strings.ToLower(text), "curl ") {
		header = brCkCurlCookie(text)
	}
	out := brCkParseHeader(header, now)
	if len(out) == 0 {
		return nil, errBrCkFormat
	}
	return out, nil
}

func brCkParseJSON(text string) ([]api.BrToolCookie, error) {
	var raw any
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, fmt.Errorf("SyntaxError: %w", err)
	}
	if m, ok := raw.(map[string]any); ok {
		if cs, ok := m["cookies"].([]any); ok {
			raw = cs
		}
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, errors.New("Invalid cookie format: expected an array")
	}
	valid := []api.BrToolCookie{}
	for _, it := range items {
		m, _ := it.(map[string]any)
		if m == nil {
			continue
		}
		name, _ := m["name"].(string)
		domain, _ := m["domain"].(string)
		v, hasValue := m["value"]
		if name == "" || !hasValue || domain == "" {
			continue // main.ts skips these
		}
		var c api.BrToolCookie
		delete(m, "value") // a number would fail the string field; set below
		b, _ := json.Marshal(m)
		if json.Unmarshal(b, &c) != nil {
			continue
		}
		if s, isStr := v.(string); isStr {
			c.Value = s
		} else {
			c.Value = fmt.Sprint(v)
		}
		valid = append(valid, c)
	}
	return valid, nil
}

// brCkNetscapeFields splits a cookies.txt line: domain, include-subdomains,
// path, secure, expiry, name[, value].
func brCkNetscapeFields(line string) ([]string, bool) {
	f := strings.Split(line, "\t")
	if len(f) == 6 {
		f = append(f, "")
	}
	return f, len(f) == 7
}

func brCkLooksNetscape(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "# Netscape HTTP Cookie File") || strings.HasPrefix(line, "# HTTP Cookie File") {
			return true
		}
		if line == "" || (strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "#HttpOnly_")) {
			continue
		}
		_, ok := brCkNetscapeFields(strings.TrimPrefix(line, "#HttpOnly_"))
		return ok
	}
	return false
}

func brCkParseNetscape(text string) ([]api.BrToolCookie, error) {
	out := []api.BrToolCookie{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		httpOnly := strings.HasPrefix(line, "#HttpOnly_")
		line = strings.TrimPrefix(line, "#HttpOnly_")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f, ok := brCkNetscapeFields(line)
		if !ok || f[0] == "" || f[5] == "" {
			continue
		}
		c := api.BrToolCookie{
			Domain: f[0], Path: f[2], Name: f[5], Value: f[6], HTTPOnly: httpOnly,
			Secure: strings.EqualFold(f[3], "TRUE"),
		}
		if strings.EqualFold(f[1], "TRUE") && !strings.HasPrefix(c.Domain, ".") {
			c.Domain = "." + c.Domain
		}
		c.HostOnly = !strings.HasPrefix(c.Domain, ".")
		if exp, err := strconv.ParseFloat(f[4], 64); err == nil && exp > 0 {
			c.ExpirationDate = exp
		} else {
			c.Session = true
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, errBrCkFormat
	}
	return out, nil
}

// brCkParseHeader reads "name=value; name2=value2", with or without a
// leading "Cookie:".
func brCkParseHeader(header string, now time.Time) []api.BrToolCookie {
	header = strings.TrimSpace(header)
	if len(header) >= 7 && strings.EqualFold(header[:7], "cookie:") {
		header = header[7:]
	}
	exp := float64(now.AddDate(1, 0, 0).Unix())
	out := []api.BrToolCookie{}
	for _, part := range strings.Split(header, ";") {
		name, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		name = strings.TrimSpace(name)
		if !ok || name == "" || strings.ContainsAny(name, " \t\r\n\"'{}[],") {
			continue
		}
		out = append(out, api.BrToolCookie{
			Domain: "." + brCkXhsDomain, Path: "/", Name: name, Value: strings.TrimSpace(value),
			ExpirationDate: exp,
		})
	}
	return out
}

// brCkCurlCookie returns the cookies of a "Copy as cURL" command: its
// -b/--cookie argument or its Cookie header.
func brCkCurlCookie(cmd string) string {
	args := brCkShellWords(cmd)
	for i := 0; i+1 < len(args); i++ {
		switch a := args[i]; a {
		case "-b", "--cookie":
			return args[i+1]
		case "-H", "--header":
			if h := args[i+1]; len(h) >= 7 && strings.EqualFold(h[:7], "cookie:") {
				return h
			}
		}
	}
	return ""
}

// brCkShellWords splits a POSIX shell command line: '…', "…" (with \
// escapes), $'…' and backslash-newline continuations.
func brCkShellWords(s string) []string {
	var words []string
	var cur strings.Builder
	in := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == '\\' && i+1 < len(s):
			i++
			if s[i] != '\n' && s[i] != '\r' {
				cur.WriteByte(s[i])
				in = true
			}
		case ch == '$' && i+1 < len(s) && s[i+1] == '\'':
			i += 2
			for ; i < len(s) && s[i] != '\''; i++ {
				if s[i] == '\\' && i+1 < len(s) {
					i++
				}
				cur.WriteByte(s[i])
			}
			in = true
		case ch == '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				j = len(s) - i - 1
			}
			cur.WriteString(s[i+1 : i+1+j])
			i += j + 1
			in = true
		case ch == '"':
			for i++; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("\"\\$`", s[i+1]) >= 0 {
					i++
				}
				cur.WriteByte(s[i])
			}
			in = true
		case ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteByte(ch)
			in = true
		}
	}
	if in {
		words = append(words, cur.String())
	}
	return words
}
