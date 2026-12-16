package turnprep

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestG270ComposeMCPBinary: a replayed MCP result with an image no longer
// keeps the history Node's: the wire names the tool and carries the
// offload's inputs for any model (getMCPToolSet's toModelOutput sends the
// image whatever the model sees; the strip after it is Go's).
func TestG270ComposeMCPBinary(t *testing.T) {
	t.Setenv("ALMA_NODE_HISTORY_MCP_BINARY", "")
	const name = "srv__shot"
	mcp := map[string]nodebridge.TurnTool{name: {Name: name, MCP: &nodebridge.TurnMCPTool{Server: "srv", Tool: "shot"}}}
	img, err := jsonx.Parse([]byte(`{"content":[{"type":"text","text":"ok"},{"type":"image","data":"AA==","mimeType":"image/png"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	p := historyPart("tool-" + name)
	p.Set("output", img)
	env := map[string]string{"ALMA_GO_BRIDGE_SECRET": "s", "ALMA_GO_TURN_HISTORY_IN_RUNNER": "1",
		"ALMA_GO_TURN_PROVIDER_OPTIONS_IN_RUNNER": "1", "ALMA_GO_TURN_CONTEXTS": "1", "ALMA_GO_TURN_PROMPT_CACHE": "1",
		"ALMA_GO_TURN_HISTORY_IMAGES": "1"}
	at := 16
	q := &Request{Native: &NativeInputs{Getenv: func(k string) string { return env[k] }}, Tail: &nodebridge.TurnSystemTail{},
		Messages: []any{historyMsg(p)}, Tools: []string{name}, MCPDefs: mcp, GalleryDir: "/d/gallery_cache",
		ImageOffloadAt: &at, AttachmentsDir: "/d/attachments"}
	var vision *bool
	run := func() *Composed {
		c := newComposed("tools", "providerOptionsInGo", "turnContexts", "promptCacheInGo", "turnVisionInput")
		c.P.PromptCacheInGo, c.P.TurnVisionInput = true, vision
		composeHistory(q, c)
		return c
	}
	yes, no := true, false
	for _, v := range []*bool{&no, nil, &yes} {
		vision = v
		c := run()
		got := string(c.P.HistoryInGo)
		if !c.Owned["historyInGo"] || !strings.Contains(got, `"mcpTools":["`+name+`"]`) ||
			!strings.Contains(got, `"imageOffloadAt":16,"attachmentsDir":"/d/attachments"`) {
			t.Fatalf("vision %v: %q %s", v, c.Not["historyInGo"], got)
		}
	}

	// No offload inputs: Node converts.
	vision = &no
	q.ImageOffloadAt = nil
	if c := run(); c.Owned["historyInGo"] || !strings.Contains(c.Not["historyInGo"], "offload's inputs") {
		t.Fatalf("no inputs: %q", c.Not["historyInGo"])
	}
	q.ImageOffloadAt = &at

	// Go's image steps off: the wire has no offload inputs (the runner
	// hands an image back to Node).
	env["ALMA_GO_TURN_HISTORY_IMAGES"] = ""
	if c := run(); !c.Owned["historyInGo"] || strings.Contains(string(c.P.HistoryInGo), "imageOffloadAt") {
		t.Fatalf("images off: %q %s", c.Not["historyInGo"], c.P.HistoryInGo)
	}
	env["ALMA_GO_TURN_HISTORY_IMAGES"] = "1"

	// The kill switch: Node converts.
	t.Setenv("ALMA_NODE_HISTORY_MCP_BINARY", "1")
	if c := run(); c.Owned["historyInGo"] || !strings.Contains(c.Not["historyInGo"], "image, audio or blob") {
		t.Fatalf("kill switch: %q", c.Not["historyInGo"])
	}
	t.Setenv("ALMA_NODE_HISTORY_MCP_BINARY", "")

	// Unselected historical MCP tool (e.g. Lead turn or disconnected server,
	// MCPDefs=nil) whose later call carries an image: still named in mcpTools
	// with offload inputs so base64 never serializes as raw JSON.
	txt, err := jsonx.Parse([]byte(`{"content":[{"type":"text","text":"ready"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	pText := historyPart("tool-" + name)
	pText.Set("output", txt)
	q.Messages = []any{historyMsg(pText), historyMsg(p)}
	q.Tools = []string{"Bash"}
	q.MCPDefs = nil
	vision = &yes
	if c := run(); !c.Owned["historyInGo"] || !strings.Contains(string(c.P.HistoryInGo), `"mcpTools":["`+name+`"]`) ||
		!strings.Contains(string(c.P.HistoryInGo), `"imageOffloadAt":16,"attachmentsDir":"/d/attachments"`) {
		t.Fatalf("unselected binary MCP: %q %s", c.Not["historyInGo"], c.P.HistoryInGo)
	}
	t.Setenv("ALMA_NODE_HISTORY_MCP_BINARY", "1")
	if c := run(); c.Owned["historyInGo"] || !strings.Contains(c.Not["historyInGo"], "image, audio or blob") {
		t.Fatalf("unselected binary MCP kill switch: %q", c.Not["historyInGo"])
	}
}
