package turns

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/compaction"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// testdata/c5_ui_fixture.json is Node's compactContext / fallbackCompaction
// (electron/context-compactor.ts, streamText mocked, Date.now pinned to
// 1767225600000, archive off) on the scenarios below: what each summariser
// call got and what it returned. Go must give the same calls and, rebuilt as
// Node rebuilds a UICompactResult, the same result.
func TestUICompactionMatchesNode(t *testing.T) {
	raw, err := os.ReadFile("testdata/c5_ui_fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	fx, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	defer func(f func() time.Time) { uiNow = f }(uiNow)
	uiNow = func() time.Time { return time.UnixMilli(1767225600000) }
	for _, sv := range fx.([]any) {
		sc := sv.(*jsonx.Object)
		name := jsonx.ToString(sc.Val("name"))
		t.Run(name, func(t *testing.T) {
			msgs := sc.Val("messages").([]any)
			in := &UICompactInput{
				Messages: msgs, SystemPrompt: jsonx.ToString(sc.Val("systemPrompt")), Target: 100000,
				KeepTurns: jsonx.ToNumber(sc.Val("keep")), LogPrefix: "[AutoCompact]",
			}
			if v, ok := sc.Get("target"); ok {
				in.Target = jsonx.ToNumber(v)
			}
			var res *UICompactResult
			m := &summaryModel{}
			for _, rv := range sc.Val("replies").([]any) {
				r := rv.(*jsonx.Object)
				if e, ok := r.Get("error"); ok {
					m.replies = append(m.replies, summaryReply{err: errors.New(jsonx.ToString(e))})
				} else {
					m.replies = append(m.replies, summaryReply{text: jsonx.ToString(r.Val("text")), finish: "stop"})
				}
			}
			if len(m.replies) == 0 {
				m.replies = []summaryReply{{err: errors.New("no reply scripted")}}
			}
			if sc.Val("fallback") == true {
				fb, err := planUIFallback(in, in.KeepTurns)
				if err != nil {
					t.Fatal(err)
				}
				res = fb.run()
			} else {
				pl, err := planUICompaction(in)
				if err != nil {
					t.Fatal(err)
				}
				res = pl.run(context.Background(), func(ctx context.Context, req compaction.Request) (string, error) {
					return generateSummaryText(ctx, m, req)
				})
			}

			prompts := sc.Val("prompts").([]any)
			if sc.Val("fallback") == true {
				m.calls = nil
			}
			if len(m.calls) != len(prompts) {
				t.Fatalf("%d summariser calls, Node made %d", len(m.calls), len(prompts))
			}
			for i, pv := range prompts {
				p := pv.(*jsonx.Object)
				system, user := promptText(m.calls[i])
				if system != jsonx.ToString(p.Val("instructions")) {
					t.Errorf("call %d instructions differ:\n go   %q\n node %q", i, system, p.Val("instructions"))
				}
				if user != jsonx.ToString(p.Val("prompt")) {
					t.Errorf("call %d prompt differs:\n go   %q\n node %q", i, user, p.Val("prompt"))
				}
			}

			want := sc.Val("result").(*jsonx.Object)
			got := rebuildUIResult(t, res, msgs)
			for _, k := range want.Keys() {
				w := jsonx.MarshalString(want.Val(k))
				g := jsonx.MarshalString(got.Val(k))
				if w != g {
					t.Errorf("%s differs:\n go   %s\n node %s", k, g, w)
				}
			}
			for _, k := range got.Keys() {
				if !want.Has(k) {
					t.Errorf("go has %s, node does not", k)
				}
			}
		})
	}
}

// rebuildUIResult is electron/server.ts goCompactTurnStart's rebuild.
func rebuildUIResult(t *testing.T, res *UICompactResult, msgs []any) *jsonx.Object {
	t.Helper()
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsonx.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	o := v.(*jsonx.Object)
	var compacted []any
	for _, h := range o.Val("head").([]any) {
		compacted = append(compacted, h)
	}
	if res.Keep.TurnUser != nil {
		compacted = append(compacted, msgs[*res.Keep.TurnUser])
	}
	if s := res.Keep.Split; s != nil {
		cut := msgs[s.Index].(*jsonx.Object).Clone()
		cut.Set("parts", cut.Val("parts").([]any)[s.FromPart:])
		compacted = append(compacted, cut)
	}
	compacted = append(compacted, msgs[res.Keep.From:]...)
	out := jsonx.NewObject()
	out.Set("summary", res.Summary)
	if compacted == nil {
		compacted = []any{}
	}
	out.Set("compactedMessages", compacted)
	if res.HasSummaryMessage {
		out.Set("summaryMessage", compacted[0])
	}
	for _, k := range []string{"originalTokenCount", "compactedTokenCount", "compactedMessageCount", "compactedMessageIds", "partialCompactions", "success", "error"} {
		if val, ok := o.Get(k); ok {
			out.Set(k, val)
		}
	}
	return out
}

func TestTurnStartOutcome(t *testing.T) {
	fbIn := &UICompactInput{Messages: c4Msgs(t, `[
		{"id":"u0","role":"user","parts":[{"type":"text","text":"one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one one"}]},
		{"id":"a0","role":"assistant","parts":[{"type":"text","text":"reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply reply"}]},
		{"id":"u1","role":"user","parts":[{"type":"text","text":"two"}]}
	]`), KeepTurns: 1}
	fb, err := planUIFallback(fbIn, 1)
	if err != nil {
		t.Fatal(err)
	}
	ok := &UICompactResult{Success: true, CompactedMessageCount: 2, OriginalTokenCount: 100, CompactedTokenCount: 40}
	if turnStartOutcome(ok, fb) != ok {
		t.Fatal("an effective summary is kept")
	}
	failed := &UICompactResult{Success: false, OriginalTokenCount: 100, CompactedTokenCount: 100}
	if turnStartOutcome(failed, fb) != failed {
		t.Fatal("a failure is returned as it is")
	}
	none := &UICompactResult{Success: true}
	if turnStartOutcome(none, fb) != none {
		t.Fatal("nothing compacted is returned as it is")
	}
	ineffective := &UICompactResult{Success: true, CompactedMessageCount: 2, OriginalTokenCount: 100, CompactedTokenCount: 120}
	em := turnStartOutcome(ineffective, fb)
	if em == nil || em == ineffective || em.CompactedMessageCount != 2 || em.CompactedTokenCount >= em.OriginalTokenCount {
		t.Fatalf("an ineffective summary falls back to the truncation: %+v", em)
	}
	single := &UICompactInput{Messages: c4Msgs(t, `[{"id":"u0","role":"user","parts":[{"type":"text","text":"only"}]}]`), KeepTurns: 1}
	fb, _ = planUIFallback(single, 1)
	if got := turnStartOutcome(ineffective, fb); got != nil {
		t.Fatalf("no reduction possible is null: %+v", got)
	}
}

func TestCompactTurnStartRefuses(t *testing.T) {
	r := &Runner{}
	if _, ok := r.CompactTurnStart("t", json.RawMessage(`{}`)); ok {
		t.Fatal("a runner without a model factory refuses")
	}
	t.Setenv("ALMA_NODE_COMPACT_TURNSTART", "1")
	if _, ok := r.CompactTurnStart("t", json.RawMessage(`{}`)); ok {
		t.Fatal("kill switch")
	}
}
