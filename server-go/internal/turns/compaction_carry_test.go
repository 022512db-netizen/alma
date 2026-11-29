package turns

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// 2026-11-29: a short answer ("先测试 1") to the options a long agentic turn
// ended with lost them to the pre-send compaction; the reply's last step stays.
func TestCarryOverReplyKeepsAnsweredOptions(t *testing.T) {
	var steps []string
	for n := 0; n < 40; n++ {
		steps = append(steps, `{"type":"step-start"}`,
			fmt.Sprintf(`{"type":"tool-bash","toolCallId":"call-%d","state":"output-available","input":{"cmd":"c"},"output":"%s"}`, n, strings.Repeat("r", 400)))
	}
	steps = append(steps, `{"type":"step-start"}`, `{"type":"text","text":"1. OTA unpack 2. fastboot - which one?"}`)
	raw := `[{"id":"u0","role":"user","parts":[{"type":"text","text":"earlier"}]},
{"id":"a0","role":"assistant","parts":[{"type":"text","text":"ok"}]},
{"id":"u1","role":"user","parts":[{"type":"text","text":"investigate"}]},
{"id":"a1","role":"assistant","parts":[` + strings.Join(steps, ",") + `]},
{"id":"u2","role":"user","parts":[{"type":"text","text":"先测试 1"}]}]`
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	pl, err := planUICompaction(&UICompactInput{Messages: v.([]any), Target: 1500, KeepTurns: 2, LogPrefix: "[t]"})
	if err != nil {
		t.Fatal(err)
	}
	if pl.nothing || pl.foldAll {
		t.Fatalf("nothing=%v foldAll=%v", pl.nothing, pl.foldAll)
	}
	if pl.keep.Split == nil || pl.keep.Split.Index != 3 || pl.keep.TurnUser != nil || pl.keep.From != 4 {
		t.Fatalf("keep = %+v", pl.keep)
	}
	if got := strings.Join(pl.ids, ","); got != "u0,a0,u1" {
		t.Fatalf("ids = %s", got)
	}
	if len(pl.partial) != 1 || pl.partial[0].MessageID != "a1" || pl.partial[0].KeepFromPart != 80 {
		t.Fatalf("partial = %+v", pl.partial)
	}
}
