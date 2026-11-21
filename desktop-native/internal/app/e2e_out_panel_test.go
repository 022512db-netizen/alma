//go:build e2e

package app

// The Outputs and Subtasks panel beside a herdr chat: the files the
// conversation wrote, newest first, a preview of the one picked, attaching
// it to the composer; and the subagents it started.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func outPanelFixture(fx *hdcFixture) {
	now := time.Now().UTC()
	ts := func(min int) string { return now.Add(time.Duration(min-30) * time.Minute).Format(time.RFC3339) }
	write := func(id, path, content string, min int) map[string]any {
		return map[string]any{"id": id, "kind": "tool", "time": ts(min), "tool": map[string]any{
			"id": id, "name": "Write", "summary": path, "done": true, "result": "ok",
			"input": map[string]any{"file_path": path, "content": content}}}
	}
	agent := func(id, desc, kind string, min int, done bool) map[string]any {
		return map[string]any{"id": id, "kind": "tool", "time": ts(min), "tool": map[string]any{
			"id": id, "name": "Agent", "summary": desc, "done": done,
			"input": map[string]any{"description": desc, "subagent_type": kind, "prompt": "…"}}}
	}
	items := []any{
		map[string]any{"id": "u1", "kind": "user", "text": "Research the launch and write it up.", "time": ts(0)},
		agent("g1", "Survey competitor pricing", "general-purpose", 1, true),
		agent("g2", "Collect launch metrics", "Explore", 2, false),
		write("w1", "/Users/me/alma/docs/launch-notes.md", "# Launch notes\n\n- Pricing: three tiers\n- Metrics: weekly actives up 18%\n- Risks: onboarding drop-off\n", 3),
		// A reply links a file a command made, one written above under
		// another name, and one in a Markdown link.
		map[string]any{"id": "a0", "kind": "assistant", "time": ts(4), "text": "Packed it into `/Users/me/alma/docs/dist/app-1.0.zip`; the copy is in [the listing](docs/store/listing.md), next to `docs/launch-notes.md`.\n\n```\ndocs/ignored.md\n```"},
		write("w2", "/Users/me/alma/docs/report/index.html", "<!doctype html>\n<title>Launch report</title>\n<h1>Launch report</h1>\n", 5),
		map[string]any{"id": "t3", "kind": "tool", "time": ts(8), "tool": map[string]any{
			"id": "t3", "name": "Edit", "summary": "launch-notes.md", "done": true, "result": "ok",
			"input": map[string]any{"file_path": "/Users/me/alma/docs/launch-notes.md", "old_string": "- Risks: onboarding drop-off", "new_string": "- Risks: onboarding drop-off\n- Next: a follow-up survey"}}},
		map[string]any{"id": "a1", "kind": "assistant", "text": "Wrote the notes and a one-page report.", "time": ts(9)},
	}
	var chat map[string]any
	json.Unmarshal(fx.Chats["p2"], &chat)
	chat["page"] = map[string]any{"start": 0, "end": len(items), "items": items}
	fx.Chats["p2"], _ = json.Marshal(chat)
}

func TestE2EOutPanel(t *testing.T) {
	for _, dark := range []bool{false, true} {
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		t.Run(scheme, func(t *testing.T) {
			old, oldOpen, oldIcon := hdcIsFile, edOpenAt, outIconPNG
			outIconPNG = func(string, bool, float64) []byte { return nil } // the badges, as off macOS
			if os.Getenv("ALMA_E2E_REAL_ICONS") != "" {
				// For a look at the system's icons: the fixture's files are
				// not on disk, so each kind's.
				outIconPNG = func(k string, byType bool, px float64) []byte {
					if !byType {
						k = strings.TrimPrefix(filepath.Ext(k), ".")
					}
					return nsIconPNG(k, true, px)
				}
			}
			hdcIsFile = func(p string) bool { return strings.HasPrefix(p, "/Users/me/alma/docs/") }
			var opened []string
			edOpenAt = func(id, path string, line, col int) error {
				opened = append(opened, path)
				return nil
			}
			hdcE2EFixture = outPanelFixture
			t.Cleanup(func() { hdcIsFile, edOpenAt, hdcE2EFixture, outIconPNG = old, oldOpen, nil, oldIcon })
			e := hdcE2ESetup(t, dark)
			tt := e.tt
			artPrefSet(hdcOutPref, true)
			e.cur = "p2"
			tt.Frame()
			e.until(t, "outputs panel", func() bool { return tt.HasText("Outputs 4") && tt.HasText("index.html") })
			// Newest first: the Edit moved launch-notes.md up; it is the preview.
			for _, s := range []string{"launch-notes.md", "docs/report", "Today", "Attach", "MD", "HTML", "+6", "app-1.0.zip", "ZIP", "listing.md", "docs/store"} {
				if (s == "MD" || s == "HTML" || s == "ZIP") && os.Getenv("ALMA_E2E_REAL_ICONS") != "" {
					continue // the system's icons stand in for the badges
				}
				if !tt.HasText(s) {
					t.Errorf("no %q in the panel: %s", s, strings.Join(tt.Texts(), " | "))
				}
			}
			// The panel is the right column: the chat's own text (the code
			// block, the reply's links) is to its left.
			px := e.find(t, "Today").X - 40
			var inPanel []string
			for _, s := range []string{"ignored.md", "launch-notes.md"} {
				for _, r := range tt.FindAll(s) {
					if r.X >= px {
						inPanel = append(inPanel, s)
					}
				}
			}
			if slices.Contains(inPanel, "ignored.md") || len(inPanel) > 3 {
				t.Errorf("a path in a code block, or a file twice under two names: %s", strings.Join(tt.Texts(), " | "))
			}
			e.idle(600 * time.Millisecond)
			shot(t, tt, "out-files-"+scheme)
			// Picking the other file previews it.
			// The chat's own Changed files card lists it too: the panel's row is the last.
			all := tt.FindAll("index.html")
			if len(all) == 0 {
				t.Fatal("no index.html")
			}
			r := all[len(all)-1]
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			e.idle(300 * time.Millisecond)
			if !tt.HasText("<title>Launch report</title>") {
				t.Errorf("the preview did not follow the pick: %s", strings.Join(tt.Texts(), " | "))
			}
			r = e.find(t, "Attach")

			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			e.idle(300 * time.Millisecond)
			hs := e.a.hdcSt()
			if d := hs.draft(hs.key); d.text != "@docs/report/index.html " {
				t.Errorf("draft %q focus %v; want the file attached", d.text, d.focus)
			}
			r = e.find(t, "Open in editor")
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			e.idle(200 * time.Millisecond)
			if len(opened) != 1 || opened[0] != "/Users/me/alma/docs/report/index.html" {
				t.Errorf("opened %v", opened)
			}
			shot(t, tt, "out-picked-"+scheme)
			r = e.find(t, "Subtasks 2")
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			e.idle(300 * time.Millisecond)
			for _, s := range []string{"Survey competitor pricing", "Collect launch metrics", "Explore", "general-purpose"} {
				if !tt.HasText(s) {
					t.Errorf("no %q in subtasks: %s", s, strings.Join(tt.Texts(), " | "))
				}
			}
			shot(t, tt, "out-subtasks-"+scheme)
		})
	}
}

// The panel slides in and out: part way through, its contents sit right of
// where they settle; settled closed, it is gone; settled open, back.
func TestE2EOutPanelSlides(t *testing.T) {
	old, oldIcon := hdcIsFile, outIconPNG
	outIconPNG = func(string, bool, float64) []byte { return nil }
	hdcIsFile = func(p string) bool { return strings.HasPrefix(p, "/Users/me/alma/docs/") }
	hdcE2EFixture = outPanelFixture
	t.Cleanup(func() { hdcIsFile, hdcE2EFixture, outIconPNG = old, nil, oldIcon })
	e := hdcE2ESetup(t, false)
	tt := e.tt
	artPrefSet(hdcOutPref, true)
	e.cur = "p2"
	tt.Frame()
	e.until(t, "outputs panel", func() bool { return tt.HasText("Outputs 4") })
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	x0 := e.find(t, "Outputs 4").X
	step := func(d time.Duration) {
		for end := d; end > 0; end -= 16 * time.Millisecond {
			tt.Advance(16 * time.Millisecond)
		}
		tt.Frame()
	}

	artPrefSet(hdcOutPref, false)
	tt.Frame()
	step(64 * time.Millisecond)
	if r := tt.FindAll("Outputs 4"); len(r) == 0 || r[0].X <= x0+4 {
		t.Fatalf("closing: not sliding (settled at %v, now %v)", x0, r)
	}
	step(400 * time.Millisecond)
	if tt.HasText("Outputs 4") {
		t.Fatal("closed: the panel is still there")
	}

	artPrefSet(hdcOutPref, true)
	tt.Frame()
	step(64 * time.Millisecond)
	if r := tt.FindAll("Outputs 4"); len(r) == 0 || r[0].X <= x0+4 {
		t.Fatalf("opening: not sliding (settles at %v, now %v)", x0, r)
	}
	step(400 * time.Millisecond)
	if r := e.find(t, "Outputs 4"); r.X != x0 {
		t.Fatalf("opened: at %v, not %v", r.X, x0)
	}
}
