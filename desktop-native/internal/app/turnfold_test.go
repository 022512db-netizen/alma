package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// The user message's toolbar folds or opens all of its turn's tool calls
// and thinking at once (Discord: lxcontract).

const (
	tfThought1 = "The user wants the flaky test fixed; read the test first."
	tfThought2 = "The retry hid a race on the cache; the lock belongs in Get."
	tfCmd      = "go test -run TestCache ./internal/cache"
)

// tfScene is a finished turn of two activity segments: thinking and a
// Read, then text, then a Bash, an Edit and more thinking, then the answer.
func tfScene(t *testing.T) (*App, *threadState) {
	a, ts := liveApp()
	user := mustMsg("u1", "user", "Fix the flaky cache test", 0)
	asst := mustMsg("a1", "assistant", "", 1)
	asst.Message.Parts = []api.Part{
		rfPart(t, `{"type":"step-start"}`),
		rfPart(t, `{"type":"reasoning","text":"`+tfThought1+`","state":"done"}`),
		rfPart(t, `{"type":"tool-Read","toolCallId":"c1","state":"output-available","input":{"file_path":"/repo/internal/cache/cache_test.go"},"output":"package cache"}`),
		rfPart(t, `{"type":"text","text":"The test races the janitor. Running it under -race:","state":"done"}`),
		rfPart(t, `{"type":"tool-Bash","toolCallId":"c2","state":"output-available","input":{"command":"`+tfCmd+`"},"output":{"stdout":"ok  \tinternal/cache\t0.41s\n","exitCode":0}}`),
		rfPart(t, `{"type":"tool-Edit","toolCallId":"c3","state":"output-available","input":{"file_path":"/repo/internal/cache/cache.go","old_string":"func (c *Cache) Get(k string) any {\n\treturn c.m[k]","new_string":"func (c *Cache) Get(k string) any {\n\tc.mu.Lock()\n\tdefer c.mu.Unlock()\n\treturn c.m[k]"},"output":"ok"}`),
		rfPart(t, `{"type":"reasoning","text":"`+tfThought2+`","state":"done"}`),
		rfPart(t, `{"type":"text","text":"Fixed: Get now takes the lock, and the test passes 200 runs in a row.","state":"done"}`),
	}
	asst = ctWithMeta(asst, map[string]any{"usage": map[string]any{"timeToFirstTokenMs": 1200, "streamingDurationMs": 41800}})
	ts.data.Messages = []api.Message{user, asst}
	return a, ts
}

// tfHover puts the pointer on the turn's toolbar, which shows on hover.
func tfHover(t *testing.T, tt *ui.Tester) {
	t.Helper()
	r, ok := tt.Find("Worked for 43s")
	if !ok {
		t.Fatalf("no Worked for in %q", tt.Texts())
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	rfFrames(tt, 20)
}

func TestTurnFoldAll(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)

	for _, dark := range []bool{false, true} {
		scheme := map[bool]string{false: "light", true: "dark"}[dark]
		a, ts := tfScene(t)
		a.settingsTree = map[string]any{"general": map[string]any{"theme": scheme}}
		a.themeSetting = scheme
		tt := ui.NewTester(a.View, 1100, 820)
		tt.SetScale(2)
		tt.SetDark(dark)
		rfFrames(tt, 30)
		tfHover(t, tt)

		m := &ts.data.Messages[1]
		f := turnFoldFor(m, a.msgDerive(m, false))
		if len(f.segs) != 2 || f.units != 5 {
			t.Fatalf("%s: fold of the turn: %d segments, %d units, want 2 and 5", scheme, len(f.segs), f.units)
		}

		// History opens folded: the button opens it all.
		if tt.HasText(tfThought1) || tt.HasText(tfThought2) {
			t.Fatalf("%s: the thinking shows before anything was opened", scheme)
		}
		rfSave(t, tt, "turn-fold-collapsed-"+scheme)
		if err := tt.Click("Expand all"); err != nil {
			t.Fatalf("%s: no Expand all: %v; %q", scheme, err, tt.Texts())
		}
		rfFrames(tt, 4) // it snaps: no 240ms ease per block
		for _, want := range []string{tfThought1, tfThought2, tfCmd} {
			if !tt.HasText(want) {
				t.Errorf("%s: after Expand all, no %q in %q", scheme, want, tt.Texts())
			}
		}
		for _, seg := range f.segs {
			st := a.msgState().segs[seg.key]
			if st == nil || !st.timeline {
				t.Errorf("%s: segment %s not open as the timeline", scheme, seg.key)
			}
			for _, r := range seg.rows {
				if !a.msgState().rows[r] {
					t.Errorf("%s: row %s not open", scheme, r)
				}
			}
		}
		rfFrames(tt, 20)
		tfHover(t, tt)
		rfSave(t, tt, "turn-fold-expanded-"+scheme)

		// Anything open: the button folds it all.
		if err := tt.Click("Collapse all"); err != nil {
			t.Fatalf("%s: no Collapse all: %v; %q", scheme, err, tt.Texts())
		}
		rfFrames(tt, 4)
		if tt.HasText(tfThought1) || tt.HasText(tfThought2) || tt.HasText(tfCmd) {
			t.Fatalf("%s: Collapse all left something open: %q", scheme, tt.Texts())
		}
		rfFrames(tt, 20)
		tfHover(t, tt)

		// The blocks' own toggles still work, and one open block turns
		// the button back to Collapse all.
		if err := tt.Click("Expand activity"); err != nil {
			t.Fatalf("%s: no segment header: %v", scheme, err)
		}
		rfFrames(tt, 30)
		if !tt.HasText(tfThought1) || tt.HasText(tfThought2) {
			t.Fatalf("%s: the first segment's own header didn't open just it: %q", scheme, tt.Texts())
		}
		tfHover(t, tt)
		if _, ok := tt.Find("Collapse all"); !ok {
			t.Fatalf("%s: with a segment open the button doesn't fold: %q", scheme, tt.Texts())
		}
	}
}

func TestTurnFoldACPInlineActivity(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	a, ts := liveApp()
	asst := mustMsg("a1", "assistant", "", 1)
	asst.Message.Parts = []api.Part{
		rfPart(t, `{"type":"text","text":"Before call","state":"done"}`),
		rfPart(t, `{"type":"dynamic-tool","toolName":"执行 RAW_COMMAND","toolCallId":"acp1","state":"output-available","input":{"ServerName":"workpc","ToolName":"workpc_run_command","Arguments":{"command":"RAW_COMMAND","description":"核对模型解析"}},"output":"done"}`),
		rfPart(t, `{"type":"text","text":"After call","state":"done"}`),
	}
	ts.data.Messages = []api.Message{mustMsg("u1", "user", "Check", 0), asst}
	tt := ui.NewTester(a.View, 1100, 820)
	rfFrames(tt, 30)
	before, b := tt.Find("Before call")
	caption, c := tt.Find("核对模型解析")
	after, d := tt.Find("After call")
	if !b || !c || !d || before.Y >= caption.Y || caption.Y >= after.Y || tt.HasText("执行 RAW_COMMAND") {
		t.Fatalf("unexpected inline ACP activity: %q", tt.Texts())
	}
	if err := tt.Click("Expand activity"); err != nil {
		t.Fatal(err)
	}
	rfFrames(tt, 30)
	if !tt.HasText("Collapse activity") || !tt.HasText("核对模型解析") {
		t.Fatalf("expanded ACP activity: %q", tt.Texts())
	}
}

// TestTurnFoldOneCall: a turn with one tool call has the button too, so no
// turn that did something reads as missing it (Discord: lxcontract); a
// reply of text alone has nothing to fold and no button.
func TestTurnFoldOneCall(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	a, ts := liveApp()
	asst := mustMsg("a1", "assistant", "", 1)
	asst.Message.Parts = []api.Part{
		rfPart(t, `{"type":"tool-Bash","toolCallId":"c1","state":"output-available","input":{"command":"ls -la /srv/one-call"},"output":"a b"}`),
		rfPart(t, `{"type":"text","text":"Two files.","state":"done"}`),
	}
	asst = ctWithMeta(asst, map[string]any{"usage": map[string]any{"timeToFirstTokenMs": 1200, "streamingDurationMs": 41800}})
	ts.data.Messages = []api.Message{
		mustMsg("u1", "user", "ls", 0), asst,
		mustMsg("u2", "user", "thanks", 2), mustMsg("a2", "assistant", "You're welcome.", 3),
	}
	tt := ui.NewTester(a.View, 1100, 900)
	rfFrames(tt, 30)
	tfHover(t, tt)
	// The one-call turn has it; the text-only turn after "thanks" doesn't.
	texts, at := tt.Texts(), -1
	for i, txt := range texts {
		if txt == "thanks" {
			at = i
		}
	}
	if at < 0 {
		t.Fatalf("no second turn in %q", texts)
	}
	for i, txt := range texts {
		fold := txt == "Expand all" || txt == "Collapse all"
		if fold && i > at {
			t.Fatalf("the text-only turn shows %q: %q", txt, texts)
		}
	}
	if !tt.HasText("Expand all") {
		t.Fatalf("a one-call turn has no Expand all: %q", texts)
	}
	if err := tt.Click("Expand all"); err != nil {
		t.Fatalf("no Expand all on a one-call turn: %v", err)
	}
	rfFrames(tt, 30)
	if !tt.HasText("Collapse all") {
		t.Fatalf("Expand all left the call folded: %q", tt.Texts())
	}
}

// TestTurnFoldUserBar: the button is on the user message's toolbar, shows
// without hover, and covers every reply up to the next user message — here
// two assistant messages of one tool call each, which neither has two of.
func TestTurnFoldUserBar(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	a, ts := liveApp()
	a1 := mustMsg("a1", "assistant", "", 1)
	a1.Message.Parts = []api.Part{
		rfPart(t, `{"type":"reasoning","text":"`+tfThought1+`","state":"done"}`),
		rfPart(t, `{"type":"text","text":"Looking.","state":"done"}`),
	}
	a2 := mustMsg("a2", "assistant", "", 2)
	a2.Message.Parts = []api.Part{
		rfPart(t, `{"type":"tool-Bash","toolCallId":"c1","state":"output-available","input":{"command":"`+tfCmd+`"},"output":"ok"}`),
		rfPart(t, `{"type":"text","text":"Done.","state":"done"}`),
	}
	a3 := mustMsg("a3", "assistant", "", 4)
	a3.Message.Parts = []api.Part{
		rfPart(t, `{"type":"reasoning","text":"`+tfThought2+`","state":"done"}`),
		rfPart(t, `{"type":"tool-Bash","toolCallId":"c9","state":"output-available","input":{"command":"ls"},"output":"a"}`),
		rfPart(t, `{"type":"text","text":"Next.","state":"done"}`),
	}
	ts.data.Messages = []api.Message{mustMsg("u1", "user", "Fix the flaky cache test", 0), a1, a2, mustMsg("u2", "user", "and the next", 3), a3}
	tt := ui.NewTester(a.View, 1100, 1400)
	tt.Move(1, 1) // no hover anywhere
	rfFrames(tt, 30)

	u, ok := tt.Find("Fix the flaky cache test")
	if !ok {
		t.Fatalf("no user bubble: %q", tt.Texts())
	}
	look, _ := tt.Find("Looking.")
	b, ok := tt.Find("Expand all")
	if !ok {
		t.Fatalf("no Expand all without hover: %q", tt.Texts())
	}
	if b.Y < u.Y || b.Y > look.Y {
		t.Fatalf("Expand all at y %v, not between the user bubble (%v) and the reply (%v)", b.Y, u.Y, look.Y)
	}
	rfSave(t, tt, "turn-fold-userbar-collapsed")
	if err := tt.Click("Expand all"); err != nil {
		t.Fatal(err)
	}
	rfFrames(tt, 4)
	if !tt.HasText(tfThought1) || !tt.HasText(tfCmd) {
		t.Fatalf("Expand all didn't open both replies: %q", tt.Texts())
	}
	if tt.HasText(tfThought2) {
		t.Fatalf("Expand all opened the next user message's turn too")
	}
	rfFrames(tt, 20)
	rfSave(t, tt, "turn-fold-userbar-expanded")
	if err := tt.Click("Collapse all"); err != nil {
		t.Fatalf("no Collapse all: %v; %q", err, tt.Texts())
	}
	rfFrames(tt, 4)
	if tt.HasText(tfThought1) || tt.HasText(tfCmd) {
		t.Fatalf("Collapse all left something open: %q", tt.Texts())
	}
}

// TestTurnFoldWhileStreaming: the button is there while the reply streams,
// so a long run folds as it goes (Discord: lxcontract): its live rail holds
// itself open, Collapse all folds it and keeps it folded as the run goes on,
// and Expand all opens it again.
func TestTurnFoldWhileStreaming(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	a, ts := liveApp()
	asst := mustMsg("a1", "assistant", "", 1)
	asst.Message.Parts = []api.Part{
		rfPart(t, `{"type":"step-start"}`),
		rfPart(t, `{"type":"reasoning","text":"`+tfThought1+`","state":"done"}`),
		rfPart(t, `{"type":"tool-Bash","toolCallId":"c1","state":"output-available","input":{"command":"`+tfCmd+`"},"output":"ok"}`),
		rfPart(t, `{"type":"tool-Read","toolCallId":"c2","state":"input-available","input":{"file_path":"/repo/internal/cache/cache.go"}}`),
	}
	ts.data.Messages = []api.Message{mustMsg("u1", "user", "Fix the flaky cache test", 0), asst}
	a.generating[ts.id] = true
	tt := ui.NewTester(a.View, 1100, 900)
	tt.Move(1, 1)
	rfFrames(tt, 30)

	if !tt.HasText(tfCmd) {
		t.Fatalf("the live rail isn't laid out: %q", tt.Texts())
	}
	if err := tt.Click("Collapse all"); err != nil {
		t.Fatalf("no Collapse all while streaming: %v; %q", err, tt.Texts())
	}
	rfFrames(tt, 30)
	if tt.HasText(tfCmd) {
		t.Fatalf("Collapse all left the live rail open: %q", tt.Texts())
	}
	// The run goes on: the next call lands, and the rail stays folded.
	ts.data.Messages[1].Message.Parts = append(ts.data.Messages[1].Message.Parts,
		rfPart(t, `{"type":"tool-Bash","toolCallId":"c3","state":"input-available","input":{"command":"go vet ./internal/cache"}}`))
	rfFrames(tt, 30)
	if tt.HasText(tfCmd) || tt.HasText("go vet ./internal/cache") {
		t.Fatalf("a new call opened the folded rail again: %q", tt.Texts())
	}
	if err := tt.Click("Expand all"); err != nil {
		t.Fatalf("no Expand all after folding: %v; %q", err, tt.Texts())
	}
	rfFrames(tt, 30)
	if !tt.HasText("Collapse all") {
		t.Fatalf("Expand all didn't open the live rail: %q", tt.Texts())
	}
}
