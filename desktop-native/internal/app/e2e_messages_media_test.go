//go:build e2e

package app

import (
	"strings"
	"testing"
	"time"
)

// msgMediaSeed is a thread with an image, a text file and a PDF attached,
// a reply with a blockquote, a link, inline math and a markdown image.
const msgMediaSeed = `{"id": "msg-m-{S}", "title": "Media", "model": "fake:fake-1", "metadata": {"activePath": ["msg-m1-{S}", "msg-m2-{S}"]}, "createdAt": "2026-10-30T11:00:00.000Z", "updatedAt": "2026-10-30T11:00:20.000Z", "messages": [{"id": "msg-m1-{S}", "role": "user", "parts": [{"type": "file", "mediaType": "image/svg+xml", "url": "data:image/svg+xml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHdpZHRoPSIzMjAiIGhlaWdodD0iMTgwIiB2aWV3Qm94PSIwIDAgMzIwIDE4MCI+PGRlZnM+PGxpbmVhckdyYWRpZW50IGlkPSJnIiB4MT0iMCIgeTE9IjAiIHgyPSIxIiB5Mj0iMSI+PHN0b3Agb2Zmc2V0PSIwIiBzdG9wLWNvbG9yPSIjNjFhZmVmIi8+PHN0b3Agb2Zmc2V0PSIxIiBzdG9wLWNvbG9yPSIjYzY3OGRkIi8+PC9saW5lYXJHcmFkaWVudD48L2RlZnM+PHJlY3Qgd2lkdGg9IjMyMCIgaGVpZ2h0PSIxODAiIGZpbGw9InVybCgjZykiLz48Y2lyY2xlIGN4PSI5MCIgY3k9IjkwIiByPSI0MCIgZmlsbD0iI2ZmZmZmZiIgZmlsbC1vcGFjaXR5PSIuNyIvPjwvc3ZnPg==", "filename": "chart.svg"}, {"type": "file", "mediaType": "text/plain", "url": "data:text/plain;base64,bGluZSBvbmUgb2Ygbm90ZXMKbGluZSB0d28gb2Ygbm90ZXMK", "filename": "notes.txt"}, {"type": "file", "mediaType": "application/pdf", "url": "data:application/pdf;base64,JVBERi0=", "filename": "report.pdf"}, {"type": "text", "text": "What does this chart show?"}], "_parentId": null, "_depth": 0, "_metadata": {"snapshotId": "snap-1"}, "_createdAt": "2026-10-30T11:00:00.000Z"}, {"id": "msg-m2-{S}", "role": "assistant", "parts": [{"type": "step-start"}, {"type": "text", "text": "Here is what I found:\n\n> Quoted guidance from the docs, rendered as a muted blockquote.\n\nSee [the Alma site](https://alma.now) for more, and the formula $x^2 + y^2$ inline.\n\n![chart](data:image/svg+xml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHdpZHRoPSIzMjAiIGhlaWdodD0iMTgwIiB2aWV3Qm94PSIwIDAgMzIwIDE4MCI+PGRlZnM+PGxpbmVhckdyYWRpZW50IGlkPSJnIiB4MT0iMCIgeTE9IjAiIHgyPSIxIiB5Mj0iMSI+PHN0b3Agb2Zmc2V0PSIwIiBzdG9wLWNvbG9yPSIjNjFhZmVmIi8+PHN0b3Agb2Zmc2V0PSIxIiBzdG9wLWNvbG9yPSIjYzY3OGRkIi8+PC9saW5lYXJHcmFkaWVudD48L2RlZnM+PHJlY3Qgd2lkdGg9IjMyMCIgaGVpZ2h0PSIxODAiIGZpbGw9InVybCgjZykiLz48Y2lyY2xlIGN4PSI5MCIgY3k9IjkwIiByPSI0MCIgZmlsbD0iI2ZmZmZmZiIgZmlsbC1vcGFjaXR5PSIuNyIvPjwvc3ZnPg==)\n\nThat image above is the chart.", "state": "done"}], "_parentId": "msg-m1-{S}", "_depth": 1, "_metadata": {"model": "fake:fake-1"}, "_createdAt": "2026-10-30T11:00:02.000Z"}]}`

// TestE2EMsgMedia shoots the message images, file cards, the lightbox, the
// trace and rollback dialogs and the single-dollar math option.
func TestE2EMsgMedia(t *testing.T) {
	seed := `{"threads": [` + strings.ReplaceAll(msgMediaSeed, "{S}", "light") + `, ` + strings.ReplaceAll(msgMediaSeed, "{S}", "dark") + `]}`
	a, p, tt, _ := msgE2EStart(t, seed)
	defer a.Close()
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		sh := func(name string) { shot(t, tt, scheme+"-"+name) }
		rest := func() {
			tt.Move(640, 20)
			tt.Advance(700 * time.Millisecond)
		}
		id := "msg-m-" + scheme
		a.msgUI = msgUIState{}
		a.openThread(id)
		p.until(t, id, 10*time.Second, tt, func() bool {
			ts := a.states[id]
			return ts != nil && ts.data != nil && len(ts.data.Messages) == 2
		})
		p.until(t, "pics", 10*time.Second, tt, func() bool {
			m := a.msgState().media.pics
			if len(m) == 0 {
				return false
			}
			for _, pic := range m {
				if pic.src == nil && !pic.failed {
					return false
				}
			}
			return true
		})
		rest()
		sh("media-rest")
		for u, pic := range a.msgState().media.pics {
			if pic.failed {
				t.Errorf("%s: image failed: %.40s", scheme, u)
			}
		}
		// Hovering the attached image shows Annotate & Edit.
		tt.SetSize(1280, 1100) // tall enough to show the attached image whole
		rest()
		if rs := tt.FindAll("Image"); len(rs) > 0 {
			r := rs[0]
			tt.Move(r.X+r.W/2, r.Y+r.H-30) // its visible bottom
			tt.Advance(400 * time.Millisecond)
			if !tt.HasText("Annotate & Edit") {
				t.Errorf("%s: no annotate button on hover", scheme)
			}
			sh("media-annotate")
		} else {
			t.Errorf("%s: no image", scheme)
		}
		tt.SetSize(1280, 820)
		// Single-dollar math on.
		if a.settingsTree == nil {
			a.settingsTree = map[string]any{}
		}
		chat, _ := a.settingsTree["chat"].(map[string]any)
		if chat == nil {
			chat = map[string]any{}
			a.settingsTree["chat"] = chat
		}
		chat["singleDollarTextMath"] = true
		rest()
		sh("media-dollar")
		chat["singleDollarTextMath"] = false

		// The lightbox, as a click on the image opens it.
		var u string
		for k := range a.msgState().media.pics {
			u = k
		}
		lb := &a.msgState().media.lb
		if lb.img.pics == nil {
			lb.img.pics = map[string]*cvTeamPic{}
		}
		lb.img.pics[u] = a.msgPic(u)
		lb.img.lb.imgs = append(lb.img.lb.imgs[:0], cvTeamLbImg{url: u, filename: "chart.svg"})
		lb.img.lb.open = true
		a.cvTeamLightboxGo(lb, 0)
		rest()
		sh("media-lightbox")
		lb.img.lb.open = false
		rest()

		a.msgLoadTrace("msg-m2-" + scheme)
		p.until(t, "trace", 10*time.Second, tt, func() bool { return !a.msgState().trace.loading })
		rest()
		sh("media-trace")
		a.msgState().trace.open = false
		rest()

		rb := &a.msgState().rollback
		*rb = msgRollbackUI{open: true, pres: rb.pres, threadID: id, id: "msg-m1-" + scheme, mode: "files-only"}
		rest()
		sh("media-rollback")
		rb.open = false
		rest()
	}
}
