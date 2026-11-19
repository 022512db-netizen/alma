package ai

import (
	"encoding/json"
	"testing"
)

// A file part keeps its source key order: send-photo's injected part is
// {type, filename, mediaType, url}, the AI SDK's {type, mediaType,
// filename, url}; a Go turn re-marshals the row and must not reorder it.
func TestFilePartKeyOrderRoundTrips(t *testing.T) {
	for _, in := range []string{
		`{"type":"file","filename":"a.png","mediaType":"image/png","url":"file:///a.png"}`,
		`{"type":"file","mediaType":"image/png","filename":"a.png","url":"file:///a.png"}`,
		`{"type":"file","mediaType":"image/png","url":"file:///a.png"}`,
	} {
		var p UIMessagePart
		if err := json.Unmarshal([]byte(in), &p); err != nil {
			t.Fatal(err)
		}
		out, err := json.Marshal(p.Clone())
		if err != nil {
			t.Fatal(err)
		}
		if string(out) != in {
			t.Errorf("round trip\n got %s\nwant %s", out, in)
		}
	}
}
