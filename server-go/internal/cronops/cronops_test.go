package cronops

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func parse(t *testing.T, s string) any {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func withLocal(t *testing.T, loc *time.Location) {
	old := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = old })
}

func TestDate(t *testing.T) {
	withLocal(t, time.FixedZone("x", 8*3600))
	utc := func(y, m, d int) float64 {
		return float64(time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC).UnixMilli())
	}
	for _, c := range []struct {
		in any
		ms float64
		ok bool
	}{
		{nil, 0, true},
		{true, 1, true},
		{false, 0, true},
		{"2026-03-05", utc(2026, 3, 5), true},
		{"2026-03", utc(2026, 3, 1), true},
		{"2026", utc(2026, 1, 1), true},
		{"2026-03-05T10:00", utc(2026, 3, 5) + 2*3600e3, true},
		{"2026-03-05 10:00:30", utc(2026, 3, 5) + 2*3600e3 + 30e3, true},
		{"2026-03-05T10:00:30.5", utc(2026, 3, 5) + 2*3600e3 + 30500, true},
		{"2026-02-30", 0, false},
		{"2026-13-01", 0, false},
		{"2026-03-05T24:00", 0, false},
		{"2026-03-05 10:00:30.5", 0, false},
		{"March 5, 2026", 0, false},
		{"2026-03-05T10:00Z", 0, false},
		{float64(5), 0, false},
	} {
		ms, ok := Date(c.in)
		if ok != c.ok || (ok && ms != c.ms) {
			t.Errorf("Date(%#v) = %v, %v; want %v, %v", c.in, ms, ok, c.ms, c.ok)
		}
	}
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	withLocal(t, ny)
	for _, s := range []string{"2026-03-08T02:30", "2026-11-01 01:30"} {
		if _, ok := Date(s); ok {
			t.Errorf("Date(%q): a DST gap or overlap answered in Go", s)
		}
	}
	if ms, ok := Date("2026-07-01T12:00"); !ok || ms != utc(2026, 7, 1)+16*3600e3 {
		t.Errorf("Date(summer) = %v, %v", ms, ok)
	}
}

func TestReplyExcerpt(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"  # Hello   world\n- item ", "Hello world item"},
		{"see @[doc](alma://file/abc) now", "see @doc now"},
		{"<think>x</think>answer", "answer"},
		{"<quote>q</quote> asked\n\n```js\ncode\n```", "asked code"},
		{"<think>never closed", ""},
		{strings.Repeat("a", 300), strings.Repeat("a", 279) + "…"},
		{strings.Repeat("a", 278) + " " + strings.Repeat("b", 5), strings.Repeat("a", 278) + "…"},
		// G455: JavaScript's other line breaks and spaces
		{"a\rb", "a b"}, {"a\u00a0b", "a b"}, {"a\u2028- b", "a b"},
	} {
		got, ok := ReplyExcerpt(c.in)
		if !ok || got != c.want {
			t.Errorf("ReplyExcerpt(%q) = %q, %v; want %q", c.in, got, ok, c.want)
		}
	}
	for _, in := range []string{strings.Repeat("a", 278) + "😀b", "a\ufffd"} {
		if _, ok := ReplyExcerpt(in); ok {
			t.Errorf("ReplyExcerpt(%q) answered in Go", in)
		}
	}
}

func TestPickReplyTarget(t *testing.T) {
	path := parse(t, `[
		{"id":"u1","message":{"role":"user","parts":[{"type":"text","text":"first ask"}]},"metadata":{}},
		{"id":"a1","message":{"role":"assistant","parts":[{"type":"text","text":"ok"}]}},
		{"id":"u2","message":{"role":"user","parts":[{"type":"text","text":"[System Event - CronJob \"x\"] run"}]}},
		{"id":"u3","message":{"role":"user","parts":[{"type":"text","text":"while busy"}]},"metadata":{"personalBusy":true}},
		{"id":"u4","message":{"role":"user","parts":[{"type":"text","text":"nudge"}]},"metadata":{"personalNudge":true}},
		{"id":"src","message":{"role":"assistant","parts":[]}}
	]`).([]any)
	r, err := PickReplyTarget(path, "T", "src", true)
	if err != nil || r == nil {
		t.Fatalf("PickReplyTarget = %v, %v", r, err)
	}
	if got := jsonx.MarshalString(r); got != `{"messageId":"u1","threadId":"T","role":"user","excerpt":"first ask"}` {
		t.Errorf("replyTo = %s", got)
	}
	// Right under the request, only `always` quotes it.
	if r, _ := PickReplyTarget(path[:2], "T", "a1", false); r != nil {
		t.Errorf("adjacent quote without always: %s", jsonx.MarshalString(r))
	}
	if r, _ := PickReplyTarget(path[:2], "T", "a1", true); r == nil {
		t.Error("adjacent quote with always: nil")
	}
	// No `before` on the path: the end of the path.
	if r, _ := PickReplyTarget(path, "T", "gone", true); r == nil || r.Val("messageId") != "u1" {
		t.Errorf("before not on path: %v", r)
	}
	if r, _ := PickReplyTarget(nil, "T", "", true); r != nil {
		t.Error("empty path quoted something")
	}
	opt := parse(t, `[{"id":"optimistic-1","message":{"role":"user","parts":[{"type":"text","text":"hi"}]}}]`).([]any)
	if r, _ := PickReplyTarget(opt, "T", "", true); r != nil {
		t.Error("optimistic id quoted")
	}
	if _, err := PickReplyTarget([]any{nil}, "T", "", true); err == nil {
		t.Error("a null row answered in Go")
	}
}

func TestResponseText(t *testing.T) {
	for _, c := range []struct{ parts, resp, final string }{
		{`[{"type":"text","text":"I'll check"},{"type":"tool-Read","state":"output-available"},{"type":"text","text":"Done."}]`, "I'll check\nDone.", "Done."},
		{`[{"type":"text","text":"a"},{"type":"tool-AttemptCompletion","output":{"result":" r "}}]`, "a\n\nr", "r"},
		{`[{"type":"text","text":"has r inside"},{"type":"tool-AttemptCompletion","input":{"result":"r"},"output":{"result":"  "}}]`, "has r inside", "r"},
		{`[{"type":"text","text":"narration"},{"type":"dynamic-tool"}]`, "narration", "narration"},
		{`[{"type":"tool-AttemptCompletion","output":{}},{"type":"text","text":" x "}]`, "x", "x"},
		{`[]`, "", ""},
	} {
		parts := parse(t, c.parts).([]any)
		if got := AssistantResponseText(parts); got != c.resp {
			t.Errorf("AssistantResponseText(%s) = %q, want %q", c.parts, got, c.resp)
		}
		if got := FinalResponseText(parts); got != c.final {
			t.Errorf("FinalResponseText(%s) = %q, want %q", c.parts, got, c.final)
		}
	}
}
