package app

import (
	"encoding/json"
	"testing"
)

func TestSbParseChronologyParity(t *testing.T) {
	cases := []string{
		`{}`,
		`{"model":"gpt-4o"}`,
		`{"model":"gpt-4o","chronology":{"lastUserMessageAt":"2026-12-08T10:20:30Z","firstUserMessageAt":"2026-12-01T00:00:00Z","coverage":"full"}}`,
		`{"nested":{"chronology":{"lastUserMessageAt":"wrong"}},"chronology":{"lastUserMessageAt":"2026-12-08T11:00:00Z","extra":[1,2,{"a":"b"}],"coverage":"partial"}}`,
		`{"chronology":{"lastUserMessageAt":"2026-12-08T10:00:00\u005a","coverage":"escaped"}}`,
		`{"chronology":null}`,
		`{"chronology":{}}`,
		`{"chronology":{"lastUserMessageAt":null,"firstUserMessageAt":"2026-12-02T00:00:00Z"}}`,
		`{"chronology":{"lastUserMessageAt":"a","lastUserMessageAt":"b"}}`,
		`{"chronology":{"lastUserMessageAt":"broken"`,
	}
	for _, raw := range cases {
		var want, got sbChronology
		_ = json.Unmarshal([]byte(raw), &want)
		sbParseChronology([]byte(raw), &got)
		if got != want {
			t.Errorf("sbParseChronology(%s) = %+v, want %+v", raw, got, want)
		}
	}
}

func BenchmarkSbParseChronology(b *testing.B) {
	meta := []byte(`{"model":"claude-opus-4-5","provider":"anthropic","tokens":12345,"activePath":["m1","m2","m3"],"chronology":{"firstUserMessageAt":"2026-11-01T08:00:00.000Z","lastUserMessageAt":"2026-12-08T17:11:34.950Z","coverage":"complete","messageCount":42}}`)
	b.Run("json.Unmarshal", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			var ch sbChronology
			_ = json.Unmarshal(meta, &ch)
		}
	})
	b.Run("sbParseChronology", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			var ch sbChronology
			sbParseChronology(meta, &ch)
		}
	})
}
