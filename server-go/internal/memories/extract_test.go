package memories

import (
	"reflect"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestParseMemoryResponse(t *testing.T) {
	cases := []struct {
		in   string
		want []memoryOp
	}{
		{"nothing here", nil},
		{`["NO_MEMORY"]`, nil},
		{"```json\n[\"likes tea\", {\"content\": \"meeting at 3\", \"durability\": \"temporary\"}]\n```", []memoryOp{
			{"likes tea", "permanent", "add"},
			{"meeting at 3", "temporary", "add"},
		}},
		{`[{"content": "old job", "operation": "delete"}, {"content": "NO_MEMORY"}, {"content": 7}, null, 3, {"content": "x", "operation": "ADD", "durability": "TEMPORARY"}]`, []memoryOp{
			{"old job", "permanent", "delete"},
			{"x", "permanent", "add"},
		}},
		{`{"content": "not an array"}`, nil},
	}
	for _, c := range cases {
		if got := parseMemoryResponse(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("parseMemoryResponse(%q) = %#v, want %#v", c.in, got, c.want)
		}
	}
}

func TestLocalClock(t *testing.T) {
	at := time.Date(2026, 3, 4, 7, 8, 9, 0, time.UTC)
	pm := time.Date(2026, 3, 4, 19, 8, 9, 0, time.UTC)
	cases := []struct {
		samples      []string
		ok           bool
		wantAM, want string
	}{
		{[]string{"4:05:06 AM", "3:04:05 PM"}, true, "7:08:09 AM", "7:08:09 PM"},
		{[]string{"4:05:06 AM", "3:04:05 PM"}, true, "7:08:09 AM", "7:08:09 PM"},
		{[]string{"04:05:06", "15:04:05"}, true, "07:08:09", "19:08:09"},
		{[]string{"4:05:06", "15:04:05"}, true, "7:08:09", "19:08:09"},
		// Every pair turns' icuTimeSamples writes.
		{[]string{"4:05:06 am", "3:04:05 pm"}, true, "7:08:09 am", "7:08:09 pm"},
		{[]string{"4:05:06 a.m.", "3:04:05 p.m."}, true, "7:08:09 a.m.", "7:08:09 p.m."},
		{[]string{"上午4:05:06", "下午3:04:05"}, true, "上午7:08:09", "下午7:08:09"},
		{[]string{"오전 4:05:06", "오후 3:04:05"}, true, "오전 7:08:09", "오후 7:08:09"},
		{[]string{"04.05.06", "15.04.05"}, true, "07.08.09", "19.08.09"},
		{[]string{"04:05:06 ص", "3:04:05 م"}, false, "", ""},
		{[]string{"04:05:06 AM", "03:04:05 PM"}, false, "", ""},
		{[]string{"4:05:06", "3:04:05"}, false, "", ""},
		{[]string{"4.05.06", "15:04:05"}, false, "", ""},
		{[]string{"4:05:06 AM"}, false, "", ""},
		{nil, false, "", ""},
	}
	if f, ok := localClock([]string{"4:05:06 am", "3:04:05 pm"}); !ok ||
		f(time.Date(2026, 3, 4, 0, 1, 2, 0, time.UTC)) != "12:01:02 am" || f(time.Date(2026, 3, 4, 12, 1, 2, 0, time.UTC)) != "12:01:02 pm" {
		t.Error("noon and midnight are 12")
	}
	for _, c := range cases {
		f, ok := localClock(c.samples)
		if ok != c.ok {
			t.Errorf("localClock(%q) ok = %v", c.samples, ok)
			continue
		}
		if !ok {
			continue
		}
		if got := f(at); got != c.wantAM {
			t.Errorf("localClock(%q)(07:08:09) = %q, want %q", c.samples, got, c.wantAM)
		}
		if got := f(pm); got != c.want {
			t.Errorf("localClock(%q)(19:08:09) = %q, want %q", c.samples, got, c.want)
		}
	}
}

func TestUIText(t *testing.T) {
	part := func(typ string, text any) any {
		o := jsonx.NewObject()
		o.Set("type", typ)
		o.Set("text", text)
		return o
	}
	text, ok := uiText([]any{part("text", "a"), part("reasoning", "skip"), part("text", 5.0), part("text", "b"), "loose"})
	if !ok || text != "a\nb" {
		t.Errorf("uiText = %q, %v", text, ok)
	}
	if _, ok := uiText([]any{nil}); ok {
		t.Error("uiText with a null part: ok, want Node's TypeError")
	}
}

func TestPersonEntry(t *testing.T) {
	cases := map[string][]string{
		"PERSON:Boey: works as a designer": {"Boey", "works as a designer"},
		"PERSON: Ann :\n likes\ncats":      {" Ann ", "likes\ncats"},
		"PERSON:Boey:":                     nil,
		"PERSON::fact":                     nil,
		"PERSON:Boey: a: b":                {"Boey", "a: b"},
	}
	for in, want := range cases {
		m := personEntry.FindStringSubmatch(in)
		var got []string
		if m != nil {
			got = m[1:]
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("personEntry(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIndexSpan(t *testing.T) {
	for in, want := range map[string]string{
		"Delete [1, 3]": "[1, 3]",
		"none: []":      "[]",
		"[ 1,　2]":       "[ 1,　2]",
		"[1.5]":         "",
		`["1"]`:         "",
	} {
		if got := indexSpan.FindString(in); got != want {
			t.Errorf("indexSpan(%q) = %q, want %q", in, got, want)
		}
	}
}
