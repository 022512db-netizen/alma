package turnprep

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/contextimages"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestG184ComposeHistoryExclusions: the history Go converts carries an
// image the user took out of the context as the tool's words and a note,
// as convertTurnHistory's withoutExcludedContextImages does; the turn's
// own messages are left as they were.
func TestG184ComposeHistoryExclusions(t *testing.T) {
	env := map[string]string{"ALMA_GO_BRIDGE_SECRET": "s", "ALMA_GO_TURN_HISTORY_IN_RUNNER": "1",
		"ALMA_GO_TURN_PROVIDER_OPTIONS_IN_RUNNER": "1", "ALMA_GO_TURN_CONTEXTS": "1", "ALMA_GO_TURN_PROMPT_CACHE": "1"}
	read := historyPart("tool-Read")
	read.Set("state", "output-available")
	out := jsonx.NewObject()
	out.Set("content", "Image: a.png")
	out.Set("image_base64", "iVBORw0KGgoAAAANSUhEUg")
	read.Set("output", out)
	msgs := []any{historyMsg(historyPart("text"), read)}
	q := &Request{Native: &NativeInputs{Getenv: func(k string) string { return env[k] }}, Tail: &nodebridge.TurnSystemTail{},
		Messages: msgs, Tools: []string{"Read"}, GalleryDir: "/d/gallery_cache"}
	vision := false
	compose := func() string {
		c := newComposed("tools", "providerOptionsInGo", "turnContexts", "promptCacheInGo", "turnVisionInput")
		c.P.PromptCacheInGo, c.P.TurnVisionInput = true, &vision
		composeHistory(q, c)
		if !c.Owned["historyInGo"] {
			t.Fatalf("not composed: %q", c.Not["historyInGo"])
		}
		return string(c.P.HistoryInGo)
	}
	if w := compose(); !strings.Contains(w, `"image_base64":"iVBORw0KGgoAAAANSUhEUg"`) {
		t.Fatalf("nothing excluded: %s", w)
	}
	q.ImageExclusions = map[string]bool{"h:25dbf046ba2cd1b5": true}
	w := compose()
	if strings.Contains(w, "image_base64") || !strings.Contains(w, `"output":"Image: a.png\n`+contextimages.RemovedNote+`"`) {
		t.Fatalf("excluded: %s", w)
	}
	if _, ok := read.Val("output").(*jsonx.Object); !ok {
		t.Fatal("the turn's messages changed")
	}
}
