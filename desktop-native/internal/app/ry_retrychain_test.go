package app

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// ryThread is a turn a stream inactivity timeout cut twice: the first
// attempt ran `date`, the retry `echo a/b/c`, the last `ls` and answered.
// Each retry's row is the child of the attempt it resumed, and only the
// attempt that finished wrote a turnEndReason.
const ryThread = `[
 {"id":"t--u1","parentId":null,"metadata":{"depth":"0"},"createdAt":"2026-12-08T10:23:06.362Z",
  "message":{"id":"u1","role":"user","parts":[{"type":"text","text":"run four rounds"}]}},
 {"id":"t--a1","parentId":"t--u1","metadata":{"depth":"1","reasoningDuration":0.002},"createdAt":"2026-12-08T10:23:23.778Z","updatedAt":"2026-12-08T10:23:39.229Z",
  "message":{"id":"a1","role":"assistant","parts":[{"type":"step-start"},{"type":"tool-Bash","toolCallId":"c1","state":"output-available","input":{"command":"date"},"output":"Tue"}]}},
 {"id":"t--a2","parentId":"t--a1","metadata":{"depth":"2"},"createdAt":"2026-12-08T10:25:37.427Z","updatedAt":"2026-12-08T10:25:40.000Z",
  "message":{"id":"a2","role":"assistant","parts":[{"type":"step-start"},{"type":"tool-Bash","toolCallId":"c2","state":"output-available","input":{"command":"echo a"},"output":"a"},{"type":"tool-Bash","toolCallId":"c3","state":"output-available","input":{"command":"echo b"},"output":"b"}]}},
 {"id":"t--a3","parentId":"t--a2","metadata":{"depth":"3","turnEndReason":"stop","usage":{"timeToFirstTokenMs":3000,"streamingDurationMs":400}},"createdAt":"2026-12-08T10:27:00.000Z","updatedAt":"2026-12-08T10:27:48.010Z",
  "message":{"id":"a3","role":"assistant","parts":[{"type":"step-start"},{"type":"tool-Bash","toolCallId":"c4","state":"output-available","input":{"command":"ls"},"output":"bin"},{"type":"step-start"},{"type":"text","text":"Done.","state":"done"}]}},
 {"id":"t--a4","parentId":"t--a3","metadata":{"depth":"4"},"createdAt":"2026-12-08T10:40:00.000Z",
  "message":{"id":"a4","role":"assistant","parts":[{"type":"text","text":"The background task finished."}]}},
 {"id":"t--u2","parentId":"t--a4","metadata":{"depth":"5"},"createdAt":"2026-12-08T10:41:00.000Z",
  "message":{"id":"u2","role":"user","parts":[{"type":"text","text":"thanks"}]}}
]`

func ryMsgs(t *testing.T) []api.Message {
	t.Helper()
	var msgs []api.Message
	if err := json.Unmarshal([]byte(ryThread), &msgs); err != nil {
		t.Fatal(err)
	}
	return msgs
}

func TestRyRetryChainDrawsAsOneReply(t *testing.T) {
	msgs := ryMsgs(t)
	for i, want := range []bool{false, false, true, true, false, false} {
		if got := ryJoined(msgs, i); got != want {
			t.Errorf("ryJoined(%s) = %v, want %v", msgs[i].ID, got, want)
		}
	}
	// a4 follows a turn that ended (turnEndReason): its own reply.
	if end := ryChainEnd(msgs, 1); end != 3 {
		t.Fatalf("chain from a1 ends at %d, want 3", end)
	}
	if end := ryChainEnd(msgs, 4); end != 4 {
		t.Fatalf("a4 chains to %d", end)
	}
	if end := ryChainEnd(msgs, 2); end != 2 {
		t.Fatalf("a joined row opens no chain, got %d", end)
	}

	m := ryMerged(msgs, 1, 3)
	if m.ID != "t--a1" || len(m.Message.Parts) != 2+3+4 {
		t.Fatalf("merged %s with %d parts", m.ID, len(m.Message.Parts))
	}
	if len(msgs[1].Message.Parts) != 2 || len(msgs[2].Message.Parts) != 3 {
		t.Fatal("merging wrote into the ledger's rows")
	}
	var end string
	if !msgMeta(m, "turnEndReason", &end) || end != "stop" {
		t.Fatalf("merged turnEndReason %q, want the finishing attempt's", end)
	}

	a := &App{}
	d := a.msgDerive(m, false)
	var kinds []int
	tools := 0
	for _, g := range d.groups {
		kinds = append(kinds, g.kind)
		if g.kind == msgGroupActivity {
			for _, ph := range g.phases {
				for _, i := range ph.items {
					if m.Message.Parts[i].IsTool() {
						tools++
					}
				}
			}
		}
	}
	// One "4 tools used" and the answer, not three tool-only replies.
	if len(kinds) != 2 || kinds[0] != msgGroupActivity || kinds[1] != msgGroupText || tools != 4 {
		t.Fatalf("groups %v with %d tools, want [activity text] with 4", kinds, tools)
	}
	// Worked for spans every attempt, not the last one's 3.4s.
	if d.workedFor == "" || d.workedFor == fmtElapsed(3) {
		t.Fatalf("worked for %q", d.workedFor)
	}
}

func TestRyRetryChainLeavesOtherRowsAlone(t *testing.T) {
	msgs := ryMsgs(t)
	personal := msgs[2]
	personal.Metadata.Extra = map[string]json.RawMessage{"personal": json.RawMessage(`{"kind":"nudge"}`)}
	sub := msgs[2]
	ptc := "call_task"
	sub.ParentToolCallID = &ptc
	ind := msgs[2]
	ind.Metadata.Extra = map[string]json.RawMessage{"isCompactionIndicator": json.RawMessage(`true`)}
	for name, b := range map[string]api.Message{"personal": personal, "subagent": sub, "compaction": ind} {
		if ryJoins(&msgs[1], &b) {
			t.Errorf("%s row joined the reply above it", name)
		}
	}
}

// The chat list draws the three attempts as one reply: one "4 tools used",
// no tool-only reply per attempt, and the background reply after it apart.
func TestRyRetryChainChatList(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", t.TempDir()+"/ui-prefs.json")
	a, ts := liveApp()
	ts.data.Messages = ryMsgs(t)
	tt := ui.NewTester(a.View, 1280, 900)
	for i := 0; i < 6; i++ {
		tt.Advance(200e6)
		tt.Frame()
	}
	if dir := os.Getenv("ALMA_RY_SHOTS"); dir != "" {
		var b bytes.Buffer
		_ = png.Encode(&b, tt.Image())
		_ = os.WriteFile(dir+"/retrychain.png", b.Bytes(), 0o644)
	}
	used := 0
	for _, s := range tt.Texts() {
		if strings.Contains(s, "tool used") || strings.Contains(s, "tools used") {
			used++
			if !strings.Contains(s, "4 tools used") {
				t.Errorf("attempt drawn apart: %q", s)
			}
		}
	}
	if used != 1 {
		t.Fatalf("%d tools-used headers, want 1: %q", used, tt.Texts())
	}
}
