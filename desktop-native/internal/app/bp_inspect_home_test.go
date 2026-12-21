package app

import (
	"encoding/json"
	"strings"
	"testing"
)

// A pick reported while no thread is open waits in the home composer and
// goes with its send (cmpSubmit(""), which creates the thread), instead of
// being dropped.
func TestBpInspectPickedWithoutThreadSends(t *testing.T) {
	a := New()
	a.current = ""
	raw, _ := json.Marshal(map[string]any{
		"items": []map[string]any{{"kind": "element", "tag": "button", "message": "make it blue"}},
	})
	a.bpInspectPicked(&bpTab{url: "https://example.com", title: "Example"}, raw)
	if n := len(a.cmp.picks[""]); n != 1 {
		t.Fatalf("staged picks = %d, want 1", n)
	}
	a.cmpSubmit("", "")
	// No server in a unit test: cmpSubmit answers "not connected", which
	// proves the staged pick got the composer's send going.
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

// The poll answers with the queue as JSON, and the picker queues each
// report already JSON-encoded (report(JSON.stringify(p))): every entry is
// a string, unwrapped to the report it carries. A batch read as objects
// dropped every Send, and nothing reached the chat.
func TestBpInspectBatchUnwrapsStringReports(t *testing.T) {
	rep, _ := json.Marshal(map[string]any{
		"items": []map[string]any{{"kind": "element", "tag": "button", "message": "make it blue"}},
	})
	poll, _ := json.Marshal([]any{string(rep), map[string]any{"cancelled": true}})
	batch := bpInspectBatch(string(poll))
	if len(batch) != 2 {
		t.Fatalf("batch = %d entries, want 2: %s", len(batch), poll)
	}
	var got struct {
		Items []bpPickEl `json:"items"`
	}
	if err := json.Unmarshal(batch[0], &got); err != nil || len(got.Items) != 1 || got.Items[0].Message != "make it blue" {
		t.Fatalf("string report not unwrapped: %s (%v)", batch[0], err)
	}
	if string(batch[1]) != `{"cancelled":true}` {
		t.Fatalf("object entry changed: %s", batch[1])
	}

	a := New()
	a.current = ""
	for _, raw := range bpInspectBatch(`[` + strconvQuote(string(rep)) + `]`) {
		a.bpInspectPicked(&bpTab{url: "https://example.com", title: "Example"}, raw)
	}
	a.cmpSubmit("", "")
	found := false
	for _, it := range a.toasts {
		if strings.Contains(it.title, "Not connected") {
			found = true
		}
	}
	if !found {
		t.Fatal("a Send polled from the page never reached cmpSubmit")
	}
}

func strconvQuote(s string) string { b, _ := json.Marshal(s); return string(b) }
