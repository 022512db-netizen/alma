package memories

import (
	"encoding/binary"
	"math"
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestParseDailyTime(t *testing.T) {
	cases := []struct {
		in     any
		h, m   int
		wantOK bool
	}{
		{"03:00", 3, 0, true},
		{" 7:05 ", 7, 5, true},
		{"23:59", 23, 59, true},
		{"24:00", 0, 0, false},
		{"12:60", 0, 0, false},
		{"7:5", 0, 0, false},
		{"", 0, 0, false},
		{nil, 0, 0, false},
		{float64(7), 0, 0, false},
	}
	for _, c := range cases {
		h, m, ok := parseDailyTime(c.in)
		if ok != c.wantOK || h != c.h || m != c.m {
			t.Errorf("%v: %d:%d %v", c.in, h, m, ok)
		}
	}
}

func TestDailyTimeErrors(t *testing.T) {
	set := func(v any) *jsonx.Object {
		o := jsonx.NewObject()
		o.Set("dailyTime", v)
		return o
	}
	if h, m, err := dailyTime(set("bad")); err != nil || h != 3 || m != 0 {
		t.Fatalf("fallback: %d:%d %v", h, m, err)
	}
	if _, _, err := dailyTime(set(float64(7))); err == nil || err.Error() != "value.trim is not a function" {
		t.Fatalf("number: %v", err)
	}
	if _, _, err := dailyTime(set(nil)); err == nil || err.Error() != "Cannot read properties of null (reading 'trim')" {
		t.Fatalf("null: %v", err)
	}
}

func TestShouldBackOff(t *testing.T) {
	run := func(status, at string) *jsonx.Object {
		o := jsonx.NewObject()
		o.Set("status", status)
		o.Set("startedAt", at)
		return o
	}
	today := dateKeyOf("2026-11-12T10:00:00.000Z")
	at := "2026-11-12T10:00:00.000Z"
	if !shouldBackOff([]*jsonx.Object{run("failed", at), run("failed", at), run("failed", at)}, today, 3) {
		t.Fatal("three failures today back off")
	}
	if shouldBackOff([]*jsonx.Object{run("failed", at), run("completed", at), run("failed", at)}, today, 3) {
		t.Fatal("a success breaks the streak")
	}
	if shouldBackOff([]*jsonx.Object{run("failed", at), run("failed", "garbage"), run("failed", at)}, today, 3) {
		t.Fatal("an unparsable date matches no day")
	}
}

func TestParseMergeResponse(t *testing.T) {
	cl := []*sleepMemory{{id: "a"}, {id: "b"}}
	del, syn := parseMergeResponse("ok:\n{\"delete\":[\"a\",\"zz\",1,\"b\"],\"synthesize\":[{\"content\":\"  x \"},{\"content\":\" \"},null,7,{\"content\":\"y\",\"durability\":\"temporary\"},{\"content\":\"z\",\"durability\":\"weird\"}]}\nbye", cl)
	if !reflect.DeepEqual(del, []string{"a", "b"}) {
		t.Fatalf("delete: %v", del)
	}
	want := []synthItem{{"x", "permanent"}, {"y", "temporary"}, {"z", "permanent"}}
	if !reflect.DeepEqual(syn, want) {
		t.Fatalf("synth: %+v", syn)
	}
	for _, bad := range []string{"no json", "{not json}", "[1,2]", `{"delete":"a"}`} {
		if d, s := parseMergeResponse(bad, cl); len(d) != 0 || len(s) != 0 {
			t.Errorf("%q: %v %v", bad, d, s)
		}
	}
}

func TestNormalizeMemoryContent(t *testing.T) {
	if got := normalizeMemoryContent("  User likes \n\tgreen  tea　"); got != "User likes green tea" {
		t.Fatalf("%q", got)
	}
	// NFC: e + combining acute equals é.
	if normalizeMemoryContent("café") != normalizeMemoryContent("café") {
		t.Fatal("NFC")
	}
}

func TestCosineSimilarity(t *testing.T) {
	if got := cosineSimilarity([]float32{1, 0}, []float32{1, 0}); got != 1 {
		t.Fatal(got)
	}
	if got := cosineSimilarity([]float32{1, 0}, []float32{0, 1}); got != 0 {
		t.Fatal(got)
	}
	if got := cosineSimilarity([]float32{1, 2}, []float32{1}); got != 0 {
		t.Fatal("length mismatch", got)
	}
	if got := cosineSimilarity([]float32{0, 0}, []float32{1, 1}); got != 0 {
		t.Fatal("zero vector", got)
	}
	if got := cosineSimilarity([]float32{1, 1}, []float32{-1, -1}); math.Abs(got+1) > 1e-12 {
		t.Fatal(got)
	}
}

func TestParseEmbedding(t *testing.T) {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint32(b, math.Float32bits(1.5))
	binary.LittleEndian.PutUint32(b[4:], math.Float32bits(-2))
	if v, ok := parseEmbedding(b); !ok || !reflect.DeepEqual(v, []float32{1.5, -2}) {
		t.Fatalf("blob: %v %v", v, ok)
	}
	if _, ok := parseEmbedding(b[:5]); ok {
		t.Fatal("ragged blob")
	}
	if v, ok := parseEmbedding("[0.5, 2]"); !ok || !reflect.DeepEqual(v, []float32{0.5, 2}) {
		t.Fatalf("json: %v %v", v, ok)
	}
	for _, bad := range []any{"{}", "nope", nil, float64(1)} {
		if _, ok := parseEmbedding(bad); ok {
			t.Errorf("%v parsed", bad)
		}
	}
}

func TestStableSortBy(t *testing.T) {
	ms := []*sleepMemory{{id: "a", content: "2"}, {id: "b", content: "1"}, {id: "c", content: "2"}, {id: "d", content: "1"}}
	stableSortBy(ms, func(a, b *sleepMemory) float64 {
		if a.content < b.content {
			return -1
		}
		if a.content > b.content {
			return 1
		}
		return 0
	})
	var got string
	for _, m := range ms {
		got += m.id
	}
	if got != "bdac" {
		t.Fatal(got)
	}
}

func TestUTF16Less(t *testing.T) {
	// U+FF5E sorts after U+1F600 by code point but before it in UTF-16 units.
	if !utf16Less("\U0001F600", "～") {
		t.Fatal("surrogates sort below U+FF5E in UTF-16")
	}
	if utf16Less("b", "a") || !utf16Less("a", "ab") {
		t.Fatal("plain order")
	}
}
