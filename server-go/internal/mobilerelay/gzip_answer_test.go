package mobilerelay

import (
	"bytes"
	"compress/gzip"
	"io"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A phone that sends x-alma-gzip: 1 takes a whole JSON or text answer
// gzipped (electron/relay-e2e-responder.test.ts "RelayE2EResponder gzip").
func TestGzipsAnswer(t *testing.T) {
	h := func(kv ...string) *jsonx.Object {
		o := jsonx.NewObject()
		for i := 0; i < len(kv); i += 2 {
			o.Set(kv[i], kv[i+1])
		}
		return o
	}
	cases := []struct {
		asked bool
		h     *jsonx.Object
		want  bool
	}{
		{true, h("content-type", "application/json; charset=utf-8", "content-length", "100000"), true},
		{false, h("content-type", "application/json", "content-length", "100000"), false},
		{true, h("content-type", "application/json", "content-length", "200"), false},
		{true, h("content-type", "application/json"), false},
		{true, h("content-type", "application/json", "content-length", "100000", "content-encoding", "br"), false},
		{true, h("content-type", "text/event-stream", "content-length", "100000"), false},
		{true, h("content-type", "image/png", "content-length", "100000"), false},
	}
	for i, c := range cases {
		if got := GzipsAnswer(c.asked, c.h); got != c.want {
			t.Errorf("case %d: got %v, want %v", i, got, c.want)
		}
	}
	raw := bytes.Repeat([]byte(`{"items":[1,2,3]}`), 1000)
	zr, err := gzip.NewReader(bytes.NewReader(gzipBytes(raw)))
	if err != nil {
		t.Fatal(err)
	}
	back, _ := io.ReadAll(zr)
	if !bytes.Equal(back, raw) {
		t.Fatal("gzipBytes did not round-trip")
	}
}
