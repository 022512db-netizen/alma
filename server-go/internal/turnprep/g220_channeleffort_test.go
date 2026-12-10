package turnprep

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// G220: channelReasoningEffort over the stored settings.
func TestG220ChannelEffort(t *testing.T) {
	st := func(s string) *jsonx.Object {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		return o
	}
	all := st(`{"telegram":{"reasoningEffort":"high"},"discord":{"reasoningEffort":"bogus"},"weixin":{"reasoningEffort":""},"feishu":{"reasoningEffort":"ultra"},"raft":[1]}`)
	for _, c := range []struct {
		source string
		want   any
	}{
		{"telegram", "high"},
		{"telegram-group", "high"},
		{"discord", nil},
		{"weixin", nil},
		{"feishu", "ultra"},
		{"lark", nil},
		{"raft", nil},
		{"cron", nil},
		{"", nil},
	} {
		if got := ChannelEffort(c.source, all); got != c.want {
			t.Errorf("%s: %v, want %v", c.source, got, c.want)
		}
	}
	if ChannelEffort("telegram", nil) != nil || ChannelEffort("telegram", st(`{"telegram":null}`)) != nil || ChannelEffort("telegram", st(`{"telegram":{"reasoningEffort":3}}`)) != nil {
		t.Error("unset")
	}
}

// G220: an idle channel send's turn_prompt channel section is built
// (turnChannelGoBody), Node's frame body.
func TestG220ChannelBody(t *testing.T) {
	e := EnteredSend{Model: "p:m", Facts: nodebridge.TurnEnteredFacts{Source: "telegram-group", HasSource: true}}
	b := PromptBodies(e, BodyInputs{ThreadID: "t", Workspace: &WorkspaceInputs{}, Sections: map[string]bool{"prompt": true}})
	if o := CompareBody("t", "channel", b["channel"], bodyObj(t, `{"source":"telegram-group"}`)); !o.Agrees {
		t.Fatalf("channel: %+v", o)
	}
	e.Facts.Source = "cron"
	if b := PromptBodies(e, BodyInputs{ThreadID: "t", Workspace: &WorkspaceInputs{}}); !b["channel"].Absent {
		t.Fatalf("cron channel: %+v", b["channel"])
	}
}
