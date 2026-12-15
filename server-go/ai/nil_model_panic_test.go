package ai

import (
	"context"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
)

func TestStreamTextNilModelReturnsErrorWithoutPanic(t *testing.T) {
	var onErr any
	res := StreamText(context.Background(), StreamTextOptions{
		Model:         nil,
		PromptOptions: PromptOptions{Messages: []ModelMessage{UserMessage("hi")}},
		OnError:       func(err any) { onErr = err },
	})
	var parts []StreamPart
	for p := range res.FullStream() {
		parts = append(parts, p)
	}
	if err := res.Err(); err == nil {
		t.Fatal("expected error from StreamText with nil model, got nil")
	}
	if onErr == nil || !strings.Contains(provider.GetErrorMessage(onErr), "nil language model") {
		t.Fatalf("expected OnError with nil language model, got %v (parts=%+v)", onErr, parts)
	}
}

func TestStreamTextPrepareStepSuppliesModelWhenInitialModelNil(t *testing.T) {
	m := &scriptedStreamModel{
		steps: [][]provider.StreamPart{
			{
				{Type: provider.StreamTextStart, ID: "t"},
				{Type: provider.StreamTextDelta, ID: "t", Delta: "ok"},
				{Type: provider.StreamTextEnd, ID: "t"},
				{Type: provider.StreamFinish, FinishReason: &provider.FinishReason{Unified: provider.FinishStop}},
			},
		},
	}
	res := StreamText(context.Background(), StreamTextOptions{
		Model:         nil,
		PromptOptions: PromptOptions{Messages: []ModelMessage{UserMessage("hi")}},
		PrepareStep: func(PrepareStepOptions) (*PrepareStepResult, error) {
			return &PrepareStepResult{Model: m}, nil
		},
	})
	txt, err := res.Text()
	if err != nil {
		t.Fatalf("StreamText with PrepareStep model failed: %v", err)
	}
	if txt != "ok" {
		t.Fatalf("text = %q, want ok", txt)
	}
	steps, err := res.Steps()
	if err != nil || len(steps) != 1 || steps[0].Model.ModelID != "m1" || steps[0].Model.Provider != "scripted.chat" {
		t.Fatalf("steps = %+v, err = %v", steps, err)
	}
}

func TestStreamTextRecoversPanicInPrepareStep(t *testing.T) {
	var onErr any
	res := StreamText(context.Background(), StreamTextOptions{
		Model:         &scriptedStreamModel{},
		PromptOptions: PromptOptions{Messages: []ModelMessage{UserMessage("hi")}},
		PrepareStep: func(PrepareStepOptions) (*PrepareStepResult, error) {
			panic("boom in prepareStep")
		},
		OnError: func(err any) { onErr = err },
	})
	for range res.FullStream() {
	}
	err := res.Err()
	if err == nil || !strings.Contains(err.Error(), "boom in prepareStep") {
		t.Fatalf("Err() = %v, want panic error containing boom in prepareStep", err)
	}
	if onErr == nil || !strings.Contains(provider.GetErrorMessage(onErr), "boom in prepareStep") {
		t.Fatalf("OnError = %v, want panic error", onErr)
	}
}

func TestGenerateTextNilModelReturnsErrorWithoutPanic(t *testing.T) {
	_, err := GenerateText(context.Background(), GenerateTextOptions{
		Model:         nil,
		PromptOptions: PromptOptions{Messages: []ModelMessage{UserMessage("hi")}},
	})
	if err == nil || !strings.Contains(err.Error(), "nil language model") {
		t.Fatalf("GenerateText(nil model) err = %v, want nil language model", err)
	}
}
