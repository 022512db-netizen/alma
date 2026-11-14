//go:build contract

package contract

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B87a: a narrative summary asks the tool model with the day's description
// and stores its trimmed answer and the model string; a failed generation
// keeps the model and leaves the summary null.
func TestActivityRecorderNarrativeB87a(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	mcToolModel(t, c, model)
	const marker = "short narrative summaries of the user's computing activity"
	day := "2003-02-11"
	llm.On(mcBodyHas(marker, "Date: "+day), mockllm.Reply{Text: "  Nothing happened that day.  "})

	d := c.post("/api/activity-recorder/summary/daily/"+day+"?narrative=true", map[string]any{}).Want(200).Obj()
	assertShape(t, "narrative daily", d, obj{
		"id": "daily:" + day, "kind": "daily", "dateKey": day, "summary": "Nothing happened that day.", "model": model, "isPartial": false,
	})
	var asked string
	for _, q := range llm.RequestsOf(mockllm.KindChat) {
		if mcBodyHas(marker, "Date: "+day)(&q) {
			asked = string(q.Body)
		}
	}
	if !strings.Contains(asked, `Active time: 0 minutes across 0 sessions`) || !strings.Contains(asked, `Top apps: (none)`) {
		t.Fatalf("narrative prompt %s", asked)
	}
	if g := c.get("/api/activity-recorder/summary/daily/" + day).Want(200).Obj(); g["summary"] != "Nothing happened that day." {
		t.Fatalf("stored %v", g)
	}

	// The weekly prompt is the week's description.
	llm.On(mcBodyHas(marker, "Week 2003-W06"), mockllm.Reply{Text: "A quiet week."})
	w := c.post("/api/activity-recorder/summary/weekly/"+day+"?narrative=true", map[string]any{}).Want(200).Obj()
	assertShape(t, "narrative weekly", w, obj{
		"id": "weekly:2003-W06", "kind": "weekly", "dateKey": "2003-W06", "summary": "A quiet week.", "model": model, "isPartial": false,
	})

	// A provider error: the model is kept, the summary is null.
	bad := "2003-02-12"
	llm.On(mcBodyHas(marker, "Date: "+bad), mockllm.Reply{Status: 400, ErrorMessage: "boom"})
	e := c.post("/api/activity-recorder/summary/daily/"+bad+"?narrative=true", map[string]any{}).Want(200).Obj()
	assertShape(t, "failed narrative", e, obj{"summary": "null", "model": model, "dateKey": bad})
}
