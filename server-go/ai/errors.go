package ai

import (
	"errors"
	"fmt"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// SDKError is a named error with an optional cause (AISDKError).
type SDKError struct {
	ErrName string
	Message string
	Cause   error
}

func (e *SDKError) Error() string { return e.Message }
func (e *SDKError) Name() string  { return e.ErrName }
func (e *SDKError) Unwrap() error { return e.Cause }

// NoSuchToolError is AI_NoSuchToolError.
type NoSuchToolError struct {
	ToolName       string
	AvailableTools []string // nil = undefined
}

func (e *NoSuchToolError) Name() string { return "AI_NoSuchToolError" }
func (e *NoSuchToolError) Error() string {
	if e.AvailableTools == nil {
		return "Model tried to call unavailable tool '" + e.ToolName + "'. No tools are available."
	}
	return "Model tried to call unavailable tool '" + e.ToolName + "'. Available tools: " + strings.Join(e.AvailableTools, ", ") + "."
}

// InvalidToolInputError is AI_InvalidToolInputError.
type InvalidToolInputError struct {
	ToolName  string
	ToolInput string
	Cause     error
}

func (e *InvalidToolInputError) Name() string  { return "AI_InvalidToolInputError" }
func (e *InvalidToolInputError) Unwrap() error { return e.Cause }
func (e *InvalidToolInputError) Error() string {
	return "Invalid input for tool " + e.ToolName + ": " + provider.GetErrorMessage(e.Cause)
}

// ToolCallRepairError is AI_ToolCallRepairError.
type ToolCallRepairError struct {
	Cause         error
	OriginalError error
}

func (e *ToolCallRepairError) Name() string  { return "AI_ToolCallRepairError" }
func (e *ToolCallRepairError) Unwrap() error { return e.Cause }
func (e *ToolCallRepairError) Error() string {
	return "Error repairing tool call: " + provider.GetErrorMessage(e.Cause)
}

// NoOutputGeneratedError is AI_NoOutputGeneratedError.
func NoOutputGeneratedError(message string, cause error) error {
	if message == "" {
		message = "No output generated."
	}
	return &SDKError{ErrName: "AI_NoOutputGeneratedError", Message: message, Cause: cause}
}

// MissingToolResultsError is AI_MissingToolResultsError.
type MissingToolResultsError struct{ ToolCallIDs []string }

func (e *MissingToolResultsError) Name() string { return "AI_MissingToolResultsError" }
func (e *MissingToolResultsError) Error() string {
	if len(e.ToolCallIDs) > 1 {
		return "Tool results are missing for tool calls " + strings.Join(e.ToolCallIDs, ", ") + "."
	}
	return "Tool result is missing for tool call " + strings.Join(e.ToolCallIDs, ", ") + "."
}

// RetryError is AI_RetryError.
type RetryError struct {
	Message   string
	Reason    string // maxRetriesExceeded | errorNotRetryable | abort
	Errors    []error
	LastError error
}

func (e *RetryError) Name() string  { return "AI_RetryError" }
func (e *RetryError) Error() string { return e.Message }
func (e *RetryError) Unwrap() error { return e.LastError }

// UIMessageStreamError is AI_UIMessageStreamError.
type UIMessageStreamError struct {
	ChunkType string
	ChunkID   string
	Message   string
}

func (e *UIMessageStreamError) Name() string  { return "AI_UIMessageStreamError" }
func (e *UIMessageStreamError) Error() string { return e.Message }

// MessageConversionError is AI_MessageConversionError.
func MessageConversionError(message string) error {
	return &SDKError{ErrName: "AI_MessageConversionError", Message: message}
}

// InvalidDataContentError is AI_InvalidDataContentError.
func InvalidDataContentError(content any, message string) error {
	if message == "" {
		message = fmt.Sprintf("Invalid data content. Expected a base64 string, Uint8Array, ArrayBuffer, or Buffer, but got %T.", content)
	}
	return &SDKError{ErrName: "AI_InvalidDataContentError", Message: message}
}

// AbortError is the DOMException thrown by an aborted signal.
type AbortError struct{ Reason error }

func (e *AbortError) Name() string { return "AbortError" }
func (e *AbortError) Error() string {
	if e.Reason != nil && !errors.Is(e.Reason, errCanceledSentinel) {
		return e.Reason.Error()
	}
	return "This operation was aborted"
}
func (e *AbortError) Unwrap() error { return e.Reason }

var errCanceledSentinel = errors.New("context canceled")

// errorName returns the JS error.name of err.
func errorName(err error) string {
	if n, ok := err.(provider.NamedError); ok {
		return n.Name()
	}
	return "Error"
}

// errorToJSON renders an error for JSON dumps.
func errorToJSON(e any) any {
	if err, ok := e.(error); ok {
		o := jsjson.Obj("name", errorName(err), "message", err.Error())
		if api, ok := err.(*provider.APICallError); ok {
			if api.StatusCode != 0 {
				o.Set("statusCode", api.StatusCode)
			}
			o.Set("isRetryable", api.IsRetryable)
		}
		return o
	}
	return e
}
