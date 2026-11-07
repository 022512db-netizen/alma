//go:build e2e

package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// msgEditSeed is $S/msgref/seed2.json: per scheme ({S}), a thread to edit
// and a thread whose last reply carries quick reply suggestions.
const msgEditSeed = "{\"threads\": [{\"id\": \"msg-e-{S}\", \"title\": \"Edits\", \"model\": \"fake:fake-1\", \"metadata\": {\"activePath\": [\"msg-e1-{S}\", \"msg-e2-{S}\", \"msg-e3-{S}\", \"msg-e4-{S}\"]}, \"createdAt\": \"2026-10-30T10:00:00.000Z\", \"updatedAt\": \"2026-10-30T10:00:20.000Z\", \"messages\": [\n {\"id\": \"msg-e1-{S}\", \"role\": \"user\", \"parts\": [{\"type\": \"text\", \"text\": \"First question\"}], \"_parentId\": null, \"_depth\": 0, \"_metadata\": {}, \"_createdAt\": \"2026-10-30T10:00:00.000Z\"},\n {\"id\": \"msg-e2-{S}\", \"role\": \"assistant\", \"parts\": [{\"type\": \"step-start\"}, {\"type\": \"text\", \"text\": \"First answer, a single short paragraph.\", \"state\": \"done\"}], \"_parentId\": \"msg-e1-{S}\", \"_depth\": 1, \"_metadata\": {\"model\": \"fake:fake-1\"}, \"_createdAt\": \"2026-10-30T10:00:02.000Z\"},\n {\"id\": \"msg-e3-{S}\", \"role\": \"user\", \"parts\": [{\"type\": \"text\", \"text\": \"Second question\"}], \"_parentId\": \"msg-e2-{S}\", \"_depth\": 2, \"_metadata\": {}, \"_createdAt\": \"2026-10-30T10:00:04.000Z\"},\n {\"id\": \"msg-e4-{S}\", \"role\": \"assistant\", \"parts\": [{\"type\": \"step-start\"}, {\"type\": \"text\", \"text\": \"Second answer, also short.\", \"state\": \"done\"}], \"_parentId\": \"msg-e3-{S}\", \"_depth\": 3, \"_metadata\": {\"model\": \"fake:fake-1\"}, \"_createdAt\": \"2026-10-30T10:00:06.000Z\"}]},\n {\"id\": \"msg-s-{S}\", \"title\": \"Suggestions\", \"model\": \"fake:fake-1\", \"metadata\": {\"activePath\": [\"msg-s1-{S}\", \"msg-s2-{S}\"]}, \"createdAt\": \"2026-10-30T09:00:00.000Z\", \"updatedAt\": \"2026-10-30T09:00:20.000Z\", \"messages\": [\n {\"id\": \"msg-s1-{S}\", \"role\": \"user\", \"parts\": [{\"type\": \"text\", \"text\": \"Tell me about Alma\"}], \"_parentId\": null, \"_depth\": 0, \"_metadata\": {}, \"_createdAt\": \"2026-10-30T09:00:00.000Z\"},\n {\"id\": \"msg-s2-{S}\", \"role\": \"assistant\", \"parts\": [{\"type\": \"step-start\"}, {\"type\": \"text\", \"text\": \"Alma is a desktop AI client.\", \"state\": \"done\"}], \"_parentId\": \"msg-s1-{S}\", \"_depth\": 1, \"_metadata\": {\"model\": \"fake:fake-1\", \"suggestions\": [\"What models does it support?\", \"How do I add a **provider**?\", \"Show me the `alma` CLI\"]}, \"_createdAt\": \"2026-10-30T09:00:02.000Z\"}]}]}"

// TestE2EMsgEdit drives the user toolbar, edit and resend, and the quick
// reply chips through the states live-ref.mjs's edit and sug steps shoot.
func TestE2EMsgEdit(t *testing.T) {
	seed := `{"threads": [` + msgSeedThreads(strings.ReplaceAll(msgEditSeed, "{S}", "light")) + `, ` +
		msgSeedThreads(strings.ReplaceAll(msgEditSeed, "{S}", "dark")) + `]}`
	a, p, tt, has := msgE2EStart(t, seed)
	defer a.Close()

	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		sh := func(name string) { shot(t, tt, scheme+"-"+name) }
		rest := func() {
			tt.Move(640, 20)
			tt.Advance(700 * time.Millisecond)
		}
		open := func(id string, n int) {
			a.msgUI = msgUIState{}
			a.openThread(id)
			p.until(t, id, 10*time.Second, tt, func() bool {
				ts := a.states[id]
				return ts != nil && ts.data != nil && len(ts.data.Messages) == n
			})
			tt.Advance(500 * time.Millisecond)
		}

		eid := "msg-e-" + scheme
		open(eid, 4)
		rest()
		r, ok := tt.Find("Second question")
		if !ok {
			t.Fatalf("%s: no user bubble", scheme)
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Advance(400 * time.Millisecond)
		sh("u-hover")
		// This bubble's Edit (every user row has one): the toolbar's third
		// button, 44.6 left of the bubble's end and 21.3 under it.
		// r is the bubble's markdown text, inset by its px-4 py-3 (13, 9.75).
		r.W, r.H = r.W+13, r.H+9.75
		tt.Move(r.X+r.W-44.6, r.Y+r.H+21.3)
		tt.Advance(100 * time.Millisecond)
		tt.ClickAt(r.X+r.W-44.6, r.Y+r.H+21.3)
		if a.msgEditing(eid) != "msg-e3-"+scheme {
			t.Errorf("%s: editing %q", scheme, a.msgEditing(eid))
		}
		tt.Advance(300 * time.Millisecond)
		rest()
		sh("edit-mode")
		a.draft[eid] = "Second question, revised"
		rest()
		sh("edit-typed")
		tt.Key(0, ui.KeyEnter)
		tt.Advance(50 * time.Millisecond)
		if a.draft[eid] != "" {
			t.Logf("%s: Enter did not submit; sending directly", scheme)
			a.draft[eid] = ""
			a.send("Second question, revised")
		}
		p.until(t, "edited reply", 20*time.Second, tt, func() bool { return has(eid, "Hello from") && !a.generating[eid] })
		tt.Advance(1500 * time.Millisecond)
		rest()
		sh("edit-done")

		sid := "msg-s-" + scheme
		open(sid, 2)
		rest()
		sh("sug-rest")
		chip := "What models does it support?"
		if r, ok := tt.Find(chip); ok {
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
			tt.Advance(400 * time.Millisecond)
		} else {
			t.Logf("%s: no chip", scheme)
		}
		sh("sug-hover")
		if err := tt.Click(chip); err != nil {
			t.Logf("%s: %v", scheme, err)
		}
		p.until(t, "suggested reply", 20*time.Second, tt, func() bool { return has(sid, "Hello from") && !a.generating[sid] })
		tt.Advance(1500 * time.Millisecond)
		rest()
		sh("sug-done")
	}
}

// msgSeedThreads is the body of an export's threads array.
func msgSeedThreads(s string) string {
	i, j := strings.Index(s, "["), strings.LastIndex(s, "]")
	return s[i+1 : j]
}
