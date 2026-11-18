package turns

import (
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/providers"
)

// #7: customHeaders shapes the turn used to leave in Node, as
// withUserAgentSuffix (normalizeHeaders + new Headers) handles them in
// Node 22 (undici 7). Each want is what `new Headers(normalized)` returns or
// throws there.
func TestSDKHeadersShapes(t *testing.T) {
	for _, c := range []struct {
		raw  string
		want map[string]string
		err  string
	}{
		// Non-string values: String(v); null is dropped.
		{raw: `{"A":1.5,"b":true,"c":null,"d":{"x":1},"e":[1,null,"x",[2,3]],"f":1e21,"g":-0}`,
			want: map[string]string{"a": "1.5", "b": "true", "d": "[object Object]", "e": "1,,x,2,3", "f": "1e+21", "g": "0"}},
		// A top-level array spreads its indices, a string its code units.
		{raw: `[["x","y"],"z",null]`, want: map[string]string{"0": "x,y", "1": "z"}},
		{raw: `"ab"`, want: map[string]string{"0": "a", "1": "b"}},
		// __proto__ is an assignment in normalizeHeaders: never sent.
		{raw: `{"__proto__":"x","a":"1"}`, want: map[string]string{"a": "1"}},
		// Values are trimmed of HTTP whitespace; latin1 goes out as bytes.
		{raw: `{"a":" \t x y\r\n","b":"éÿ","c":" "}`,
			want: map[string]string{"a": "x y", "b": "\xe9\xff", "c": "\xa0"}},
		// ByteString conversion runs over every value before any name or value
		// is validated.
		{raw: `{"b c":"x","a":"中"}`, err: "Cannot convert argument to a ByteString because the character at index 0 has a value of 20013 which is greater than 255."},
		{raw: `{"a":"xx😀"}`, err: "Cannot convert argument to a ByteString because the character at index 2 has a value of 55357 which is greater than 255."},
		{raw: `"😀"`, err: "Cannot convert argument to a ByteString because the character at index 0 has a value of 55357 which is greater than 255."},
		// Names are lowercased before Headers sees them.
		{raw: `{"ok":"1","X Y":"1"}`, err: `Headers.append: "x y" is an invalid header name.`},
		{raw: `{"":"1"}`, err: `Headers.append: "" is an invalid header name.`},
		{raw: `[]`, want: nil},
		// The invalid value is quoted after normalization.
		{raw: `{"a":"  x\u0000y \n"}`, err: "Headers.append: \"x\x00y\" is an invalid header value."},
		{raw: `{"a":"x\ny"}`, err: "Headers.append: \"x\ny\" is an invalid header value."},
	} {
		got, err := sdkHeaders(parseCustomHeaders(c.raw))
		if c.err != "" {
			var tn interface{ Name() string }
			if err == nil || err.Error() != c.err || !errors.As(err, &tn) || tn.Name() != "TypeError" {
				t.Fatalf("%s: err %v, want TypeError %q", c.raw, err, c.err)
			}
			continue
		}
		if err != nil || len(got) != len(c.want) {
			t.Fatalf("%s: %q %v", c.raw, got, err)
		}
		for k, v := range c.want {
			if got[k] != v {
				t.Fatalf("%s: %s=%q, want %q", c.raw, k, got[k], v)
			}
		}
	}
	// A TypeError without a code: details carry only the message.
	_, err := sdkHeaders(parseCustomHeaders(`{"X Y":"1"}`))
	if c, ok := err.(interface{ Code() string }); !ok || c.Code() != "" {
		t.Fatalf("code %v", err)
	}
	if errors.Is(err, providers.ErrInvalidURL) {
		t.Fatal("not ERR_INVALID_URL")
	}
}

// The useMaxCompletionTokens spread keeps null ("null" in Headers) and
// sends latin1 bytes.
func TestSpreadHeadersShapes(t *testing.T) {
	h := spreadHeaders(map[string][]string{"Authorization": {"Bearer k"}, "X-N": {"1"}}, parseCustomHeaders(`{"x-n":null,"x-l":" é ","0":2}`))
	if h.Get("X-N") != "null" || h.Get("X-L") != "\xe9" || h.Get("0") != "2" || h.Get("Authorization") != "Bearer k" {
		t.Fatalf("%q", h)
	}
}
