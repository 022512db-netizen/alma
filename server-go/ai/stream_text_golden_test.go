package ai_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/internal/golden"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/openai"
)

type coreTool struct {
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Dynamic     bool            `json:"dynamic"`
	Execute     *struct {
		Result json.RawMessage `json:"result"`
		Throw  string          `json:"throw"`
		Delay  int             `json:"delayMs"`
	} `json:"execute"`
}

func coreTools(t *testing.T, c golden.Case) *ai.ToolSet {
	var order []string
	var raw *jsjson.Object
	if !c.Field("tools", &raw) {
		return nil
	}
	order = raw.Keys()
	ts := ai.NewToolSet()
	for _, name := range order {
		tv, _ := raw.Get(name)
		b, _ := jsjson.Marshal(tv)
		var ct coreTool
		if err := json.Unmarshal(b, &ct); err != nil {
			t.Fatal(err)
		}
		schema := any(jsjson.Obj("type", "object", "properties", jsjson.Obj()))
		if ct.InputSchema != nil {
			v, err := jsjson.Decode(ct.InputSchema)
			if err != nil {
				t.Fatal(err)
			}
			schema = v
		}
		tool := &ai.Tool{Description: ct.Description, InputSchema: ai.JSONSchema(schema)}
		if ct.Dynamic {
			tool.Type = "dynamic"
		}
		if ex := ct.Execute; ex != nil {
			tool.Execute = func(input any, _ ai.ToolExecutionOptions) (any, error) {
				time.Sleep(time.Duration(ex.Delay) * time.Millisecond)
				if ex.Throw != "" {
					return nil, fmt.Errorf("%s", ex.Throw)
				}
				if ex.Result == nil {
					return jsjson.Obj("echo", input), nil
				}
				return jsjson.Decode(ex.Result)
			}
		}
		ts.Add(name, tool)
	}
	return ts
}

// strip mirrors core.mjs strip.
func strip(v any) any {
	switch x := v.(type) {
	case []any:
		for i := range x {
			x[i] = strip(x[i])
		}
		return x
	case *jsjson.Object:
		o := jsjson.Obj()
		for _, k := range x.Keys() {
			if k == "performance" || k == "headers" {
				continue
			}
			xv, _ := x.Get(k)
			o.Set(k, strip(xv))
		}
		return o
	}
	return v
}

func errJSON(e any) any {
	if err, ok := e.(error); ok {
		return golden.ErrorJSON(err)
	}
	return e
}

func TestStreamTextGolden(t *testing.T) {
	for _, c := range golden.Load(t, "core") {
		t.Run(c.Name, func(t *testing.T) {
			fetch, rec := golden.Serve(t, c)
			key := "sk-test"
			modelID := c.String("modelId")
			if modelID == "" {
				modelID = "gpt-4o"
			}
			model := openai.New(openai.Settings{APIKey: &key, Fetch: fetch,
				Getenv: func(string) (string, bool) { return "", false }}).Chat(modelID)

			opts := ai.StreamTextOptions{Model: model, Tools: coreTools(t, c)}
			if s := c.String("prompt"); s != "" {
				opts.Prompt = &s
			}
			if s := c.String("system"); s != "" {
				opts.System = ai.InstructionsText(s)
			}
			c.Field("messages", &opts.Messages)
			var tc any
			if c.Field("toolChoice", &tc) {
				var choice ai.ToolChoice
				b, _ := json.Marshal(tc)
				if s, ok := tc.(string); ok {
					choice = ai.ToolChoice{Type: s}
				} else if err := json.Unmarshal(b, &choice); err != nil {
					t.Fatal(err)
				}
				opts.ToolChoice = &choice
			}
			c.Field("activeTools", &opts.ActiveTools)
			var n int
			if c.Field("stopWhen", &n) {
				opts.StopWhen = []ai.StopCondition{ai.StepCountIs(n)}
			}
			var mr int
			if c.Field("maxRetries", &mr) {
				opts.MaxRetries = &mr
			}
			var inc struct{ RequestBody, RequestMessages bool }
			c.Field("include", &inc)
			opts.Include = ai.Include{RequestBody: inc.RequestBody, RequestMessages: inc.RequestMessages}

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var abortAfter, seen int
			c.Field("abortAfterParts", &abortAfter)
			steps := []any{}
			errs := []any{}
			g := jsjson.Obj()
			var end *ai.EndEvent
			opts.OnChunk = func(ai.StreamPart) {
				seen++
				if abortAfter > 0 && seen == abortAfter {
					cancel()
				}
			}
			opts.OnStepFinish = func(s *ai.StepResult) { steps = append(steps, s) }
			opts.OnFinish = func(e *ai.EndEvent) { end = e }
			opts.OnError = func(e any) { errs = append(errs, errJSON(e)) }
			opts.OnAbort = func(e ai.AbortEvent) { g.Set("abort", jsjson.Obj("steps", len(e.Steps))) }
			n2 := 0
			opts.Internal = ai.Internal{
				GenerateID:     func() string { n2++; return fmt.Sprintf("id-%d", n2-1) },
				GenerateCallID: func() string { return "call-test" },
			}

			if c.String("mode") == "generate" {
				gres, err := ai.GenerateText(ctx, ai.GenerateTextOptions{Model: opts.Model, PromptOptions: opts.PromptOptions,
					Tools: opts.Tools, ToolChoice: opts.ToolChoice, StopWhen: opts.StopWhen, MaxRetries: opts.MaxRetries,
					Include: opts.Include, Internal: opts.Internal,
					OnStepFinish: opts.OnStepFinish, OnFinish: opts.OnFinish})
				g.Set("steps", steps)
				g.Set("errors", errs)
				g.Set("parts", []any{})
				if end != nil {
					g.Set("end", end)
				}
				if err != nil {
					g.Set("rejection", errJSON(err))
				} else {
					g.Set("text", gres.Text())
					g.Set("totalUsage", gres.TotalUsage)
				}
				g.Set("requests", rec.Requests)
				compareCore(t, c.Name, g)
				return
			}
			r := ai.StreamText(ctx, opts)
			parts := []any{}
			for p := range r.FullStream() {
				parts = append(parts, p)
			}
			g.Set("parts", parts)
			g.Set("steps", steps)
			g.Set("errors", errs)
			if end != nil {
				g.Set("end", end)
			}
			if text, err := r.Text(); err != nil {
				g.Set("rejection", errJSON(err))
			} else {
				g.Set("text", text)
			}
			g.Set("requests", rec.Requests)

			compareCore(t, c.Name, g)
		})
	}
}

func compareCore(t *testing.T, name string, g *jsjson.Object) {
	b, err := jsjson.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsjson.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	golden.Compare(t, "core", name, strip(v))
}

