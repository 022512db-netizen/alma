package turns

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func TestFormatGenerationErrorNode(t *testing.T) {
	t.Setenv("ALMA_NODE_TURN_ERROR_DETAIL", "")
	for _, c := range formatErrorNodeCases {
		t.Run(c.name, func(t *testing.T) {
			var e nodebridge.TurnError
			if err := json.Unmarshal([]byte(c.wire), &e); err != nil {
				t.Fatal(err)
			}
			text := formatCapturedError(&e)
			if got := jsonx.MarshalString(text.Value()); got != c.text {
				t.Fatalf("text\n got %s\nwant %s", got, c.text)
			}
			if got := jsonx.MarshalString(failureNoticeText("cron", text).Value()); got != c.notice {
				t.Fatalf("notice\n got %s\nwant %s", got, c.notice)
			}
		})
	}
}

func TestFormatGenerationErrorLastErrorDetail(t *testing.T) {
	t.Setenv("ALMA_NODE_TURN_ERROR_DETAIL", "1")
	e := &nodebridge.TurnError{Message: "outer", Name: "RetryError", LastError: &nodebridge.TurnError{Message: "inner", StatusCode: 500}}
	want := "RetryError: outer\nRetryError: outer\nlastError: {\n  \"message\": \"inner\",\n  \"statusCode\": 500\n}"
	if got := formatGenerationError(e).String(); got != want {
		t.Fatalf("%q", got)
	}
}

func TestJS16Value(t *testing.T) {
	// jsSliceValue's literal (a lone high surrogate) reads back as its units.
	v := jsSliceValue("a\"\n😀", 4)
	s := valueJS16(v)
	if len(s) != 4 || s[0] != 'a' || s[1] != '"' || s[2] != '\n' || s[3] != 0xD83D {
		t.Fatalf("%x", []uint16(s))
	}
	if got := jsonx.MarshalString(s.Value()); got != `"a\"\n\ud83d"` {
		t.Fatal(got)
	}
	if got := s.slice(3).Value(); got != "a\"\n" {
		t.Fatalf("%#v", got)
	}
	if got := valueJS16("x😀").Value(); got != "x😀" {
		t.Fatalf("%#v", got)
	}
	if hasLone(u16("😀")) || !hasLone(js16{0xDE00}) {
		t.Fatal("hasLone")
	}
	if got := u16("\u3000" + string(rune(0xfeff)) + " a \u00a0").trim().String(); got != "a" {
		t.Fatalf("%q", got)
	}
}

func TestIsAutomatedFailureNoticeSource(t *testing.T) {
	for src, want := range map[string]bool{"cron": true, "background-resume": true, "steering-followup": true, "team": true,
		"heartbeat": false, "recovery": false, "": false, "chat": false} {
		if isAutomatedFailureNoticeSource(src) != want {
			t.Fatal(src)
		}
	}
	if got := failureNoticeText("team", u16(" \n ")).String(); got != "⚠️ Generation failed (team): Generation failed" {
		t.Fatal(got)
	}
}

type noticeCall struct{ thread, uiID, text string }

// failureNoticeTurn is localFinishTurn with a recording FailureNotice that
// also logs "notice" among the broadcasts, for their order.
func failureNoticeTurn(t *testing.T, source string) (*turn, *recThreads, *recRearview, *[]noticeCall) {
	tr, th, rv, _, _ := localFinishTurn(t)
	tr.p.GoEntered = &nodebridge.TurnEnteredFacts{Model: "p:m", Source: source, HasSource: true}
	var calls []noticeCall
	tr.r.FailureNotice = func(ctx context.Context, threadID, uiID string, text any) bool {
		calls = append(calls, noticeCall{threadID, uiID, jsonx.MarshalString(text)})
		_ = th.Broadcast(ctx, "notice", json.RawMessage(`{}`), nil)
		return true
	}
	return tr, th, rv, &calls
}

func TestLocalErrorEndFailureNotice(t *testing.T) {
	ctx := context.Background()
	for _, src := range []string{"cron", "team", "background-resume", "steering-followup"} {
		tr, _, _, _ := failureNoticeTurn(t, src)
		resp, _ := (localBridge{tr}).TurnFinish(ctx, nodebridge.TurnFinishRequest{Error: &nodebridge.TurnError{Name: "Error", Message: "  boom  "}})
		if resp.EndState == "" || tr.localNotice == nil {
			t.Fatal(src, resp)
		}
		if got := tr.localNotice.String(); got != "⚠️ Generation failed ("+src+"): boom" {
			t.Fatal(got)
		}
		// The next finish of the turn starts clean.
		_, _ = (localBridge{tr}).TurnFinish(ctx, nodebridge.TurnFinishRequest{Error: &nodebridge.TurnError{Name: "AbortError", Message: "aborted"}})
		if tr.localNotice != nil {
			t.Fatal("kept", src)
		}
	}
	for _, src := range []string{"chat", "heartbeat", "recovery"} {
		tr, _, _, _ := failureNoticeTurn(t, src)
		_, _ = (localBridge{tr}).TurnFinish(ctx, nodebridge.TurnFinishRequest{Error: &nodebridge.TurnError{Name: "Error", Message: "boom"}})
		if tr.localNotice != nil {
			t.Fatal("no notice for", src)
		}
	}
}

func TestWriteFailureNotice(t *testing.T) {
	tr, th, rv, calls := failureNoticeTurn(t, "cron")
	tr.writeFailureNotice(context.Background(), failureNoticeText("cron", u16("boom")))
	if len(*calls) != 1 || (*calls)[0].thread != "th" || !strings.HasPrefix((*calls)[0].uiID, "genfail-") ||
		(*calls)[0].text != `"⚠️ Generation failed (cron): boom"` {
		t.Fatalf("%+v", *calls)
	}
	if th.types() != "notice" || len(rv.calls) != 1 || rv.calls[0] != "end turn:th !" {
		t.Fatal(th.types(), rv.calls)
	}
	// Not written: no rearview end.
	tr.r.FailureNotice = func(context.Context, string, string, any) bool { return false }
	tr.writeFailureNotice(context.Background(), u16("x"))
	if len(rv.calls) != 1 {
		t.Fatal(rv.calls)
	}
	tr.r.FailureNotice = nil
	tr.writeFailureNotice(context.Background(), u16("x")) // a gap, no panic
}

func TestLocalFinishCapturedNotice(t *testing.T) {
	tr, th, _, calls := failureNoticeTurn(t, "cron")
	tr.p.GoEntered.CronRunID, tr.p.GoEntered.HasCronRunID = "r1", true
	reason := "error"
	o := &nodebridge.TurnOutcome{MessageStorageID: "th--a", TotalUsage: usageJSON(10), TurnEndReason: &reason,
		AllSteps: json.RawMessage(`[{"finishReason":"error"}]`)}
	resp, err := (localBridge{tr}).TurnFinish(context.Background(), nodebridge.TurnFinishRequest{Outcome: o,
		CapturedError: &nodebridge.TurnError{Name: "AI_APICallError", Message: "Overloaded", StatusCode: 529}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.EndState == "" || len(resp.GenerationError) > 0 {
		t.Fatalf("%+v", resp)
	}
	var g *jsonx.Object
	th.mu.Lock()
	for _, s := range th.sent {
		if s.typ == "generation_error" {
			v, _ := jsonx.Parse([]byte(s.data))
			g, _ = jsonx.AsObject(v)
		}
	}
	th.mu.Unlock()
	if g == nil || g.Val("error") != "AI_APICallError: Overloaded\nAI_APICallError: Overloaded\nstatusCode: 529" ||
		g.Val("cronRunId") != "r1" || g.Val("source") != "cron" || g.Val("model") != "p:m" {
		t.Fatal(th.sent)
	}
	for _, k := range []string{"providerId", "details"} {
		if _, has := g.Get(k); has {
			t.Fatal("captured: no", k)
		}
	}
	if ty := th.types(); !strings.Contains(ty, "generation_error,notice") {
		t.Fatal(ty)
	}
	if len(*calls) != 1 || !strings.Contains((*calls)[0].text, "(cron): AI_APICallError: Overloaded") {
		t.Fatalf("%+v", *calls)
	}
}
