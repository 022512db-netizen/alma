package turns

import (
	"encoding/json"
	"testing"
)

// A Node-less turn whose history Go would hand to Node is Node's from the
// start: Node has no turn to convert it on (Discord: 光明).
func TestHistoryNodeWhy(t *testing.T) {
	if why := HistoryNodeWhy(nil); why != "" {
		t.Errorf("no history: %q", why)
	}
	plain := `{"messages":[{"id":"u1","role":"user","parts":[{"type":"text","text":"hi"}]}],"readTools":[],"visionInput":true}`
	if why := HistoryNodeWhy(json.RawMessage(plain)); why != "" {
		t.Errorf("plain history: %q", why)
	}
	odd := `{"messages":[5],"readTools":[],"visionInput":true}`
	if why := HistoryNodeWhy(json.RawMessage(odd)); why == "" {
		t.Error("a history Go does not convert: no reason")
	}
	files := `{"messages":[{"id":"u1","role":"user","parts":[{"type":"text","text":"hi"}]}],"readTools":[],"visionInput":false,"files":true}`
	if why := HistoryNodeWhy(json.RawMessage(files)); why == "" {
		t.Error("files for a model that does not see: no reason")
	}
}
