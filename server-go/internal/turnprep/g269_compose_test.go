package turnprep

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestG269ComposeShots: a replayed BrowserScreenshot / ChromeRelayScreenshot
// result no longer keeps the history Node's: the wire names the tools
// (shotTools) and carries the offload's inputs for any model, since a
// relay screenshot is an image whatever the model sees.
func TestG269ComposeShots(t *testing.T) {
	t.Setenv("ALMA_NODE_HISTORY_SHOTS", "")
	env := map[string]string{"ALMA_GO_BRIDGE_SECRET": "s", "ALMA_GO_TURN_HISTORY_IN_RUNNER": "1",
		"ALMA_GO_TURN_PROVIDER_OPTIONS_IN_RUNNER": "1", "ALMA_GO_TURN_CONTEXTS": "1", "ALMA_GO_TURN_PROMPT_CACHE": "1",
		"ALMA_GO_TURN_HISTORY_IMAGES": "1"}
	msgs := []any{historyMsg(historyPart("tool-ChromeRelayScreenshot"), historyPart("tool-Read"), historyPart("tool-BrowserScreenshot"), historyPart("tool-ChromeRelayScreenshot"))}
	at := 16
	q := &Request{Native: &NativeInputs{Getenv: func(k string) string { return env[k] }}, Tail: &nodebridge.TurnSystemTail{},
		Messages: msgs, Tools: []string{"Read", "BrowserScreenshot", "ChromeRelayScreenshot"}, GalleryDir: "/d/gallery_cache",
		ImageOffloadAt: &at, AttachmentsDir: "/d/attachments"}
	vision := false
	run := func() *Composed {
		c := newComposed("tools", "providerOptionsInGo", "turnContexts", "promptCacheInGo", "turnVisionInput")
		c.P.PromptCacheInGo, c.P.TurnVisionInput = true, &vision
		composeHistory(q, c)
		return c
	}
	for _, v := range []bool{false, true} {
		vision = v
		c := run()
		got := string(c.P.HistoryInGo)
		if !c.Owned["historyInGo"] || !strings.Contains(got, `"readTools":["Read"],"shotTools":["ChromeRelayScreenshot","BrowserScreenshot"]`) ||
			!strings.Contains(got, `"imageOffloadAt":16,"attachmentsDir":"/d/attachments"`) {
			t.Fatalf("vision %t: %q %s", v, c.Not["historyInGo"], got)
		}
	}
	notComposed := func(name, why string) {
		t.Helper()
		if c := run(); c.Owned["historyInGo"] || !strings.Contains(c.Not["historyInGo"], why) {
			t.Fatalf("%s: %q", name, c.Not["historyInGo"])
		}
	}
	vision = false
	q.ImageOffloadAt = nil
	notComposed("no offload inputs", "offload")
	q.ImageOffloadAt = &at
	env["ALMA_GO_TURN_HISTORY_IMAGES"] = ""
	notComposed("Go's image steps off", "screenshot")
	env["ALMA_GO_TURN_HISTORY_IMAGES"] = "1"
	t.Setenv("ALMA_NODE_HISTORY_SHOTS", "1")
	notComposed("kill switch", "toModelOutput is Node's")
	t.Setenv("ALMA_NODE_HISTORY_SHOTS", "")
	// An MCP tool holding the name is not the built-in.
	q.MCPDefs = map[string]nodebridge.TurnTool{"BrowserScreenshot": {Name: "BrowserScreenshot", MCP: &nodebridge.TurnMCPTool{Server: "s", Tool: "t"}}}
	notComposed("an MCP namesake", "toModelOutput is Node's")
	q.MCPDefs = nil
	// Not selected this turn (e.g. Lead turn / __auto__ omission): replayed
	// Read and screenshot built-ins still name their converters and carry the
	// offload inputs so rehydrated image_base64 never leaks as raw JSON text.
	q.Tools = []string{"Bash"}
	for _, v := range []bool{false, true} {
		vision = v
		c := run()
		got := string(c.P.HistoryInGo)
		if !c.Owned["historyInGo"] || !strings.Contains(got, `"readTools":["Read"],"shotTools":["ChromeRelayScreenshot","BrowserScreenshot"]`) ||
			!strings.Contains(got, `"imageOffloadAt":16,"attachmentsDir":"/d/attachments"`) {
			t.Fatalf("unselected vision=%t: %q %s", v, c.Not["historyInGo"], got)
		}
	}
	// Lead turn with only historical Read (no screenshots): vision=true carries
	// offload inputs; vision=false converts Read to text notice without offload.
	q.Messages = []any{historyMsg(historyPart("tool-Read"))}
	vision = true
	if c := run(); !c.Owned["historyInGo"] || !strings.Contains(string(c.P.HistoryInGo), `"readTools":["Read"]`) ||
		!strings.Contains(string(c.P.HistoryInGo), `"imageOffloadAt":16`) {
		t.Fatalf("unselected Read vision=true: %q %s", c.Not["historyInGo"], c.P.HistoryInGo)
	}
	vision = false
	if c := run(); !c.Owned["historyInGo"] || !strings.Contains(string(c.P.HistoryInGo), `"readTools":["Read"]`) ||
		strings.Contains(string(c.P.HistoryInGo), `"imageOffloadAt"`) {
		t.Fatalf("unselected Read vision=false: %q %s", c.Not["historyInGo"], c.P.HistoryInGo)
	}
	// Legacy Screenshot built-in (retired from active catalog, present in old threads).
	q.Messages = []any{historyMsg(historyPart("tool-Screenshot"))}
	vision = true
	if c := run(); !c.Owned["historyInGo"] || !strings.Contains(string(c.P.HistoryInGo), `"shotTools":["Screenshot"]`) ||
		!strings.Contains(string(c.P.HistoryInGo), `"imageOffloadAt":16`) {
		t.Fatalf("unselected Screenshot: %q %s", c.Not["historyInGo"], c.P.HistoryInGo)
	}
}
