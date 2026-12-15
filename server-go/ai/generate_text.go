package ai

import (
	"context"
	"fmt"
	"time"

	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// GenerateTextOptions are the generateText options.
type GenerateTextOptions struct {
	Model provider.LanguageModel
	PromptOptions
	CallSettings

	Tools       *ToolSet
	ToolChoice  *ToolChoice
	ActiveTools []string
	ToolOrder   []string

	MaxRetries      *int
	Headers         map[string]string
	ProviderOptions provider.ProviderOptions

	// StopWhen defaults to IsStepCount(1).
	StopWhen       []StopCondition
	PrepareStep    PrepareStepFunc
	RepairToolCall RepairToolCallFunc
	Download       DownloadFunc

	// Include.RawChunks is ignored; ResponseBody keeps response.body.
	Include             Include
	IncludeResponseBody bool

	OnRetry      func(RetryEvent)
	OnStepFinish func(*StepResult)
	OnFinish     func(*EndEvent)

	Internal Internal
}

// GenerateTextResult is the result of GenerateText.
type GenerateTextResult struct {
	Steps      []*StepResult
	TotalUsage Usage
	End        *EndEvent
}

// FinalStep returns the last step.
func (r *GenerateTextResult) FinalStep() *StepResult { return r.Steps[len(r.Steps)-1] }

// Text returns the final step's text.
func (r *GenerateTextResult) Text() string { return r.FinalStep().Text() }

// Content returns the content of all steps.
func (r *GenerateTextResult) Content() []StreamPart { return r.End.Content }

// ToolCalls returns the tool calls of the final step.
func (r *GenerateTextResult) ToolCalls() []StreamPart { return r.FinalStep().ToolCalls() }

// ToolResults returns the tool results of the final step.
func (r *GenerateTextResult) ToolResults() []StreamPart { return r.FinalStep().ToolResults() }

// FinishReason returns the final step's finish reason.
func (r *GenerateTextResult) FinishReason() string { return r.FinalStep().FinishReason }

// Response returns the final step's response with the messages of all steps.
func (r *GenerateTextResult) Response() ResponseMetadata {
	resp := r.FinalStep().Response
	resp.Messages = r.End.ResponseMessages
	resp.hasMsgs = true
	return resp
}

// GenerateText mirrors generateText.
func GenerateText(ctx context.Context, opts GenerateTextOptions) (*GenerateTextResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	now := opts.Internal.Now
	if now == nil {
		now = time.Now
	}
	genID := opts.Internal.GenerateID
	if genID == nil {
		genID = providerutils.CreateIDGenerator("aitxt", 24)
	}
	genCall := opts.Internal.GenerateCallID
	if genCall == nil {
		genCall = providerutils.CreateIDGenerator("call", 24)
	}
	callID := genCall()
	stopConditions := opts.StopWhen
	if len(stopConditions) == 0 {
		stopConditions = []StopCondition{IsStepCount(1)}
	}
	maxRetries := 2
	if opts.MaxRetries != nil {
		maxRetries = *opts.MaxRetries
	}
	initial, err := StandardizePrompt(opts.PromptOptions)
	if err != nil {
		return nil, err
	}
	model := opts.Model
	tools := opts.Tools

	var (
		steps            []*StepResult
		clientToolCalls  int
		clientOutputs    int
		instructionsNext = initial.Instructions
		messagesNext     = append([]ModelMessage{}, initial.Messages...)
	)
	for {
		stepNumber := len(steps)
		var accumulated []ModelMessage
		for _, s := range steps {
			accumulated = append(accumulated, s.Response.Messages...)
		}
		stepInput := messagesNext
		ps := &PrepareStepResult{}
		if opts.PrepareStep != nil {
			res, err := opts.PrepareStep(PrepareStepOptions{Model: model, Steps: steps, StepNumber: stepNumber,
				Instructions: instructionsNext, InitialInstructions: initial.Instructions, Messages: stepInput,
				InitialMessages: initial.Messages, ResponseMessages: accumulated})
			if err != nil {
				return nil, err
			}
			if res != nil {
				ps = res
			}
		}
		stepModel := model
		if ps.Model != nil {
			stepModel = ps.Model
		}
		if stepModel == nil {
			return nil, fmt.Errorf("generateText: nil language model")
		}
		stepInstr := instructionsNext
		if ps.Instructions != nil {
			stepInstr = ps.Instructions
		} else if ps.System != nil {
			stepInstr = ps.System
		}
		stepMessages := stepInput
		if ps.Messages != nil {
			stepMessages = ps.Messages
		}
		sp, err := StandardizePrompt(PromptOptions{Instructions: stepInstr, Messages: stepMessages,
			AllowSystemInMessages: opts.AllowSystemInMessages})
		if err != nil {
			return nil, err
		}
		prompt, err := ConvertToLanguageModelPrompt(ctx, sp, stepModel.SupportedURLs(ctx), opts.Download)
		if err != nil {
			return nil, err
		}
		activeTools := opts.ActiveTools
		if ps.ActiveTools != nil {
			activeTools = ps.ActiveTools
		}
		toolOrder := opts.ToolOrder
		if ps.ToolOrder != nil {
			toolOrder = ps.ToolOrder
		}
		toolChoice := opts.ToolChoice
		if ps.ToolChoice != nil {
			toolChoice = ps.ToolChoice
		}
		s := opts.CallSettings
		co := provider.CallOptions{MaxOutputTokens: s.MaxOutputTokens, Temperature: s.Temperature, TopP: s.TopP, TopK: s.TopK,
			PresencePenalty: s.PresencePenalty, FrequencyPenalty: s.FrequencyPenalty, StopSequences: s.StopSequences,
			Seed: s.Seed, Reasoning: s.Reasoning, Headers: opts.Headers,
			Prompt: prompt, Tools: prepareTools(filterActiveTools(tools, activeTools), toolOrder),
			ToolChoice: prepareToolChoice(toolChoice), ProviderOptions: mergeProviderOptions(opts.ProviderOptions, ps.ProviderOptions)}

		stepStart := now()
		res, err := Retry(ctx, RetrySettings{MaxRetries: maxRetries, Sleep: opts.Internal.RetrySleep, OnRetry: opts.OnRetry},
			func() (*provider.GenerateResult, error) { return stepModel.DoGenerate(ctx, co) })
		if err != nil {
			return nil, err
		}
		if res == nil {
			return nil, fmt.Errorf("generateText: nil generate result")
		}
		responseTimeMs := float64(now().Sub(stepStart).Microseconds()) / 1000
		resp := ResponseMetadata{ID: genID(), Timestamp: time.Now(), ModelID: stepModel.ModelID()}
		if ri := res.Response; ri != nil {
			if ri.ID != "" {
				resp.ID = ri.ID
			}
			if ri.Timestamp != nil {
				resp.Timestamp = *ri.Timestamp
			}
			if ri.ModelID != "" {
				resp.ModelID = ri.ModelID
			}
			resp.Headers = ri.Headers
			if opts.IncludeResponseBody {
				resp.Body = ri.Body
			}
		}
		stepUsage := AsUsage(res.Usage)

		var stepToolCalls []StreamPart
		for _, c := range res.Content {
			if c.Type == "tool-call" {
				stepToolCalls = append(stepToolCalls, parseToolCall(ctx, c, tools, opts.RepairToolCall, stepInstr, stepMessages))
			}
		}
		for _, tc := range stepToolCalls {
			if tc.Invalid {
				continue
			}
			if t := tools.Get(tc.ToolName); t != nil && t.OnInputAvailable != nil {
				t.OnInputAvailable(tc.Input, ToolExecutionOptions{ToolCallID: tc.ToolCallID, Messages: stepMessages, Ctx: ctx})
			}
		}
		var outputs []StreamPart
		for _, tc := range stepToolCalls {
			if tc.Invalid && provider.IsTrue(tc.Dynamic) {
				outputs = append(outputs, StreamPart{Type: "tool-error", ToolCallID: tc.ToolCallID, ToolName: tc.ToolName,
					Input: tc.Input, Error: provider.GetErrorMessage(tc.Error), Dynamic: provider.Bool(true)})
			}
		}
		var client []StreamPart
		for _, tc := range stepToolCalls {
			if !provider.IsTrue(tc.ProviderExecuted) {
				client = append(client, tc)
			}
		}
		toolExecMs := map[string]float64{}
		if tools != nil {
			var run []StreamPart
			for _, tc := range client {
				if t := tools.Get(tc.ToolName); !tc.Invalid && t != nil && t.Execute != nil {
					run = append(run, tc)
				}
			}
			results := make([]StreamPart, len(run))
			ms := make([]float64, len(run))
			done := make(chan struct{}, len(run))
			for i, tc := range run {
				go func(i int, tc StreamPart) {
					results[i], ms[i] = executeToolCall(ctx, tools, tc, stepMessages)
					done <- struct{}{}
				}(i, tc)
			}
			for range run {
				<-done
			}
			for i, p := range results {
				toolExecMs[p.ToolCallID] = ms[i]
				outputs = append(outputs, p)
			}
		}
		clientToolCalls, clientOutputs = len(client), len(outputs)

		content, err := asContent(res.Content, stepToolCalls, outputs)
		if err != nil {
			return nil, err
		}
		msgs, err := toResponseMessages(content, tools)
		if err != nil {
			return nil, err
		}
		req := RequestMetadata{}
		if opts.Include.RequestBody && res.Request != nil {
			req.Body = res.Request.Body
		}
		if opts.Include.RequestMessages {
			req.Messages = cloneMessages(stepMessages)
		}
		resp.Messages = msgs
		resp.hasMsgs = true
		stepTime := float64(now().Sub(stepStart).Microseconds()) / 1000
		step := &StepResult{CallID: callID, StepNumber: stepNumber,
			Model:   StepModel{Provider: stepModel.Provider(), ModelID: stepModel.ModelID()},
			Content: content, FinishReason: res.FinishReason.Unified, RawFinishReason: res.FinishReason.Raw,
			Usage: stepUsage, Warnings: res.Warnings, Request: req, Response: resp, ProviderMetadata: res.ProviderMetadata,
			Performance: &Performance{StepTimeMs: stepTime, ResponseTimeMs: responseTimeMs, ToolExecutionMs: toolExecMs,
				EffectiveOutputTokensPerSecond: tokensPerSecond(stepUsage.OutputTokens, responseTimeMs)}}
		steps = append(steps, step)
		instructionsNext = stepInstr
		messagesNext = append(append([]ModelMessage{}, stepMessages...), msgs...)
		if opts.OnStepFinish != nil {
			opts.OnStepFinish(step)
		}
		if !(clientToolCalls > 0 && clientOutputs == clientToolCalls) || isStopConditionMet(stopConditions, steps) {
			break
		}
	}

	var total Usage
	for _, s := range steps {
		total = AddUsage(total, s.Usage)
	}
	last := steps[len(steps)-1]
	ev := &EndEvent{CallID: callID, StepNumber: last.StepNumber, Model: last.Model, FinishReason: last.FinishReason,
		RawFinishReason: last.RawFinishReason, Usage: total, TotalUsage: total, Text: last.Text(),
		Reasoning: last.Reasoning(), ReasoningText: last.ReasoningText(), Request: last.Request, Response: last.Response,
		ProviderMetadata: last.ProviderMetadata, Steps: steps, FinalStep: last}
	for _, s := range steps {
		ev.Content = append(ev.Content, s.Content...)
		ev.Files = append(ev.Files, s.Files()...)
		ev.Sources = append(ev.Sources, s.Sources()...)
		ev.ToolCalls = append(ev.ToolCalls, s.ToolCalls()...)
		ev.ToolResults = append(ev.ToolResults, s.ToolResults()...)
		ev.ResponseMessages = append(ev.ResponseMessages, s.Response.Messages...)
		ev.Warnings = append(ev.Warnings, s.Warnings...)
	}
	if opts.OnFinish != nil {
		opts.OnFinish(ev)
	}
	return &GenerateTextResult{Steps: steps, TotalUsage: total, End: ev}, nil
}

// asContent mirrors generateText's asContent (approvals deferred).
func asContent(content []provider.Content, toolCalls, toolOutputs []StreamPart) ([]StreamPart, error) {
	find := func(id string) (StreamPart, bool) {
		for _, tc := range toolCalls {
			if tc.ToolCallID == id {
				return tc, true
			}
		}
		return StreamPart{}, false
	}
	var out []StreamPart
	for _, c := range content {
		switch c.Type {
		case "text", "reasoning":
			out = append(out, StreamPart{Type: c.Type, Text: c.Text, ProviderMetadata: c.ProviderMetadata})
		case "custom":
			out = append(out, StreamPart{Type: "custom", Kind: c.Kind, ProviderMetadata: c.ProviderMetadata})
		case "source":
			out = append(out, StreamPart{Type: "source", SourceType: c.SourceType, ID: c.ID, URL: c.URL, Title: c.Title,
				MediaType: c.MediaType, Filename: c.Filename, ProviderMetadata: c.ProviderMetadata})
		case "file", "reasoning-file":
			f := &GeneratedFile{MediaType: c.MediaType}
			if c.Data != nil {
				if c.Data.Type == "url" {
					f.Base64 = c.Data.URL
				} else {
					f.Base64 = c.Data.Data
				}
			}
			out = append(out, StreamPart{Type: c.Type, File: f, ProviderMetadata: c.ProviderMetadata})
		case "tool-call":
			tc, _ := find(c.ToolCallID)
			out = append(out, tc)
		case "tool-result":
			tc, ok := find(c.ToolCallID)
			if !ok {
				return nil, fmt.Errorf("Tool call %s not found.", c.ToolCallID)
			}
			p := StreamPart{ToolCallID: c.ToolCallID, ToolName: c.ToolName, Input: tc.Input, ProviderExecuted: provider.Bool(true),
				Dynamic: tc.Dynamic, ProviderMetadata: c.ProviderMetadata, ToolMetadata: tc.ToolMetadata}
			if provider.IsTrue(c.IsError) {
				p.Type, p.Error = "tool-error", c.Result
			} else {
				p.Type, p.Output = "tool-result", c.Result
			}
			out = append(out, p)
		}
	}
	return append(out, toolOutputs...), nil
}
