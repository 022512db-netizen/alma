package turns

// G7 (c) part 2 (retryshell.go): generation-error.ts toPublicGenerationError
// and what it reads (limitResetAt, parseDurationMs, retry-classify.ts
// usageLimitResetFromText), on the error Go sent as Node deserializes it
// (go-turn-bridge.ts deserializeError: the TurnError's JSON fields on an
// Error, its originalError, lastError and cause the same).

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

const msMin = 60_000.0

func jsISOms(ms float64) string {
	return time.UnixMilli(int64(math.Trunc(ms))).UTC().Format("2006-01-02T15:04:05.000Z")
}

// optionalString is generation-error.ts's for a string.
func optionalString(s string) (string, bool) {
	t := jsonx.TrimJS(s)
	return t, t != ""
}

// optionalAny is optionalString for a parsed JSON value.
func optionalAny(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return optionalString(x)
	case float64:
		return jsonx.FormatNumber(x), true
	}
	return "", false
}

var (
	redactBearerRE = regexp.MustCompile(`(?i)(authorization\s*[:=]\s*["']?bearer\s+)[^\s,"'}]+`)
	redactKeyRE    = regexp.MustCompile(`(?i)(["']?(?:api[_-]?key|token|secret)["']?\s*[:=]\s*["'])[^"']+(["'])`)
)

// redactSecrets is generation-error.ts's before its .slice(0, 2000), which
// jsSliceValue does where the value is written.
func redactSecrets(s string) string {
	s = redactBearerRE.ReplaceAllString(s, "${1}[REDACTED]")
	return redactKeyRE.ReplaceAllString(s, "${1}[REDACTED]${2}")
}

// jsCut16 is s.slice(0, n) on s's UTF-16 units: the whole characters
// that fit and, when the cut lands inside a surrogate pair, the pair's high
// surrogate, which JS keeps alone (0 when there is none).
func jsCut16(s string, n int) (string, rune) {
	u := 0
	for i, r := range s {
		w := 1
		if r >= 0x10000 {
			w = 2
		}
		if u+w > n {
			if w == 2 && u+1 == n {
				hi, _ := utf16.EncodeRune(r)
				return s[:i], hi
			}
			return s[:i], 0
		}
		u += w
	}
	return s, 0
}

// jsSliceValue is s.slice(0, n) as a value jsonx writes as JSON.stringify
// does: a high surrogate the cut left alone is written "\udXXX" (a Go
// string cannot hold it, and jsonx would write U+FFFD as
// wellFormedJsonStringify does; Node's broadcastThreadSync is plain
// JSON.stringify).
func jsSliceValue(s string, n int) any {
	p, hi := jsCut16(s, n)
	if hi == 0 {
		return p
	}
	q := jsonx.MarshalString(p)
	return jsonx.Raw(q[:len(q)-1] + fmt.Sprintf(`\u%04x"`, hi))
}

type providerErr struct {
	message, typ, code       string
	hasMsg, hasType, hasCode bool
}

// parseProviderError is generation-error.ts's on a parsed JSON value.
func parseProviderError(v any, depth int) providerErr {
	root, _ := jsonx.AsObject(v)
	var errObj *jsonx.Object
	if root != nil {
		errObj, _ = jsonx.AsObject(root.Val("error"))
	}
	if errObj == nil {
		errObj = root
	}
	var nested providerErr
	if errObj != nil && depth < 2 {
		if md, ok := jsonx.AsObject(errObj.Val("metadata")); ok {
			if raw, ok := md.Val("raw").(string); ok {
				if pv, err := jsonx.Parse([]byte(raw)); err == nil {
					nested = parseProviderError(pv, depth+1)
				}
			}
		}
	}
	out := nested
	if errObj != nil {
		if !out.hasMsg {
			out.message, out.hasMsg = optionalAny(errObj.Val("message"))
		}
		if !out.hasType {
			out.typ, out.hasType = optionalAny(errObj.Val("type"))
		}
		if !out.hasCode {
			out.code, out.hasCode = optionalAny(errObj.Val("code"))
		}
	}
	return out
}

var durationRE = regexp.MustCompile(`(\d+(?:\.\d+)?)(ms|h|m|s)`)
var plainSecsRE = regexp.MustCompile(`^\d+(\.\d+)?$`)

// parseDurationMs is generation-error.ts's.
func parseDurationMs(value string) (float64, bool) {
	v := jsonx.TrimJS(value)
	if plainSecsRE.MatchString(v) {
		return jsonx.StringToNumber(v) * 1000, true
	}
	total := 0.0
	matched := ""
	for _, m := range durationRE.FindAllStringSubmatch(v, -1) {
		n := jsonx.StringToNumber(m[1])
		switch m[2] {
		case "h":
			total += n * 3_600_000
		case "m":
			total += n * 60_000
		case "s":
			total += n * 1000
		default:
			total += n
		}
		matched += m[0]
	}
	return total, matched != "" && matched == v
}

func finiteNum(s string) (float64, bool) {
	n := jsonx.StringToNumber(s)
	return n, !math.IsNaN(n) && !math.IsInf(n, 0)
}

// limitResetAt is generation-error.ts's for a plain-object header map.
func limitResetAt(headers map[string]string, body string, hasBody bool, now float64) (string, bool) {
	keys := make([]string, 0, len(headers))
	for k := range headers {
		keys = append(keys, k)
	}
	sort.Strings(keys) // JSON.parse keeps Go's (sorted) key order
	headerOf := func(name string) (string, bool) {
		for _, k := range keys {
			if strings.ToLower(k) == name {
				return optionalString(headers[k])
			}
		}
		return "", false
	}
	var at []float64
	if ms, ok := headerOf("retry-after-ms"); ok {
		if n, ok := finiteNum(ms); ok {
			at = append(at, now+n)
		}
	}
	if ra, ok := headerOf("retry-after"); ok {
		if n, ok := finiteNum(ra); ok {
			at = append(at, now+n*1000)
		} else if d, ok := jsDateParse(ra); ok {
			at = append(at, d)
		}
	}
	for _, name := range keys {
		k := strings.ToLower(name)
		v, ok := headerOf(k)
		if !ok {
			continue
		}
		if strings.HasPrefix(k, "anthropic-ratelimit-") && strings.HasSuffix(k, "-reset") && len(k) > len("anthropic-ratelimit-")+len("-reset")-1 {
			left, ok := headerOf(strings.TrimSuffix(k, "-reset") + "-remaining")
			if d, dok := jsDateParse(v); ok && left == "0" && dok {
				at = append(at, d)
			}
		} else if strings.HasPrefix(k, "x-ratelimit-reset") && (len(k) == len("x-ratelimit-reset") || k[len("x-ratelimit-reset")] == '-') {
			left, lok := headerOf(strings.Replace(k, "-reset", "-remaining", 1))
			if d, ok := parseDurationMs(v); ok && (!lok || left == "0") {
				at = append(at, now+d)
			}
		}
	}
	if hasBody && body != "" {
		if m := retryDelayRE.FindStringSubmatch(body); m != nil {
			if d, ok := parseDurationMs(m[1]); ok {
				at = append(at, now+d)
			}
		}
		if w, ok := usageLimitResetFromText(body, now); ok {
			if d, ok := jsDateParse(w); ok {
				at = append(at, d)
			}
		}
	}
	if len(at) == 0 {
		return "", false
	}
	mx := at[0]
	for _, x := range at[1:] {
		mx = math.Max(mx, x)
	}
	return jsISOms(mx), true
}

var (
	retryDelayRE        = regexp.MustCompile(`"retryDelay"\s*:\s*"([^"]+)"`)
	usageRetryAfterRE   = regexp.MustCompile(`(?i)\bretry[-_\s]?after\s*[:=]\s*(\d+(?:\.\d+)?)\s*(ms|s|sec|secs|seconds?|m|min|mins|minutes?|h|hr|hrs|hours?)?\b`)
	usageResetInRE      = regexp.MustCompile(`(?i)\b(?:try again|resets?)\s+in\s+(?:(\d+)\s*(?:hours?|hrs?|h)(?:\s*(?:,|and)\s*|\s+)?)?(?:(\d+)\s*(?:minutes?|mins?|m)(?:\s*(?:,|and)\s*|\s+)?)?(?:(\d+)\s*(?:seconds?|secs?|s))?`)
	usageISORE          = regexp.MustCompile(`(?i)(?:before|after|until|at|resets?(?: at)?)\s+(\d{4}-\d{2}-\d{2}[T ]\d{1,2}:\d{2}(?::\d{2})?)\s*(?:\(?\s*(?:UTC|GMT)\s*([+-]\d{1,2})?(?::?(\d{2}))?\s*\)?|Z)?`)
	usageClockRE        = regexp.MustCompile(`(?i)(?:before|after|until|at|resets?(?: at)?)\s+(\d{1,2})(?::(\d{2}))?\s*(am|pm)?\s*\(?\s*(?:UTC|GMT)\s*([+-]\d{1,2})?(?::?(\d{2}))?`)
	usageClockIANARE    = regexp.MustCompile(`(?i)(?:before|after|until|try again\s+at|resets?(?:\s+at)?)\s+(\d{1,2})(?::(\d{2}))?\s*(am|pm)?\s*\(([A-Za-z_]+(?:/[A-Za-z0-9_+-]+)+)\)`)
)

func signOr1(n float64) float64 {
	switch {
	case n > 0:
		return 1
	case n < 0:
		return -1
	}
	return 1 // Math.sign(n || 1)
}

func numOr0(s string) float64 {
	if s == "" {
		return 0
	}
	return jsonx.StringToNumber(s)
}

// usageLimitResetFromText is retry-classify.ts's.
func usageLimitResetFromText(text string, now float64) (string, bool) {
	if m := usageRetryAfterRE.FindStringSubmatch(text); m != nil {
		n := jsonx.StringToNumber(m[1])
		if !math.IsNaN(n) && !math.IsInf(n, 0) && n > 0 {
			u := strings.ToLower(m[2])
			ms := n * 1000
			switch {
			case u == "ms":
				ms = n
			case strings.HasPrefix(u, "h"):
				ms = n * 3_600_000
			case strings.HasPrefix(u, "m"):
				ms = n * 60_000
			}
			return jsISOms(now + ms), true
		}
	}
	if m := usageResetInRE.FindStringSubmatch(text); m != nil && (m[1] != "" || m[2] != "" || m[3] != "") {
		ms := numOr0(m[1])*3_600_000 + numOr0(m[2])*60_000 + numOr0(m[3])*1000
		if ms > 0 {
			return jsISOms(now + ms), true
		}
	}
	if m := usageISORE.FindStringSubmatch(text); m != nil {
		off := 0.0
		if m[2] != "" {
			n := jsonx.StringToNumber(m[2])
			off = n*60 + signOr1(n)*numOr0(m[3])
		}
		if base, ok := jsDateParse(strings.Replace(m[1], " ", "T", 1) + "Z"); ok {
			return jsISOms(base - off*msMin), true
		}
	}
	if c := usageClockIANARE.FindStringSubmatch(text); c != nil {
		h := jsonx.StringToNumber(c[1])
		mi := numOr0(c[2])
		ap := strings.ToLower(c[3])
		if ap == "pm" && h < 12 {
			h += 12
		}
		if ap == "am" && h == 12 {
			h = 0
		}
		if h <= 23 && mi <= 59 && (c[2] != "" || ap != "") {
			if loc, err := time.LoadLocation(strings.TrimSpace(c[4])); err == nil {
				nowT := time.UnixMilli(int64(math.Trunc(now)))
				ref := nowT.In(loc)
				cand := time.Date(ref.Year(), ref.Month(), ref.Day(), int(h), int(mi), 0, 0, loc)
				if !cand.After(nowT) {
					cand = cand.AddDate(0, 0, 1)
				}
				return jsISOms(float64(cand.UnixMilli())), true
			}
		}
	}
	c := usageClockRE.FindStringSubmatch(text)
	if c == nil || (c[2] == "" && c[3] == "") {
		return "", false
	}
	h := jsonx.StringToNumber(c[1])
	mi := numOr0(c[2])
	ap := strings.ToLower(c[3])
	if ap == "pm" && h < 12 {
		h += 12
	}
	if ap == "am" && h == 12 {
		h = 0
	}
	if h > 23 || mi > 59 {
		return "", false
	}
	offH := numOr0(c[4])
	offMin := offH*60 + signOr1(offH)*numOr0(c[5])
	d := time.UnixMilli(int64(now)).UTC()
	at := float64(time.Date(d.Year(), d.Month(), d.Day(), int(h), int(mi), 0, 0, time.UTC).UnixMilli()) - offMin*msMin
	for at <= now {
		at += 24 * 60 * msMin
	}
	for at-now > 24*60*msMin {
		at -= 24 * 60 * msMin
	}
	return jsISOms(at), true
}

// publicGenerationError is toPublicGenerationError(error) (the fallback
// 'Generation failed').
func publicGenerationError(e *nodebridge.TurnError, nowT time.Time) *jsonx.Object {
	now := float64(nowT.UnixMilli())
	var message, providerMessage, typ, code, responseBody, resetAt string
	var hasMessage, hasProvider, hasType, hasCode, hasBody, hasReset bool
	var statusCode *float64
	var retryable *bool
	take := func(dst *string, has *bool, v string, ok bool) {
		if !*has && ok {
			*dst, *has = v, true
		}
	}
	queue := []*nodebridge.TurnError{e}
	seen := map[*nodebridge.TurnError]bool{}
	for len(queue) > 0 && len(seen) < 12 {
		r := queue[0]
		queue = queue[1:]
		if r == nil || seen[r] {
			continue
		}
		seen[r] = true
		v, ok := optionalString(r.Message)
		take(&message, &hasMessage, v, ok)
		if statusCode == nil && r.StatusCode != 0 {
			s := float64(r.StatusCode)
			statusCode = &s
		}
		if retryable == nil && r.IsRetryable != nil {
			b := *r.IsRetryable
			retryable = &b
		}
		if !hasReset && (len(r.ResponseHeaders) > 0 || r.ResponseBody != "") {
			resetAt, hasReset = limitResetAt(r.ResponseHeaders, r.ResponseBody, r.ResponseBody != "", now)
		}
		if _, ok := optionalString(r.ResponseBody); ok {
			take(&responseBody, &hasBody, redactSecrets(jsonx.TrimJS(r.ResponseBody)), true)
			if pv, err := jsonx.Parse([]byte(r.ResponseBody)); err == nil {
				pe := parseProviderError(pv, 0)
				take(&providerMessage, &hasProvider, pe.message, pe.hasMsg)
				take(&typ, &hasType, pe.typ, pe.hasType)
				take(&code, &hasCode, pe.code, pe.hasCode)
			}
		}
		// 'code' in record: the record itself is a provider payload.
		if r.Code != "" {
			m, mok := optionalString(r.Message)
			take(&providerMessage, &hasProvider, m, mok)
			c, cok := optionalString(r.Code)
			take(&code, &hasCode, c, cok)
		}
		queue = append(queue, r.LastError, r.OriginalError, r.Cause)
	}
	isRateLimit := (statusCode != nil && *statusCode == 429) || fatalProviderError(e) == "usage-limit"
	if !isRateLimit {
		k := strings.ToLower(code + " " + typ)
		for _, s := range []string{"rate_limit", "ratelimit", "usage_limit", "quota", "resource_exhausted", "too_many_requests"} {
			if strings.Contains(k, s) {
				isRateLimit = true
				break
			}
		}
	}
	if !hasReset && isRateLimit {
		resetAt, hasReset = usageLimitResetFromText(providerMessage+"\n"+message, now)
	}
	o := jsonx.NewObject()
	switch {
	case hasProvider:
		o.Set("message", providerMessage)
	case hasMessage:
		o.Set("message", message)
	default:
		o.Set("message", "Generation failed")
	}
	if statusCode != nil {
		o.Set("statusCode", *statusCode)
	}
	if hasType && typ != "" {
		o.Set("type", typ)
	}
	if hasCode && code != "" {
		o.Set("code", code)
	}
	if retryable != nil {
		o.Set("retryable", *retryable)
	}
	if hasBody && responseBody != "" {
		o.Set("responseBody", jsSliceValue(responseBody, 2000))
	}
	if hasReset && resetAt != "" {
		o.Set("resetAt", resetAt)
	}
	return o
}
