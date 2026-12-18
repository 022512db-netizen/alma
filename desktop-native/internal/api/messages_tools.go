package api

import (
	"context"
	"net/url"
)

// The subagent transcripts a Task card shows (useSubagentMessages).

// MsgSubagentContext is SubagentContext: where a subagent run belongs.
type MsgSubagentContext struct {
	TaskID            string `json:"taskId"`
	ThreadID          string `json:"threadId"`
	ParentMessageID   string `json:"parentMessageId"`
	ParentToolCallID  string `json:"parentToolCallId"`
	SubagentMessageID string `json:"subagentMessageId"`
	// Model ("providerId:modelId") and ReasoningEffort: what the run got.
	Model           string `json:"model,omitempty"`
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
}

// MsgLiveSubagent is one GET /api/threads/:id/subagents/live entry.
type MsgLiveSubagent struct {
	Context MsgSubagentContext `json:"context"`
	LastSeq int64              `json:"lastSeq"`
	Message UIMessage          `json:"message"`
}

// MsgSubagentMessages is GET /api/threads/:id/subagent-messages: the
// persisted subagent rows of a thread.
func (c *Client) MsgSubagentMessages(ctx context.Context, threadID string) ([]Message, error) {
	var out []Message
	err := c.do(ctx, "GET", "/api/threads/"+url.PathEscape(threadID)+"/subagent-messages", nil, &out)
	return out, err
}

// MsgLiveSubagents is GET /api/threads/:id/subagents/live: the runs still
// streaming, with the sequence their snapshot reflects.
func (c *Client) MsgLiveSubagents(ctx context.Context, threadID string) ([]MsgLiveSubagent, error) {
	var out []MsgLiveSubagent
	err := c.do(ctx, "GET", "/api/threads/"+url.PathEscape(threadID)+"/subagents/live", nil, &out)
	return out, err
}
