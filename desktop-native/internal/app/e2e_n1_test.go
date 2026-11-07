//go:build e2e

package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// n1E2ESeed is the threads the N1 message shots open, the same JSON the
// Electron reference (n1-out/n1-msg-ref.mjs) imports: a reasoning-only
// reply (promoted), the same reply stopped (kept folded), a tool image
// between two calls (the segment ends at it), and a Task whose subagent
// text, thinking and calls are tagged with its call id (nested).
const n1E2ESeed = `{"threads":[
{"id":"n1-promote","title":"n1-promote","model":"fake:fake-1","metadata":{"activePath":["n1-promote-u","n1-promote-a"]},"createdAt":"2026-10-30T11:00:00.000Z","updatedAt":"2026-10-30T11:00:20.000Z","messages":[
 {"id":"n1-promote-u","role":"user","parts":[{"type":"text","text":"What is six times seven?"}],"_parentId":null,"_depth":0,"_createdAt":"2026-10-30T11:00:00.000Z"},
 {"id":"n1-promote-a","role":"assistant","parts":[{"type":"step-start"},{"type":"tool-Grep","toolCallId":"n1-g0","state":"output-available","input":{"pattern":"six"},"output":"no matches"},{"type":"reasoning","state":"done","text":"Six times seven is **42**."}],"_parentId":"n1-promote-u","_depth":1,"_metadata":{"model":"fake:fake-1"},"_createdAt":"2026-10-30T11:00:02.000Z"}]},
{"id":"n1-stopped","title":"n1-stopped","model":"fake:fake-1","metadata":{"activePath":["n1-stopped-u","n1-stopped-a"]},"createdAt":"2026-10-30T11:01:00.000Z","updatedAt":"2026-10-30T11:01:20.000Z","messages":[
 {"id":"n1-stopped-u","role":"user","parts":[{"type":"text","text":"What is six times seven?"}],"_parentId":null,"_depth":0,"_createdAt":"2026-10-30T11:01:00.000Z"},
 {"id":"n1-stopped-a","role":"assistant","parts":[{"type":"step-start"},{"type":"tool-Grep","toolCallId":"n1-g1","state":"output-available","input":{"pattern":"six"},"output":"no matches"},{"type":"reasoning","state":"done","text":"Let me think about six times seven, maybe by"}],"_parentId":"n1-stopped-u","_depth":1,"_metadata":{"model":"fake:fake-1","stopped":true},"_createdAt":"2026-10-30T11:01:02.000Z"}]},
{"id":"n1-image","title":"n1-image","model":"fake:fake-1","metadata":{"activePath":["n1-image-u","n1-image-a"]},"createdAt":"2026-10-30T11:02:00.000Z","updatedAt":"2026-10-30T11:02:20.000Z","messages":[
 {"id":"n1-image-u","role":"user","parts":[{"type":"text","text":"Make an image and check the repo."}],"_parentId":null,"_depth":0,"_createdAt":"2026-10-30T11:02:00.000Z"},
 {"id":"n1-image-a","role":"assistant","parts":[{"type":"step-start"},{"type":"tool-Grep","toolCallId":"n1-g2","state":"output-available","input":{"pattern":"logo"},"output":"src/logo.svg"},{"type":"tool-generate_image","toolCallId":"n1-img","state":"output-available","input":{"prompt":"a gradient"},"output":{"image_base64":"SVG","mime_type":"image/svg+xml","content":"A soft gradient."}},{"type":"tool-Grep","toolCallId":"n1-g3","state":"output-available","input":{"pattern":"header"},"output":"src/App.tsx"},{"type":"text","state":"done","text":"Both done."}],"_parentId":"n1-image-u","_depth":1,"_metadata":{"model":"fake:fake-1"},"_createdAt":"2026-10-30T11:02:02.000Z"}]},
{"id":"n1-task","title":"n1-task","model":"fake:fake-1","metadata":{"activePath":["n1-task-u","n1-task-a"]},"createdAt":"2026-10-30T11:03:00.000Z","updatedAt":"2026-10-30T11:03:20.000Z","messages":[
 {"id":"n1-task-u","role":"user","parts":[{"type":"text","text":"Audit the header."}],"_parentId":null,"_depth":0,"_createdAt":"2026-10-30T11:03:00.000Z"},
 {"id":"n1-task-a","role":"assistant","parts":[{"type":"step-start"},{"type":"tool-Task","toolCallId":"n1-task-call","state":"output-available","input":{"description":"Audit the header styles","prompt":"look"},"output":"The header uses font-medium."},{"type":"reasoning","state":"done","parentToolCallId":"n1-task-call","text":"Subagent thinking about the header."},{"type":"text","state":"done","parentToolCallId":"n1-task-call","text":"Subagent: looking at the header first."},{"type":"tool-Read","toolCallId":"n1-sub-read","parentToolCallId":"n1-task-call","state":"output-available","input":{"file_path":"src/App.tsx"},"output":"export function Header() {}"},{"type":"text","state":"done","text":"The audit is done."}],"_parentId":"n1-task-u","_depth":1,"_metadata":{"model":"fake:fake-1"},"_createdAt":"2026-10-30T11:03:02.000Z"}]}
]}`

func n1E2ESeedJSON() string { return strings.ReplaceAll(n1E2ESeed, `"SVG"`, `"`+msgToolsSvg+`"`) }

// TestE2EN1Messages: trailing reasoning promoted (and kept folded when
// stopped), an image result ending its segment, subagent words nested in
// the Task card; light and dark.
func TestE2EN1Messages(t *testing.T) {
	a, p, tt, _ := msgE2EStart(t, n1E2ESeedJSON())
	defer a.Close()
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		for _, id := range []string{"n1-promote", "n1-stopped", "n1-image", "n1-task"} {
			a.msgUI = msgUIState{}
			a.openThread(id)
			p.until(t, id, 10*time.Second, tt, func() bool {
				ts := a.states[id]
				return ts != nil && ts.data != nil && len(ts.data.Messages) == 2
			})
			tt.Move(640, 20)
			tt.Advance(900 * time.Millisecond)
			if id == "n1-image" {
				p.until(t, "pics", 10*time.Second, tt, func() bool {
					for _, pic := range a.msgState().media.pics {
						if pic.src == nil && !pic.failed {
							return false
						}
					}
					return len(a.msgState().media.pics) > 0
				})
				tt.Advance(500 * time.Millisecond)
			}
			ts := a.states[id]
			d := a.msgDerive(&ts.data.Messages[1], false)
			var ks []int
			for _, g := range d.groups {
				ks = append(ks, int(g.kind))
			}
			kinds := fmt.Sprint(ks)
			switch id {
			case "n1-promote":
				if !tt.HasText("42") {
					t.Errorf("%s: promoted answer not shown: %v", scheme, tt.Texts())
				}
			case "n1-stopped":
				if tt.HasText("Let me think about six times seven, maybe by") {
					t.Errorf("%s: stopped thinking shown as the answer", scheme)
				}
			case "n1-image":
				if kinds != fmt.Sprint([]int{msgGroupActivity, msgGroupActivity, msgGroupText}) {
					t.Errorf("%s: image segment groups = %s", scheme, kinds)
				}
			case "n1-task":
				if kinds != fmt.Sprint([]int{msgGroupTool, msgGroupText}) {
					t.Errorf("%s: task groups = %s", scheme, kinds)
				}
			}
			shot(t, tt, scheme+"-"+id)
		}
	}
}

// TestE2EN1Settings shoots the N1 settings tabs top and scrolled to the
// end, light and dark, as n1-ref.mjs shoots Electron's.
func TestE2EN1Settings(t *testing.T) {
	a, p, _, _ := msgE2EStart(t, `{"threads":[]}`)
	defer a.Close()
	tt := ui.NewTester(a.SettingsView, 980, 740)
	tt.SetScale(2)
	settle := func(d time.Duration) {
		end := time.Now().Add(d)
		for v := time.Duration(0); v < d || time.Now().Before(end); v += 8 * time.Millisecond {
			select {
			case fn := <-p.ch:
				fn()
			default:
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
			time.Sleep(2 * time.Millisecond)
		}
	}
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		for _, id := range []string{"workspace", "appshots", "skills", "chromeRelay", "mobileRelay", "team"} {
			a.sw.tab = id
			a.settingsTab = id
			tt.Move(1, 1)
			settle(1500 * time.Millisecond)
			shot(t, tt, scheme+"-s-"+id)
			// Past the overlay scrollbar's hold + fade (the ref scrolls by script: no bar).
			tt.Scroll(600, 400, 0, 100000)
			settle(1500 * time.Millisecond)
			shot(t, tt, scheme+"-s-"+id+"-end")
			tt.Scroll(600, 400, 0, -100000)
		}
	}
}

// TestE2EN1Notification: the denser card with a subtitle and a status,
// then hovered (the status fades for the CTA); light and dark.
func TestE2EN1Notification(t *testing.T) {
	qwNtE2EReset(t)
	a := New()
	tt := ui.NewTester(qwNtE2EBackdrop(a), qwNtPanelW, qwNtPanelH)
	tt.SetScale(2)
	for _, scheme := range []string{"light", "dark"} {
		qwNt = qwNtManager{}
		tt.SetDark(scheme == "dark")
		tt.Move(2, 300)
		a.qwNtNotify(qwNtNotification{Title: "Header audit", Subtitle: "alma · main", Message: "The header uses font-medium; switch it to font-semibold and round the primary button.",
			Status: &n1NtStatus{Label: "Done", Tone: "done"}, CTA: "Open chat"})
		tt.Frame()
		tt.Advance(700 * time.Millisecond)
		shot(t, tt, scheme+"-n1-nt")
		tt.Move(200, 50)
		tt.Advance(500 * time.Millisecond)
		shot(t, tt, scheme+"-n1-nt-hover")
	}
}
