package app

import (
	"encoding/json"
	"strings"
	"testing"
)

// A pick reported while no thread is open still reaches the send path
// (cmpSubmit(""), which creates the thread), instead of being dropped.
func TestBpInspectPickedWithoutThreadSends(t *testing.T) {
	a := New()
	a.current = ""
	raw, _ := json.Marshal(map[string]any{
		"items": []map[string]any{{"kind": "element", "tag": "button", "message": "make it blue"}},
	})
	a.bpInspectPicked(&bpTab{url: "https://example.com", title: "Example"}, raw)
	// No server in a unit test: cmpSubmit answers "not connected", which
	// proves the request got past bpInspectPicked to the composer's send.
	found := false
	for _, it := range a.toasts {
		if strings.Contains(it.title, "Not connected") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the pick never reached cmpSubmit with no thread open; toasts=%d", len(a.toasts))
	}
}
