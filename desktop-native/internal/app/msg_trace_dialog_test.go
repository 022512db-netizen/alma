package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func msgTraceSample() *api.MsgTrace {
	d := &api.MsgTrace{}
	d.Op.Model = "anthropic:claude-opus-5-5"
	d.Op.Status = "completed"
	d.Op.TurnEndReason = "stop"
	d.Op.TurnEndReasonSource = "step"
	d.Op.StepCount = 4
	d.Op.DurationMs = 213400
	d.Op.TotalTokens = 1_612_480
	d.Op.ContextTokens = 401_700
	d.Steps = []api.MsgTraceStep{
		{ID: "s1", Seq: 1, StepType: "call_tool", RawFinishReason: "tool_use", InputTokens: 398_200, OutputTokens: 1_240, DurationMs: 33900, ToolNames: []string{"Bash"},
			TextPreview: "Let me look at **the trace dialog** first — `messages_trace.go` holds it.\n..."},
		{ID: "s2", Seq: 2, StepType: "call_tool", RawFinishReason: "tool_use", InputTokens: 400_100, OutputTokens: 860, DurationMs: 61200, ToolNames: []string{"Read", "Grep"}},
		{ID: "s3", Seq: 3, StepType: "call_tool", RawFinishReason: "tool_use", InputTokens: 401_000, OutputTokens: 2_310, DurationMs: 74800, ToolNames: []string{"Edit"},
			TextPreview: "## Plan\n- flatten the cards\n- palette colours only\n..."},
		{ID: "s4", Seq: 4, StepType: "call_llm", RawFinishReason: "end_turn", InputTokens: 401_700, OutputTokens: 1_070, DurationMs: 43500,
			TextPreview: "Done. The dialog is now **one flat list**: each step is a row with its tools, what it said, and its time and tokens on the right…"},
	}
	return d
}

// TestMsgTraceDialogRender: the trace reads as one list — the summary in
// a line, a row per step with its tools, the preview without markdown,
// the numbers — in light and dark. ALMA_E2E_SHOTS keeps the pictures.
func TestMsgTraceDialogRender(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := theme.Light()
		if dark {
			p = theme.Dark()
		}
		a := New()
		tr := &a.msgState().trace
		tr.open, tr.data = true, msgTraceSample()
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Grow(1).Background(p.Background)
			a.msgTraceDialog(c, p)
		}, 760, 700)
		tt.SetScale(2)
		tt.SetDark(dark)
		for i := 0; i < 6; i++ {
			tt.Frame()
			tt.Advance(100 * time.Millisecond)
		}
		tt.Frame()
		for _, want := range []string{"Execution Trace", "claude-opus-5-5 · 4 steps · 3m 33s · 1.6M tokens · 401.7k context", "Bash", "Read, Grep", "Reply", "33.9s", "398.2k → 1.2k"} {
			if !tt.HasText(want) {
				t.Errorf("dark=%v: no %q in %q", dark, want, tt.Texts())
			}
		}
		for _, s := range tt.Texts() {
			if bytes.ContainsAny([]byte(s), "*`#") || s == "..." || s == "completed" || s == "call_tool" {
				t.Errorf("dark=%v: raw text %q", dark, s)
			}
		}
		if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
			var buf bytes.Buffer
			_ = png.Encode(&buf, tt.Image())
			name := "trace-light.png"
			if dark {
				name = "trace-dark.png"
			}
			_ = os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644)
		}
	}
}

func TestMsgTracePreview(t *testing.T) {
	for in, want := range map[string]string{
		"Let me look at **the trace** — `x.go`.\n...": "Let me look at the trace — x.go.",
		"## Plan\n- one\n- two...":                    "Plan · one · two…",
		"Two lines.\nOf prose":                        "Two lines. Of prose",
		"...":                                         "",
		"plain":                                       "plain",
	} {
		if got := msgTracePreview(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestMsgTraceStepOmitsZeroTokenLine(t *testing.T) {
	p := theme.Light()
	a := New()
	t.Cleanup(a.Close)
	d := &api.MsgTrace{}
	d.Op.Model = "acp:claude"
	d.Op.Status = "completed"
	d.Op.StepCount = 2
	d.Op.DurationMs = 5200
	d.Op.TotalTokens = 12450
	d.Op.ContextTokens = 12000
	d.Steps = []api.MsgTraceStep{
		{ID: "s1", Seq: 1, StepType: "call_tool", DurationMs: 3100, ToolNames: []string{"Read", "Grep"}},
		{ID: "s2", Seq: 2, StepType: "call_llm", InputTokens: 12000, OutputTokens: 450, DurationMs: 2100, TextPreview: "Done."},
	}
	tr := &a.msgState().trace
	tr.open, tr.data = true, d
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Grow(1).Background(p.Background)
		a.msgTraceDialog(c, p)
	}, 760, 700)
	for range 6 {
		tt.Frame()
		tt.Advance(100 * time.Millisecond)
	}
	if !tt.HasText("Read, Grep") || !tt.HasText("3.1s") || !tt.HasText("12.0k → 450") {
		t.Fatalf("missing expected ACP trace text: %q", tt.Texts())
	}
	if tt.HasText("0 → 0") {
		t.Fatalf("intermediate ACP step should not render 0 → 0: %q", tt.Texts())
	}
}
