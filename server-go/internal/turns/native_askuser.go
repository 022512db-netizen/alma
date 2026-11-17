package turns

// AskUserQuestion in a Go turn: askUserQuestion.ts on the Go server's
// dispatcher (internal/userquestion), which shows the card to the native app
// and the phones and waits for the answer.

import (
	"context"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/userquestion"
)

// askUserItems is askUserQuestion.ts's items from zod's parsed input; ok is
// false for what Go does not reproduce (a "__proto__" question, which the
// answers record cannot hold as a key).
func askUserItems(in *jsjson.Object) (questions []string, multi []bool, items []any, ok bool) {
	list, _ := in.Get("questions")
	qs, isList := list.([]any)
	if !isList || len(qs) == 0 {
		return nil, nil, nil, false
	}
	for _, v := range qs {
		q, isObj := v.(*jsjson.Object)
		if !isObj {
			return nil, nil, nil, false
		}
		text := q.GetString("question")
		if text == "__proto__" {
			return nil, nil, nil, false
		}
		ms, _ := q.Get("multiSelect")
		isMulti := ms == true
		it := jsonx.NewObject()
		it.Set("header", q.GetString("header"))
		it.Set("question", text)
		it.Set("multiSelect", isMulti)
		it.Set("allowCustomAnswer", true)
		opts := []any{}
		if ov, _ := q.Get("options"); ov != nil {
			ol, _ := ov.([]any)
			for _, o := range ol {
				oo, isObj := o.(*jsjson.Object)
				if !isObj {
					return nil, nil, nil, false
				}
				opt := jsonx.NewObject()
				opt.Set("label", oo.GetString("label"))
				if d := oo.GetString("description"); d != "" {
					opt.Set("description", d)
				}
				opts = append(opts, opt)
			}
		}
		it.Set("options", opts)
		questions = append(questions, text)
		multi = append(multi, isMulti)
		items = append(items, it)
	}
	return questions, multi, items, true
}

// askUserRun asks and builds the tool's output.
func askUserRun(ctx context.Context, d *userquestion.Dispatcher, cfg *nodebridge.TurnNativeAskUser, threadID, toolCallID string, questions []string, multi []bool, items []any) (any, error) {
	md := jsonx.NewObject()
	if cfg.Source != nil {
		md.Set("source", *cfg.Source)
	}
	md.Set("isSubagent", false)
	if toolCallID != "" {
		md.Set("toolCallId", toolCallID)
	}
	res := d.Request(ctx, userquestion.Input{Source: "claude", Questions: items, ThreadID: threadID, Metadata: md})
	if res.Action != "accept" {
		msg := "The user skipped the question(s) without choosing an answer."
		switch {
		case res.Reason == "no-window":
			msg = "No interactive window was available to ask the user; proceed using your best judgment."
		case res.Action == "cancel":
			msg = "The user dismissed the question without answering."
		}
		return jsjson.Obj("answers", jsjson.NewObject(), "skipped", true, "message", msg), nil
	}
	answers := jsjson.NewObject()
	n := 0
	for i, q := range questions {
		if i >= len(res.Answers) {
			break
		}
		a, ok := jsonx.AsObject(res.Answers[i])
		if !ok {
			continue
		}
		var sel []string
		if l, ok := a.Val("selected").([]any); ok {
			for _, s := range l {
				if str, ok := s.(string); ok {
					sel = append(sel, str)
				}
			}
		}
		value := ""
		if c, ok := a.Val("custom").(string); ok {
			value = jsTrim(c)
		}
		if value == "" {
			if multi[i] {
				value = strings.Join(sel, ", ")
			} else if len(sel) > 0 {
				value = sel[0]
			}
		}
		if value != "" {
			if _, had := answers.Get(q); !had {
				n++
			}
			answers.Set(q, value)
		}
	}
	if n > 0 {
		return jsjson.Obj("answers", answers, "skipped", false, "message", "The user answered."), nil
	}
	return jsjson.Obj("answers", answers, "skipped", true, "message", "The user left the question(s) blank."), nil
}
