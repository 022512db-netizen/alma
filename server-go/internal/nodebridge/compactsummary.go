package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// CompactSummaryPath is Node's narrow summary-model callback (go-bridge
// compaction C9): Go runs a compaction whose summary model Go does not
// build (a plugin or ACP provider, any goModelAdmission blocker) and hands
// Node only context-compactor.ts generateSummaryText on the model object
// Node registered under id.
const CompactSummaryPath = "/__alma_go/compact/summarize"

// SummaryError is what Node's generateSummaryText threw, read as
// compactContext reads it: Error() is the message of an Error and "" for
// any other value (compactContext then reports "Unknown error during
// compaction"); JSString is summarizeWithOneRetry's log text
// (`error.message`, or String(value)).
type SummaryError struct {
	IsError bool
	Message string
	String  string
}

func (e *SummaryError) Error() string {
	if e.IsError {
		return e.Message
	}
	return ""
}

// JSString is the value as summarizeWithOneRetry logs it.
func (e *SummaryError) JSString() string {
	if e.IsError {
		return e.Message
	}
	return e.String
}

// CompactSummarize asks Node for one generateSummaryText call; no deadline
// of its own (the call carries its 300 s request timeout). transcript and
// previousSummary, when not "", are what the gap pass checks against.
func (c *Client) CompactSummarize(ctx context.Context, id, instructions, prompt, transcript, previousSummary string) (string, error) {
	body := jsonx.NewObject()
	body.Set("id", id)
	body.Set("instructions", instructions)
	body.Set("prompt", prompt)
	if transcript != "" {
		body.Set("transcript", transcript)
	}
	if previousSummary != "" {
		body.Set("previousSummary", previousSummary)
	}
	v, err := c.callWith(ctx, turnHTTP, CompactSummaryPath, body)
	if err != nil {
		return "", err
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return "", fmt.Errorf("nodebridge: compact summarize: bad answer")
	}
	if text, ok := o.Val("text").(string); ok {
		return text, nil
	}
	e, ok := jsonx.AsObject(o.Val("error"))
	if !ok {
		return "", fmt.Errorf("nodebridge: compact summarize: bad answer")
	}
	isErr, _ := e.Val("isError").(bool)
	msg, _ := e.Val("message").(string)
	str, _ := e.Val("string").(string)
	return "", &SummaryError{IsError: isErr, Message: msg, String: str}
}
