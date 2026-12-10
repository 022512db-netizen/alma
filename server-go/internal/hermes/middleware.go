package hermes

// Port of hermesToolMiddleware's streaming path (@ai-sdk-tool/parser 5.1.4:
// tool-call-middleware.ts, transform-handler.ts transformParams,
// stream-handler.ts wrapStream). A model without native function calling
// gets its tools in the system prompt and writes <tool_call> JSON in its
// text; the stream parser and the bare-JSON recovery turn that back into
// tool calls.
//
// Alma only streams turns through it, with no forced toolChoice (Node keeps
// those turns), so the generate path and toolChoiceStream are not ported:
// they return an error instead of silently skipping the parser.

import (
	"context"
	"errors"
	"iter"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// ErrUnsupported is returned for calls the Go port leaves to Node.
var ErrUnsupported = errors.New("hermes: generate calls and forced toolChoice are not ported to Go")

// Wrap wraps m with the Hermes tool middleware.
func Wrap(m provider.LanguageModel) provider.LanguageModel {
	return ai.WrapLanguageModel(ai.WrapLanguageModelOptions{Model: m, Middleware: []ai.LanguageModelMiddleware{{
		WrapGenerate: func(context.Context, ai.WrapCall) (*provider.GenerateResult, error) {
			return nil, ErrUnsupported
		},
		WrapStream: func(ctx context.Context, w ai.WrapCall) (*provider.StreamResult, error) {
			return wrapStream(ctx, w.Model, w.Params)
		},
	}}})
}

// SchemaDeclaresPatternProperties reports whether a tool input schema uses
// patternProperties anywhere; such turns stay in Node.
func SchemaDeclaresPatternProperties(schema any) bool {
	v, ok := jsonValue(schema)
	return ok && schemaDeclaresPatternProperties(v)
}

// decodeTools is encodeOriginalTools + decodeOriginalTools: function tools
// only, schemas through JSON.stringify / JSON.parse, a tool whose schema
// stringifies to undefined dropped.
func decodeTools(tools []provider.Tool) []Tool {
	out := make([]Tool, 0, len(tools))
	for _, t := range tools {
		if t.Type != "function" {
			continue
		}
		if t.InputSchema == nil || jsjson.IsUndefined(t.InputSchema) {
			continue
		}
		schema, ok := jsonValue(t.InputSchema)
		if !ok {
			continue
		}
		out = append(out, Tool{Name: t.Name, InputSchema: schema})
	}
	return out
}

func functionTools(tools []provider.Tool) []provider.Tool {
	out := make([]provider.Tool, 0, len(tools))
	for _, t := range tools {
		if t.Type == "function" {
			out = append(out, t)
		}
	}
	return out
}

func droppedProviderToolWarnings(tools []provider.Tool) []provider.Warning {
	var out []provider.Warning
	for _, t := range tools {
		if t.Type == "function" {
			continue
		}
		name := t.Name
		if name == "" {
			name = t.ID
		}
		if name == "" {
			name = "unknown"
		}
		out = append(out, provider.Warning{
			Type:    "unsupported",
			Feature: "provider tool " + name,
			Details: "Prompt-based tool-call middleware only supports function tools; the provider tool was removed from the request.",
		})
	}
	return out
}

// transformParams is transformParams with placement "last".
func transformParams(params provider.CallOptions) provider.CallOptions {
	fn := functionTools(params.Tools)
	prompt := convertToolPrompt(params.Prompt)
	out := params
	out.Tools = nil
	out.ToolChoice = nil
	if params.ToolChoice != nil && params.ToolChoice.Type == "none" {
		out.Prompt = prompt
		return out
	}
	out.Prompt = buildFinalPrompt(systemPrompt(fn), prompt)
	return out
}

func shouldRewriteFinishReason(fr *provider.FinishReason) bool {
	return fr != nil && (fr.Unified == provider.FinishStop || fr.Unified == provider.FinishOther)
}

func normalizeToolCallsFinishReason(fr *provider.FinishReason) *provider.FinishReason {
	raw := fr.Raw
	if raw == "" {
		raw = fr.Unified
	}
	return &provider.FinishReason{Unified: provider.FinishToolCalls, Raw: raw}
}

func wrapStream(ctx context.Context, inner provider.LanguageModel, params provider.CallOptions) (*provider.StreamResult, error) {
	tc := params.ToolChoice
	if tc != nil && (tc.Type == "tool" || tc.Type == "required") {
		return nil, ErrUnsupported
	}
	transformed := transformParams(params)
	if tc != nil && tc.Type == "none" {
		return inner.DoStream(ctx, transformed)
	}
	tools := decodeTools(params.Tools)
	extraWarnings := droppedProviderToolWarnings(params.Tools)
	res, err := inner.DoStream(ctx, transformed)
	if err != nil || res == nil {
		return res, err
	}
	out := *res
	out.Stream = transformStream(stitchSplitToolCalls(res.Stream), tools, extraWarnings)
	return &out, nil
}

// transformStream is wrapStream's pipeline: the Hermes stream parser, the
// bare-JSON recovery, then tool-call coercion, the finish-reason rewrite and
// the dropped-provider-tool warnings.
func transformStream(upstream iter.Seq[provider.StreamPart], tools []Tool, extraWarnings []provider.Warning) iter.Seq[provider.StreamPart] {
	return func(yield func(provider.StreamPart) bool) {
		parser := &hermesStreamState{tools: tools}
		recovery := &streamJsonRecovery{tools: tools}
		seenToolCall := false
		emittedExtraWarnings := len(extraWarnings) == 0
		final := func(part provider.StreamPart) bool {
			if part.Type == provider.StreamStreamStart && len(extraWarnings) > 0 {
				emittedExtraWarnings = true
				p := part
				p.Warnings = append(append([]provider.Warning{}, part.Warnings...), extraWarnings...)
				return yield(p)
			}
			if !emittedExtraWarnings {
				emittedExtraWarnings = true
				if !yield(provider.StreamPart{Type: provider.StreamStreamStart, Warnings: extraWarnings}) {
					return false
				}
			}
			if part.Type == provider.StreamToolCall && !provider.IsTrue(part.ProviderExecuted) {
				part.Input = coerceToolCallPartInput(part.ToolName, part.Input, tools)
				seenToolCall = true
			}
			if part.Type == provider.StreamFinish && seenToolCall && shouldRewriteFinishReason(part.FinishReason) {
				part.FinishReason = normalizeToolCallsFinishReason(part.FinishReason)
			}
			return yield(part)
		}
		throughRecovery := func(parts []provider.StreamPart) bool {
			for _, p := range parts {
				for _, q := range recovery.push(p) {
					if !final(q) {
						return false
					}
				}
			}
			return true
		}
		for part := range upstream {
			if !throughRecovery(parser.push(part)) {
				return
			}
		}
		if !throughRecovery(parser.end()) {
			return
		}
		for _, q := range recovery.flush() {
			if !final(q) {
				return
			}
		}
	}
}
