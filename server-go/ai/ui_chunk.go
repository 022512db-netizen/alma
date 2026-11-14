package ai

import (
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// UIMessageChunk is one chunk of a UI message stream, a flat union keyed by
// Type. MarshalJSON reproduces the key order of the objects ai builds
// (toUIMessageChunk), so SSE output is byte-identical:
//
//	text-start/text-end/reasoning-start/reasoning-end{id, providerMetadata?}
//	text-delta/reasoning-delta{id, delta, providerMetadata?}
//	error{errorText}
//	tool-input-start{toolCallId, toolName, providerExecuted?, providerMetadata?, toolMetadata?, dynamic?, title?}
//	tool-input-delta{toolCallId, inputTextDelta}
//	tool-input-available{toolCallId, toolName, input, providerExecuted?, providerMetadata?, toolMetadata?, dynamic?, title?}
//	tool-input-error{toolCallId, toolName, input, providerExecuted?, providerMetadata?, toolMetadata?, dynamic?, errorText, title?}
//	tool-approval-request{approvalId, toolCallId, isAutomatic?, signature?}
//	tool-approval-response{approvalId, approved, reason?, providerExecuted?, providerMetadata?}
//	tool-output-available{toolCallId, output, providerExecuted?, providerMetadata?, toolMetadata?, preliminary?, dynamic?}
//	tool-output-error{toolCallId, errorText, providerExecuted?, providerMetadata?, toolMetadata?, dynamic?}
//	tool-output-denied{toolCallId}
//	custom{kind, providerMetadata?}
//	source-url{sourceId, url, title?, providerMetadata?}
//	source-document{sourceId, mediaType, title, filename?, providerMetadata?}
//	file/reasoning-file{mediaType, url, providerMetadata?}
//	data-NAME{id?, data, transient?}
//	start-step{} finish-step{}
//	start{messageMetadata?, messageId?}
//	finish{finishReason?, messageMetadata?}
//	abort{reason?}
//	message-metadata{messageMetadata}
type UIMessageChunk struct {
	Type string

	ID    string // text/reasoning part id; data part id when DataID is set
	Delta string

	ProviderMetadata provider.ProviderMetadata
	ErrorText        string

	ToolCallID       string
	ToolName         string
	ProviderExecuted *bool
	ToolMetadata     *jsjson.Object
	Dynamic          *bool
	Title            *string
	// Input is the tool input (nil = undefined, JSNull = null).
	Input          any
	InputTextDelta string
	// Output is the tool output (nil marshals as null).
	Output      any
	Preliminary *bool

	ApprovalID  string
	Approved    bool
	Reason      *string
	IsAutomatic *bool
	Signature   *string

	Kind      string
	SourceID  string
	URL       string
	MediaType string
	Filename  *string

	// data parts
	DataID    *string
	Data      any // nil = undefined, JSNull = null
	Transient *bool

	MessageID *string
	// MessageMetadata is nil when undefined.
	MessageMetadata any
	FinishReason    string

	// Extra holds keys this port does not model.
	Extra *jsjson.Object
}

// UI message chunk types.
const (
	ChunkTextStart            = "text-start"
	ChunkTextDelta            = "text-delta"
	ChunkTextEnd              = "text-end"
	ChunkReasoningStart       = "reasoning-start"
	ChunkReasoningDelta       = "reasoning-delta"
	ChunkReasoningEnd         = "reasoning-end"
	ChunkError                = "error"
	ChunkToolInputStart       = "tool-input-start"
	ChunkToolInputDelta       = "tool-input-delta"
	ChunkToolInputAvailable   = "tool-input-available"
	ChunkToolInputError       = "tool-input-error"
	ChunkToolApprovalRequest  = "tool-approval-request"
	ChunkToolApprovalResponse = "tool-approval-response"
	ChunkToolOutputAvailable  = "tool-output-available"
	ChunkToolOutputError      = "tool-output-error"
	ChunkToolOutputDenied     = "tool-output-denied"
	ChunkCustom               = "custom"
	ChunkSourceURL            = "source-url"
	ChunkSourceDocument       = "source-document"
	ChunkFile                 = "file"
	ChunkReasoningFile        = "reasoning-file"
	ChunkStartStep            = "start-step"
	ChunkFinishStep           = "finish-step"
	ChunkStart                = "start"
	ChunkFinish               = "finish"
	ChunkAbort                = "abort"
	ChunkMessageMetadata      = "message-metadata"
)

// IsDataUIMessageChunk reports a data-* chunk.
func (c *UIMessageChunk) IsDataUIMessageChunk() bool { return strings.HasPrefix(c.Type, "data-") }

// MarshalJSON renders the chunk with ai's key order.
func (c UIMessageChunk) MarshalJSON() ([]byte, error) {
	o := jsjson.Obj("type", c.Type)
	pm := func() { setPM(o, "providerMetadata", c.ProviderMetadata) }
	pe := func() {
		if c.ProviderExecuted != nil {
			o.Set("providerExecuted", *c.ProviderExecuted)
		}
	}
	tm := func() {
		if c.ToolMetadata != nil {
			o.Set("toolMetadata", c.ToolMetadata)
		}
	}
	dyn := func() {
		if c.Dynamic != nil {
			o.Set("dynamic", *c.Dynamic)
		}
	}
	title := func() {
		if c.Title != nil {
			o.Set("title", *c.Title)
		}
	}
	switch c.Type {
	case ChunkTextStart, ChunkTextEnd, ChunkReasoningStart, ChunkReasoningEnd:
		o.Set("id", c.ID)
		pm()
	case ChunkTextDelta, ChunkReasoningDelta:
		o.Set("id", c.ID)
		o.Set("delta", c.Delta)
		pm()
	case ChunkError:
		o.Set("errorText", c.ErrorText)
	case ChunkToolInputStart:
		o.Set("toolCallId", c.ToolCallID)
		o.Set("toolName", c.ToolName)
		pe()
		pm()
		tm()
		dyn()
		title()
	case ChunkToolInputDelta:
		o.Set("toolCallId", c.ToolCallID)
		o.Set("inputTextDelta", c.InputTextDelta)
	case ChunkToolInputAvailable, ChunkToolInputError:
		o.Set("toolCallId", c.ToolCallID)
		o.Set("toolName", c.ToolName)
		o.Set("input", toJSValue(c.Input))
		pe()
		pm()
		tm()
		dyn()
		if c.Type == ChunkToolInputError {
			o.Set("errorText", c.ErrorText)
		}
		title()
	case ChunkToolApprovalRequest:
		o.Set("approvalId", c.ApprovalID)
		o.Set("toolCallId", c.ToolCallID)
		if c.IsAutomatic != nil {
			o.Set("isAutomatic", *c.IsAutomatic)
		}
		if c.Signature != nil {
			o.Set("signature", *c.Signature)
		}
	case ChunkToolApprovalResponse:
		o.Set("approvalId", c.ApprovalID)
		o.Set("approved", c.Approved)
		if c.Reason != nil {
			o.Set("reason", *c.Reason)
		}
		pe()
		pm()
	case ChunkToolOutputAvailable:
		o.Set("toolCallId", c.ToolCallID)
		if c.Output == nil {
			o.Set("output", nil)
		} else {
			o.Set("output", toJSValue(c.Output))
		}
		pe()
		pm()
		tm()
		if c.Preliminary != nil {
			o.Set("preliminary", *c.Preliminary)
		}
		dyn()
	case ChunkToolOutputError:
		o.Set("toolCallId", c.ToolCallID)
		o.Set("errorText", c.ErrorText)
		pe()
		pm()
		tm()
		dyn()
	case ChunkToolOutputDenied:
		o.Set("toolCallId", c.ToolCallID)
	case ChunkCustom:
		o.Set("kind", c.Kind)
		pm()
	case ChunkSourceURL:
		o.Set("sourceId", c.SourceID)
		o.Set("url", c.URL)
		title()
		pm()
	case ChunkSourceDocument:
		o.Set("sourceId", c.SourceID)
		o.Set("mediaType", c.MediaType)
		title()
		if c.Filename != nil {
			o.Set("filename", *c.Filename)
		}
		pm()
	case ChunkFile, ChunkReasoningFile:
		o.Set("mediaType", c.MediaType)
		o.Set("url", c.URL)
		pm()
	case ChunkStartStep, ChunkFinishStep:
	case ChunkStart:
		if c.MessageMetadata != nil {
			o.Set("messageMetadata", toJSValue(c.MessageMetadata))
		}
		if c.MessageID != nil {
			o.Set("messageId", *c.MessageID)
		}
	case ChunkFinish:
		if c.FinishReason != "" {
			o.Set("finishReason", c.FinishReason)
		}
		if c.MessageMetadata != nil {
			o.Set("messageMetadata", toJSValue(c.MessageMetadata))
		}
	case ChunkAbort:
		if c.Reason != nil {
			o.Set("reason", *c.Reason)
		}
	case ChunkMessageMetadata:
		if c.MessageMetadata == nil {
			o.Set("messageMetadata", nil)
		} else {
			o.Set("messageMetadata", toJSValue(c.MessageMetadata))
		}
	default:
		if c.IsDataUIMessageChunk() {
			if c.DataID != nil {
				o.Set("id", *c.DataID)
			}
			if c.Data == nil {
				o.Set("data", nil)
			} else {
				o.Set("data", toJSValue(c.Data))
			}
			if c.Transient != nil {
				o.Set("transient", *c.Transient)
			}
		}
	}
	if c.Extra != nil {
		for _, k := range c.Extra.Keys() {
			if !o.Has(k) {
				v, _ := c.Extra.Get(k)
				o.Set(k, v)
			}
		}
	}
	return o.MarshalJSON()
}

// UnmarshalJSON parses a JS-shaped chunk (no schema validation).
func (c *UIMessageChunk) UnmarshalJSON(b []byte) error {
	r, err := newObjReader(b)
	if err != nil {
		return err
	}
	*c = UIMessageChunk{Type: r.str("type")}
	switch c.Type {
	case ChunkTextStart, ChunkTextEnd, ChunkReasoningStart, ChunkReasoningEnd, ChunkTextDelta, ChunkReasoningDelta:
		c.ID = r.str("id")
		c.Delta = r.str("delta")
		c.ProviderMetadata = r.pm("providerMetadata")
	case ChunkError:
		c.ErrorText = r.str("errorText")
	case ChunkToolInputStart, ChunkToolInputDelta, ChunkToolInputAvailable, ChunkToolInputError,
		ChunkToolOutputAvailable, ChunkToolOutputError, ChunkToolOutputDenied:
		c.ToolCallID = r.str("toolCallId")
		c.ToolName = r.str("toolName")
		c.ProviderExecuted = r.boolPtr("providerExecuted")
		c.ProviderMetadata = r.pm("providerMetadata")
		c.ToolMetadata = r.obj("toolMetadata")
		c.Dynamic = r.boolPtr("dynamic")
		c.Title = r.strPtr("title")
		c.Input = r.value("input")
		c.InputTextDelta = r.str("inputTextDelta")
		c.Output = r.value("output")
		c.Preliminary = r.boolPtr("preliminary")
		c.ErrorText = r.str("errorText")
	case ChunkToolApprovalRequest, ChunkToolApprovalResponse:
		c.ApprovalID = r.str("approvalId")
		c.ToolCallID = r.str("toolCallId")
		c.IsAutomatic = r.boolPtr("isAutomatic")
		c.Signature = r.strPtr("signature")
		if a := r.boolPtr("approved"); a != nil {
			c.Approved = *a
		}
		c.Reason = r.strPtr("reason")
		c.ProviderExecuted = r.boolPtr("providerExecuted")
		c.ProviderMetadata = r.pm("providerMetadata")
	case ChunkCustom:
		c.Kind = r.str("kind")
		c.ProviderMetadata = r.pm("providerMetadata")
	case ChunkSourceURL, ChunkSourceDocument:
		c.SourceID = r.str("sourceId")
		c.URL = r.str("url")
		c.MediaType = r.str("mediaType")
		c.Title = r.strPtr("title")
		c.Filename = r.strPtr("filename")
		c.ProviderMetadata = r.pm("providerMetadata")
	case ChunkFile, ChunkReasoningFile:
		c.MediaType = r.str("mediaType")
		c.URL = r.str("url")
		c.ProviderMetadata = r.pm("providerMetadata")
	case ChunkStartStep, ChunkFinishStep:
	case ChunkStart, ChunkFinish, ChunkMessageMetadata:
		c.MessageID = r.strPtr("messageId")
		c.MessageMetadata = r.value("messageMetadata")
		c.FinishReason = r.str("finishReason")
	case ChunkAbort:
		c.Reason = r.strPtr("reason")
	default:
		if c.IsDataUIMessageChunk() {
			c.DataID = r.strPtr("id")
			c.Data = r.value("data")
			c.Transient = r.boolPtr("transient")
		}
	}
	c.Extra = r.extra()
	return r.err
}
