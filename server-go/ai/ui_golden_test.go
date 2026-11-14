package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/internal/golden"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/openai"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

type uiReadOpts struct {
	Message          *ai.UIMessage `json:"message"`
	TerminateOnError bool          `json:"terminateOnError"`
}

type uiStreamOpts struct {
	SendReasoning     *bool          `json:"sendReasoning"`
	SendSources       bool           `json:"sendSources"`
	SendStart         *bool          `json:"sendStart"`
	SendFinish        *bool          `json:"sendFinish"`
	OnErrorText       bool           `json:"onErrorText"`
	MessageMetadata   bool           `json:"messageMetadata"`
	GenerateMessageID bool           `json:"generateMessageId"`
	OriginalMessages  []ai.UIMessage `json:"originalMessages"`
}

func chunkSeq(chunks []ai.UIMessageChunk, streamErr string) iter.Seq2[ai.UIMessageChunk, error] {
	return func(yield func(ai.UIMessageChunk, error) bool) {
		for _, c := range chunks {
			if !yield(c, nil) {
				return
			}
		}
		if streamErr != "" {
			yield(ai.UIMessageChunk{}, errors.New(streamErr))
		}
	}
}

// uiRead mirrors ui.mjs read: snapshots, onError calls and the terminal error.
func uiRead(g *jsjson.Object, stream iter.Seq2[ai.UIMessageChunk, error], ro uiReadOpts) []ai.UIMessage {
	snaps := []ai.UIMessage{}
	readErrs := []any{}
	for m, err := range ai.ReadUIMessageStream(ai.ReadUIMessageStreamOptions{
		Message:          ro.Message,
		Stream:           stream,
		TerminateOnError: ro.TerminateOnError,
		OnError:          func(err error) { readErrs = append(readErrs, golden.ErrorJSON(err)) },
	}) {
		if err != nil {
			g.Set("readError", golden.ErrorJSON(err))
			continue
		}
		snaps = append(snaps, m)
	}
	g.Set("snapshots", snaps)
	g.Set("readErrors", readErrs)
	return snaps
}

func uiMetadata(p ai.StreamPart) any {
	switch p.Type {
	case "start":
		return jsjson.Obj("kind", "start")
	case "finish-step":
		return jsjson.Obj("kind", "step")
	case "finish":
		return jsjson.Obj("kind", "finish", "reason", p.FinishReason)
	}
	return nil
}

func uiEndJSON(e ai.UIMessageStreamOnEndEvent) *jsjson.Object {
	o := jsjson.Obj("isAborted", e.IsAborted, "isContinuation", e.IsContinuation,
		"responseMessage", e.ResponseMessage, "messages", e.Messages)
	if e.FinishReason != "" {
		o.Set("finishReason", e.FinishReason)
	}
	return o
}

func runUIStream(t *testing.T, c golden.Case, g *jsjson.Object) {
	fetch, rec := golden.Serve(t, c)
	key := "sk-test"
	modelID := c.String("modelId")
	if modelID == "" {
		modelID = "gpt-4o"
	}
	p := openai.New(openai.Settings{APIKey: &key, Fetch: fetch,
		Getenv: func(string) (string, bool) { return "", false }})
	var model provider.LanguageModel
	if c.String("api") == "responses" {
		// source ids come from the provider's own generateId.
		srcn := 0
		model = openai.NewResponsesModel(modelID, openai.Config{
			Provider: "openai.responses",
			URL:      func(_, path string) string { return "https://api.openai.com/v1" + path },
			Headers: func() map[string]string {
				return providerutils.WithUserAgentSuffix(map[string]string{"Authorization": "Bearer " + key},
					"ai-sdk/openai/"+openai.Version)
			},
			Fetch:          fetch,
			FileIDPrefixes: []string{"file-"},
			GenerateID:     func() string { srcn++; return fmt.Sprintf("src-%d", srcn-1) },
		})
	} else {
		model = p.Chat(modelID)
	}
	tools := coreTools(t, c)
	opts := ai.StreamTextOptions{Model: model, Tools: tools, OnError: func(any) {}}
	if s := c.String("prompt"); s != "" {
		opts.Prompt = &s
	}
	if s := c.String("system"); s != "" {
		opts.System = ai.InstructionsText(s)
	}
	c.Field("messages", &opts.Messages)
	var n int
	if c.Field("stopWhen", &n) {
		opts.StopWhen = []ai.StopCondition{ai.StepCountIs(n)}
	}
	var mr int
	if c.Field("maxRetries", &mr) {
		opts.MaxRetries = &mr
	}
	c.Field("providerOptions", &opts.ProviderOptions)
	n2 := 0
	opts.Internal = ai.Internal{
		GenerateID:     func() string { n2++; return fmt.Sprintf("id-%d", n2-1) },
		GenerateCallID: func() string { return "call-test" },
	}

	var ui uiStreamOpts
	c.Field("ui", &ui)
	uo := ai.UIMessageStreamOptions{
		Tools:            tools,
		SendReasoning:    ui.SendReasoning,
		SendSources:      ui.SendSources,
		SendStart:        ui.SendStart,
		SendFinish:       ui.SendFinish,
		OriginalMessages: ui.OriginalMessages,
		OnFinish:         func(e ai.UIMessageStreamOnEndEvent) { g.Set("end", uiEndJSON(e)) },
	}
	if ui.OnErrorText {
		uo.OnError = func(e any) string {
			if err, ok := e.(error); ok {
				return "ERR: " + err.Error()
			}
			return "ERR: " + provider.GetErrorMessage(e)
		}
	}
	if ui.MessageMetadata {
		uo.MessageMetadata = uiMetadata
	}
	if ui.GenerateMessageID {
		uo.GenerateMessageID = func() string { return "msg-gen" }
	}

	r := ai.StreamText(context.Background(), opts)
	var chunks []ai.UIMessageChunk
	for ch, err := range ai.ToUIMessageStream(r.Stream(), uo) {
		if err != nil {
			t.Fatalf("ui stream error: %v", err)
		}
		chunks = append(chunks, ch)
	}

	var sse strings.Builder
	for s, err := range ai.UIMessageStreamToSSE(chunkSeq(chunks, "")) {
		if err != nil {
			t.Fatal(err)
		}
		sse.WriteString(s)
	}
	g.Set("sse", sse.String())

	// The SSE text parses back to the same chunks.
	var back []ai.UIMessageChunk
	for ch, err := range ai.ParseUIMessageStream(strings.NewReader(sse.String())) {
		if err != nil {
			t.Fatalf("parse sse: %v", err)
		}
		back = append(back, ch)
	}
	if len(back) != len(chunks) {
		t.Errorf("parsed %d chunks from SSE, want %d", len(back), len(chunks))
	} else {
		for i := range back {
			a, _ := jsjson.Marshal(back[i])
			b, _ := jsjson.Marshal(chunks[i])
			if string(a) != string(b) {
				t.Errorf("sse round trip chunk %d:\n got %s\nwant %s", i, a, b)
			}
		}
	}

	var ro uiReadOpts
	c.Field("read", &ro)
	snaps := uiRead(g, chunkSeq(chunks, ""), ro)
	if len(snaps) > 0 {
		last := snaps[len(snaps)-1]
		msgs := []ai.UIMessage{}
		for _, m := range ui.OriginalMessages {
			if m.ID != last.ID {
				msgs = append(msgs, m)
			}
		}
		msgs = append(msgs, last)
		mm, err := ai.ConvertToModelMessages(msgs, &ai.ConvertToModelMessagesOptions{Tools: tools})
		if err != nil {
			g.Set("convertError", golden.ErrorJSON(err))
		} else {
			g.Set("converted", mm)
		}
	}
	g.Set("requests", rec.Requests)
}

func TestUIGolden(t *testing.T) {
	for _, c := range golden.Load(t, "ui") {
		t.Run(c.Name, func(t *testing.T) {
			g := jsjson.Obj()
			switch c.Mode {
			case "chunks":
				var chunks []ai.UIMessageChunk
				c.Field("chunks", &chunks)
				var ro uiReadOpts
				c.Field("read", &ro)
				uiRead(g, chunkSeq(chunks, c.String("streamError")), ro)
			case "convert":
				var msgs []ai.UIMessage
				c.Field("messages", &msgs)
				var ignore, convData bool
				c.Field("ignoreIncompleteToolCalls", &ignore)
				c.Field("convertDataPart", &convData)
				o := &ai.ConvertToModelMessagesOptions{Tools: coreTools(t, c), IgnoreIncompleteToolCalls: ignore}
				if convData {
					o.ConvertDataPart = func(p ai.UIMessagePart) *ai.ModelPart {
						if p.Type == "data-skip" {
							return nil
						}
						return &ai.ModelPart{Type: "text", Text: jsjson.MarshalString(p.Data)}
					}
				}
				mm, err := ai.ConvertToModelMessages(msgs, o)
				if err != nil {
					g.Set("error", golden.ErrorJSON(err))
				} else {
					g.Set("result", mm)
				}
			default:
				runUIStream(t, c, g)
			}
			b, err := jsjson.Marshal(g)
			if err != nil {
				t.Fatal(err)
			}
			v, err := jsjson.Decode(b)
			if err != nil {
				t.Fatal(err)
			}
			golden.Compare(t, "ui", c.Name, strip(v))
		})
	}
}

// TestUIMessageJSONRoundTrip checks that every UI message in the ui cases
// survives unmarshal -> marshal unchanged (key order aside).
func TestUIMessageJSONRoundTrip(t *testing.T) {
	for _, c := range golden.Load(t, "ui") {
		var raw []json.RawMessage
		if !c.Field("messages", &raw) {
			continue
		}
		for i, r := range raw {
			var m ai.UIMessage
			if err := json.Unmarshal(r, &m); err != nil {
				t.Fatalf("%s[%d]: %v", c.Name, i, err)
			}
			b, err := jsjson.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if d := golden.Diff(r, b); d != "" {
				t.Errorf("%s[%d]:\n%s", c.Name, i, d)
			}
		}
	}
}
