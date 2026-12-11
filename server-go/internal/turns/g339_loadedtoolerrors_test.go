package turns

import (
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
)

// G339 (activeToolSet.test.ts withoutLoadedToolErrors, Discord: tangcuyu).
func TestG339LoadedToolErrors(t *testing.T) {
	catalog := map[string]*ai.Tool{"Edit": {}, "Read": {}, "ToolSearch": {}}
	unavailable := func(name string) *string {
		s := "Model tried to call unavailable tool '" + name + "'. Available tools: Bash, Read, ToolSearch."
		return &s
	}
	enoent := "ENOENT"
	parts := []ai.UIMessagePart{
		{Type: "text", Text: "writing it"},
		{Type: "tool-Edit", ToolCallID: "a", State: "output-error", ErrorText: unavailable("Edit")},
		{Type: "tool-Edit", ToolCallID: "b", State: "output-available", Output: "ok"},
		{Type: "tool-Frobnicate", ToolCallID: "c", State: "output-error", ErrorText: unavailable("Frobnicate")},
		{Type: "tool-Read", ToolCallID: "d", State: "output-error", ErrorText: &enoent},
		{Type: "dynamic-tool", ToolName: "Read", ToolCallID: "e", State: "output-error", ErrorText: unavailable("Read")},
		{Type: "tool-Read", ToolCallID: "f", State: "output-error", ErrorText: unavailable("Edit")},
	}
	ids := func(ps []ai.UIMessagePart) string {
		var out []string
		for _, p := range ps {
			out = append(out, p.Type+":"+p.ToolCallID)
		}
		return strings.Join(out, ",")
	}
	got := withoutLoadedToolErrors(ai.UIMessage{ID: "m", Parts: parts}, catalog)
	if s := ids(got.Parts); s != "text:,tool-Edit:b,tool-Frobnicate:c,tool-Read:d,tool-Read:f" {
		t.Fatal(s)
	}
	if ids(parts) != "text:,tool-Edit:a,tool-Edit:b,tool-Frobnicate:c,tool-Read:d,dynamic-tool:e,tool-Read:f" {
		t.Fatal("source parts changed")
	}
	// Nothing dropped without a catalog; a message with none keeps its parts.
	one := ai.UIMessage{ID: "m", Parts: parts[1:2]}
	if got := withoutLoadedToolErrors(one, nil); len(got.Parts) != 1 || &got.Parts[0] != &parts[1] {
		t.Fatal("no catalog dropped a card")
	}
	if got := withoutLoadedToolErrors(ai.UIMessage{ID: "m", Parts: parts[1:2]}, catalog); got.Parts == nil || len(got.Parts) != 0 {
		t.Fatalf("all dropped: %#v", got.Parts)
	}

	// Over the snapshots: each one filtered, errors passed on, a stop honoured.
	boom := errors.New("boom")
	src := func(yield func(ai.UIMessage, error) bool) {
		if !yield(ai.UIMessage{Parts: parts[:2]}, nil) {
			return
		}
		if !yield(ai.UIMessage{Parts: parts[:3]}, boom) {
			return
		}
		yield(ai.UIMessage{Parts: parts}, nil)
	}
	var seen []string
	for m, err := range hideLoadedToolErrors(src, catalog) {
		seen = append(seen, ids(m.Parts))
		if err != nil {
			seen = append(seen, err.Error())
			break
		}
	}
	if s := strings.Join(seen, "|"); s != "text:|text:,tool-Edit:b|boom" {
		t.Fatal(s)
	}
}
