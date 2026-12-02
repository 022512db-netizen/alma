package turns

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/provider"
)

func runawayDeltas(id, text string) []provider.StreamPart {
	var out []provider.StreamPart
	for i := 0; i < len(text); i += 100 {
		out = append(out, provider.StreamPart{Type: provider.StreamToolInputDelta, ID: id, Delta: text[i:min(i+100, len(text))]})
	}
	return out
}

func TestRepeatingUnit(t *testing.T) {
	if u := repeatingUnit([]rune("xxxxxxxxxx" + strings.Repeat("time ", runawayWindow/5+1))); u != "time " {
		t.Fatalf("unit = %q", u)
	}
	if u := repeatingUnit([]rune("import time\n" + strings.Repeat("time.sleep(1)\n", 2000))); len(u) != len("time.sleep(1)\n") {
		t.Fatalf("unit = %q", u)
	}
	var code []string
	for i := range 3000 {
		code = append(code, fmt.Sprintf("print(\"line %d\", %d)", i, i*7%13))
	}
	if u := repeatingUnit([]rune(strings.Join(code, "\n"))); u != "" {
		t.Fatalf("real code taken for a runaway: %q", u)
	}
	if u := repeatingUnit([]rune(strings.Repeat("time", runawayWindow/4-1))); u != "" {
		t.Fatalf("less than a window: %q", u)
	}
}

func TestReadableUnit(t *testing.T) {
	for in, want := range map[string]string{"e tim": "time ", "sleep(1)\ntime.": "time.sleep(1)\n", "(1)\ntime.sleep": "time.sleep(1)\n", "b,a": "ab,", "ab": "ab"} {
		if got := readableUnit(in); got != want {
			t.Errorf("readableUnit(%q) = %q, want %q", in, got, want)
		}
	}
}

// Node: runaway-tool-input.test.ts.
func TestStopRunawayToolInput(t *testing.T) {
	parts := []provider.StreamPart{{Type: provider.StreamToolInputStart, ID: "call_1"}}
	parts = append(parts, runawayDeltas("call_1", `{"code":"import time\n`+strings.Repeat("time ", 10_000))...)
	parts = append(parts, provider.StreamPart{Type: provider.StreamToolInputEnd, ID: "call_1"}, provider.StreamPart{Type: provider.StreamFinish})
	read := 0
	src := func(yield func(provider.StreamPart) bool) {
		for _, p := range parts {
			read++
			if !yield(p) {
				return
			}
		}
	}
	out := slices.Collect(stopRunawayToolInput(src))
	if len(out) >= len(parts) || read != len(out) {
		t.Fatalf("passed %d of %d, read %d", len(out), len(parts), read)
	}
	sent := 0
	for _, p := range out {
		if p.Type == provider.StreamToolInputEnd || p.Type == provider.StreamFinish {
			t.Fatalf("the call was closed: %s", p.Type)
		}
		sent += len(p.Delta)
	}
	if sent >= runawayWindow+2048 {
		t.Fatalf("sent %d", sent)
	}
	if u := takeRunawayToolInput("call_1"); u != "time " {
		t.Fatalf("unit = %q", u)
	}
	if u := takeRunawayToolInput("call_1"); u != "" {
		t.Fatalf("taken twice: %q", u)
	}

	var code []string
	for i := range 3000 {
		code = append(code, fmt.Sprintf("x%d = %d", i, i))
	}
	ok := []provider.StreamPart{{Type: provider.StreamTextDelta, ID: "t", Delta: strings.Repeat("ok ", 10_000)}, {Type: provider.StreamToolInputStart, ID: "call_2"}}
	ok = append(ok, runawayDeltas("call_2", strings.Join(code, "\n"))...)
	ok = append(ok, provider.StreamPart{Type: provider.StreamToolInputEnd, ID: "call_2"}, provider.StreamPart{Type: provider.StreamFinish})
	if got := slices.Collect(stopRunawayToolInput(slices.Values(ok))); len(got) != len(ok) {
		t.Fatalf("real code cut: %d of %d", len(got), len(ok))
	}

	streamed := []ai.UIMessagePart{{Type: "step-start"}, {Type: "tool-run_script", State: ai.ToolStateInputStreaming, ToolCallID: "call_3"}}
	if findCutOffToolInput(streamed) != "run_script" || findCutOffToolCallID(streamed) != "call_3" {
		t.Fatal("the stopped call is not the cut-off one")
	}
	if !strings.Contains(runawayNudge("run_script", "time "), `"time "`) {
		t.Fatal(runawayNudge("run_script", "time "))
	}
}
