package turnprep

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G370: an aihubmix summary model is Go's once the catalog lookup is given:
// goSubagentModelFlags(type, modelId, false) adds aihubmixResponses only.
func TestG370AihubmixSummary(t *testing.T) {
	row := parseObj(t, `{"id":"h","name":"H","type":"aihubmix","baseURL":null,"customHeaders":null}`)
	if _, why := PresendSummary("h", "gpt-5-codex", row, nil); why != "aihubmix summary model (the Responses lookup is Node's)" {
		t.Errorf("no lookup: %q", why)
	}
	look := func(id string) bool { return id == "gpt-5-codex" }
	o, why := PresendSummary("h", "gpt-5-codex", row, look)
	if s := jsonx.MarshalString(o); why != "" || !strings.HasSuffix(s, `,"aihubmixResponses":true}`) || strings.Contains(s, "NoOutput128k") {
		t.Errorf("responses: %s %q", s, why)
	}
	o, why = PresendSummary("h", "gpt-4o-mini", row, look)
	if s := jsonx.MarshalString(o); why != "" || strings.Contains(s, "aihubmix") && strings.Contains(s, "Responses") {
		t.Errorf("chat: %s %q", s, why)
	}
	other := parseObj(t, `{"id":"o","name":"O","type":"openai"}`)
	if o, _ := PresendSummary("o", "gpt-5-codex", other, look); strings.Contains(jsonx.MarshalString(o), "aihubmixResponses") {
		t.Error("openai row flagged")
	}
}
