//go:build e2e

package app

import (
	"strings"
	"testing"
	"time"
)

// srcE2ESeed is srcref/seed.json (the Electron reference's seed): a reply
// with WebSearch citations, WebFetch, Write and a dev-server Bash, and a
// user message with a reference chip and an attachment.
const srcE2ESeed = "{\"threads\": [{\"id\": \"src-a\", \"title\": \"Go release research\", \"model\": \"fake:fake-1\", \"metadata\": {\"activePath\": [\"src-a1\", \"src-a2\"]}, \"createdAt\": \"2026-10-30T10:00:00.000Z\", \"updatedAt\": \"2026-10-30T10:00:20.000Z\", \"messages\": [{\"id\": \"src-a1\", \"role\": \"user\", \"parts\": [{\"type\": \"text\", \"text\": \"Compare with @[Build fix](alma://thread/src-b) and look up what changed in Go 1.22\"}, {\"type\": \"file\", \"url\": \"data:text/plain;base64,aGVsbG8K\", \"mediaType\": \"text/plain\", \"filename\": \"notes.txt\"}], \"_parentId\": null, \"_depth\": 0, \"_metadata\": {}, \"_createdAt\": \"2026-10-30T10:00:00.000Z\"}, {\"id\": \"src-a2\", \"role\": \"assistant\", \"parts\": [{\"type\": \"step-start\"}, {\"type\": \"tool-WebSearch\", \"toolCallId\": \"call_s1\", \"state\": \"output-available\", \"input\": {\"query\": \"go 1.22 release notes\"}, \"output\": {\"query\": \"go 1.22 release notes\", \"results\": [{\"title\": \"Go 1.22 Release Notes\", \"url\": \"https://go.dev/doc/go1.22\", \"snippet\": \"Go 1.22 lets a for loop range over an integer, and each iteration now has its own loop variable.\"}, {\"title\": \"An Introduction To Generics\", \"url\": \"https://go.dev/blog/intro-generics\", \"snippet\": \"Generics, added in Go 1.18, let functions and types work with any of a set of types.\"}, {\"title\": \"Release History\", \"url\": \"https://go.dev/doc/devel/release\", \"snippet\": \"This page summarizes the changes between official stable releases of Go.\"}]}}, {\"type\": \"tool-WebFetch\", \"toolCallId\": \"call_s2\", \"state\": \"output-available\", \"input\": {\"url\": \"https://pkg.go.dev/iter\"}, \"output\": \"Package iter provides basic definitions related to iterators.\"}, {\"type\": \"tool-Write\", \"toolCallId\": \"call_s3\", \"state\": \"output-available\", \"input\": {\"file_path\": \"/tmp/src-demo/go-notes.md\", \"content\": \"# Go 1.22\\n\"}, \"output\": \"File written\"}, {\"type\": \"tool-Bash\", \"toolCallId\": \"call_s4\", \"state\": \"output-available\", \"input\": {\"command\": \"pnpm dev\", \"description\": \"Start the docs site\"}, \"output\": {\"stdout\": \"VITE v5.4.0  ready in 320 ms\\n\\n  Local:   http://localhost:5173/\\n\", \"stderr\": \"\", \"exitCode\": 0}}, {\"type\": \"text\", \"text\": \"Go 1.22 lets `for` range over integers [1]. Generics landed in Go 1.18 [2], and the release history covers both [1,3].\\n\\nThis builds on [Build fix](alma://thread/src-b). You can also [check the providers](alma://settings/providers) or [draft a follow-up](alma://compose?text=Summarize%20Go%201.23).\", \"state\": \"done\"}], \"_parentId\": \"src-a1\", \"_depth\": 1, \"_metadata\": {\"model\": \"fake:fake-1\"}, \"_createdAt\": \"2026-10-30T10:00:05.000Z\"}]}, {\"id\": \"src-b\", \"title\": \"Build fix\", \"model\": \"fake:fake-1\", \"metadata\": {\"activePath\": [\"src-b1\", \"src-b2\"]}, \"createdAt\": \"2026-10-29T10:00:00.000Z\", \"updatedAt\": \"2026-10-29T10:00:20.000Z\", \"messages\": [{\"id\": \"src-b1\", \"role\": \"user\", \"parts\": [{\"type\": \"text\", \"text\": \"Fix the build\"}], \"_parentId\": null, \"_depth\": 0, \"_metadata\": {}, \"_createdAt\": \"2026-10-29T10:00:00.000Z\"}, {\"id\": \"src-b2\", \"role\": \"assistant\", \"parts\": [{\"type\": \"text\", \"text\": \"The build passes now.\", \"state\": \"done\"}], \"_parentId\": \"src-b1\", \"_depth\": 1, \"_metadata\": {\"model\": \"fake:fake-1\"}, \"_createdAt\": \"2026-10-29T10:00:04.000Z\"}]}]}"

// TestE2ESrc shoots the sources, citations and references in both
// schemes: the reply at rest, a citation's popover and hover, the Used N
// sources list, the reference HoverCard, the Outputs & Sources popover and
// a row's menu, and the WebSearch tool result.
func TestE2ESrc(t *testing.T) {
	a, p, tt, _ := msgE2EStart(t, srcE2ESeed)
	defer a.Close()
	s := a.srcS()
	const id = "src-a"
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		sh := func(name string) { shot(t, tt, "src-"+scheme+"-"+name) }
		away := func() {
			tt.Move(640, 20)
			tt.Advance(600 * time.Millisecond)
		}
		center := func(prefix, suffix string) (float32, float32, bool) {
			for k, r := range s.rects {
				if strings.HasPrefix(k, prefix) && strings.HasSuffix(k, suffix) {
					return r.X + r.W/2, r.Y + r.H/2, r.W > 0
				}
			}
			return 0, 0, false
		}
		// anchor runs frames until a chip of prefix is laid out.
		anchor := func(prefix, suffix string) (float32, float32, bool) {
			var x, y float32
			ok := false
			deadline := time.Now().Add(3 * time.Second)
			p.until(t, "anchor "+prefix, 5*time.Second, tt, func() bool {
				x, y, ok = center(prefix, suffix)
				return ok || time.Now().After(deadline)
			})
			if !ok {
				t.Logf("%s: no anchor %s…%s", scheme, prefix, suffix)
			}
			return x, y, ok
		}
		a.msgUI = msgUIState{}
		a.openThread(id)
		p.until(t, id, 10*time.Second, tt, func() bool {
			ts := a.states[id]
			return ts != nil && ts.data != nil && len(ts.data.Messages) == 2
		})
		away()
		sh("rest")

		if x, y, ok := anchor(srcCiteScheme, "/1/1"); ok {
			tt.ClickAt(x, y)
			away()
			sh("cite")
			s.cite.open = false
			away()
		}
		if x, y, ok := anchor(srcCiteScheme, "/2/2"); ok {
			tt.Move(x, y)
			tt.Advance(300 * time.Millisecond)
			sh("cite-hover")
			away()
		}
		if err := tt.Click("Used 3 sources"); err == nil {
			away()
			sh("sources")
			_ = tt.Click("Used 3 sources")
			away()
		} else {
			t.Logf("%s: %v", scheme, err)
		}
		if x, y, ok := anchor("u:", ""); ok {
			tt.Move(x, y)
			tt.Advance(400 * time.Millisecond)
			p.until(t, "backlinks", 10*time.Second, tt, func() bool {
				b := s.backlinks["alma://thread/src-b"]
				r := s.resolved["alma://thread/src-b"]
				return b != nil && b.loaded && r != nil && !r.loading
			})
			tt.Advance(600 * time.Millisecond)
			sh("chip-user")
			away()
		}
		// One click on a conversation's chip goes to the conversation.
		if x, y, ok := anchor("u:", ""); ok {
			tt.ClickAt(x, y)
			p.until(t, "chip-click", 10*time.Second, tt, func() bool { return a.current == "src-b" })
			a.openThread(id)
			p.until(t, "back", 10*time.Second, tt, func() bool {
				ts := a.states[id]
				return a.current == id && ts != nil && ts.data != nil && len(ts.data.Messages) == 2
			})
			away()
		}

		s.res.open = true
		tt.Frame()
		tt.Advance(600 * time.Millisecond)
		sh("res")
		if r, ok := tt.Find("go-notes.md"); ok {
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			tt.Advance(600 * time.Millisecond)
			sh("res-menu")
		} else {
			t.Logf("%s: no go-notes.md row", scheme)
		}
		s.res.menu = ""
		s.res.open = false
		away()

		if err := tt.Click("Expand activity"); err == nil {
			tt.Advance(500 * time.Millisecond)
			if r, ok := findContaining(tt, "go 1.22 release notes"); ok {
				tt.ClickAt(r.X+2, r.Y+r.H/2)
			} else {
				t.Logf("%s: no WebSearch row", scheme)
			}
			away()
			sh("ws-tool")
			_ = tt.Click("Expand activity")
			away()
		} else {
			t.Logf("%s: %v", scheme, err)
		}
	}
}
