package threadshttp

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestSteerMetadata: {...messageOriginMetadata(withNormalizedReplyTo(meta)),
// steering: true}, key order as the spread writes it; what Go cannot
// reproduce falls back.
func TestSteerMetadata(t *testing.T) {
	for _, c := range []struct{ in, want, why string }{
		{"", `{"source":"app","sentAtTimeZone":"unknown","steering":true}`, ""},
		{"null", `{"source":"app","sentAtTimeZone":"unknown","steering":true}`, ""},
		{`{"sentAtTimeZone":"Asia/Shanghai","x":1}`, `{"sentAtTimeZone":"Asia/Shanghai","x":1,"source":"app","steering":true}`, ""},
		{`{"source":"ios","sentAtTimeZone":""}`, `{"source":"app","sentAtTimeZone":"unknown","steering":true}`, ""},
		{`{"sentAtTimeZone":7}`, `{"sentAtTimeZone":"unknown","source":"app","steering":true}`, ""},
		{`{"replyTo":{"messageId":" m1 ","threadId":"t","role":"user","excerpt":"hi there","extra":1},"a":2}`,
			`{"a":2,"replyTo":{"messageId":"m1","threadId":"t","role":"user","excerpt":"hi there"},"source":"app","sentAtTimeZone":"unknown","steering":true}`, ""},
		{`{"replyTo":{"messageId":"optimistic-1"},"a":2}`, `{"a":2,"source":"app","sentAtTimeZone":"unknown","steering":true}`, ""},
		{`{"replyTo":null}`, `{"source":"app","sentAtTimeZone":"unknown","steering":true}`, ""},
		{`{"replyTo":{"messageId":"m","role":"bot"}}`, `{"replyTo":{"messageId":"m","threadId":"","role":"assistant","excerpt":""},"source":"app","sentAtTimeZone":"unknown","steering":true}`, ""},
		{`{"replyTo":{"messageId":"m","excerpt":"# heading"}}`, `{"replyTo":{"messageId":"m","threadId":"","role":"assistant","excerpt":"heading"},"source":"app","sentAtTimeZone":"unknown","steering":true}`, ""},
		{`{"replyTo":{"messageId":"m","excerpt":"\ufffd"}}`, "", "replyTo excerpt"},
		{`{"sentAtTimeZone":"US/Pacific"}`, "", "time zone"},
		{`[1]`, "", "metadata"},
		{`"s"`, "", "metadata"},
	} {
		meta, why := steerMetadata(json.RawMessage(c.in))
		if why != c.why {
			t.Errorf("%s: why %q, want %q", c.in, why, c.why)
			continue
		}
		if why == "" {
			if got := string(jsonx.Marshal(meta)); got != c.want {
				t.Errorf("%s:\n got %s\nwant %s", c.in, got, c.want)
			}
		}
	}
}

func TestSteerParticipation(t *testing.T) {
	parts := func(s string) []any {
		v, _ := jsonx.Parse([]byte(s))
		return v.([]any)
	}
	meta := func(s string) *jsonx.Object {
		v, _ := jsonx.Parse([]byte(s))
		o, _ := jsonx.AsObject(v)
		return o
	}
	for _, c := range []struct {
		parts, meta string
		want        bool
	}{
		{`[{"type":"text","text":"hi"}]`, `{}`, true},
		{`[]`, `{}`, true},
		{`[{"type":"file"},{"type":"text","text":"[System Event - CronJob \"x\"] run"}]`, `{}`, false},
		{`[{"type":"text","text":"hi"},{"type":"text","text":"[System Event - CronJob \"x\"]"}]`, `{}`, true},
		{`[{"type":"text","text":"hi"}]`, `{"automated":true}`, false},
		{`[{"type":"text","text":"hi"}]`, `{"isCompactionIndicator":1}`, false},
		{`[{"type":"text","text":"hi"}]`, `{"automated":0}`, true},
	} {
		if got := steerParticipation(parts(c.parts), meta(c.meta)); got != c.want {
			t.Errorf("%s %s: %v, want %v", c.parts, c.meta, got, c.want)
		}
	}
}
