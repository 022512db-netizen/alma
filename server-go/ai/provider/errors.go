package provider

import (
	"errors"
	"fmt"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// NamedError is implemented by SDK errors; Name mirrors the JS error.name.
type NamedError interface {
	error
	Name() string
}

// GetErrorMessage mirrors @ai-sdk/provider getErrorMessage: strings pass
// through, errors render as `${name}: ${message}` (Error#toString), anything
// else is JSON.stringify'd.
func GetErrorMessage(err any) string {
	if err == nil {
		return "unknown error"
	}
	switch e := err.(type) {
	case string:
		return e
	case error:
		return ErrorToString(e)
	}
	return jsjson.MarshalString(err)
}

// RenderedError is a JS error that crossed the Node bridge: Error() is its
// message and Rendered is what Node's getErrorMessage made of it. Error#toString
// cannot be rebuilt from the message alone (a zod ZodError's toString is its
// bare message, not "ZodError: ...").
type RenderedError struct{ Message, Rendered string }

func (e *RenderedError) Error() string { return e.Message }

// ErrorToString is JS Error#toString.
func ErrorToString(err error) string {
	if r, ok := err.(*RenderedError); ok {
		return r.Rendered
	}
	name := "Error"
	var ne NamedError
	if errors.As(err, &ne) && ne == err {
		name = ne.Name()
	} else if n, ok := err.(NamedError); ok {
		name = n.Name()
	}
	msg := err.Error()
	if msg == "" {
		return name
	}
	return name + ": " + msg
}

// APICallError is AI_APICallError.
type APICallError struct {
	Message           string
	URL               string
	RequestBodyValues any
	StatusCode        int
	ResponseHeaders   map[string]string
	ResponseBody      string
	IsRetryable       bool
	Data              any
	Cause             error
}

// NewAPICallError applies the default isRetryable rule (408, 409, 429, 499, 5xx)
// unless retryable is non-nil.
func NewAPICallError(e APICallError, retryable *bool) *APICallError {
	if retryable != nil {
		e.IsRetryable = *retryable
	} else {
		e.IsRetryable = e.StatusCode != 0 && (e.StatusCode == 408 || e.StatusCode == 409 || e.StatusCode == 429 || e.StatusCode == 499 || e.StatusCode >= 500)
	}
	return &e
}

func (e *APICallError) Error() string { return e.Message }
func (e *APICallError) Name() string  { return "AI_APICallError" }
func (e *APICallError) Unwrap() error { return e.Cause }

// simpleError is a named error with a message and optional cause.
type simpleError struct {
	name  string
	msg   string
	cause error
}

func (e *simpleError) Error() string { return e.msg }
func (e *simpleError) Name() string  { return e.name }
func (e *simpleError) Unwrap() error { return e.cause }

// NewError creates a named SDK error.
func NewError(name, msg string, cause error) error {
	return &simpleError{name: name, msg: msg, cause: cause}
}

// IsErrorNamed reports whether err (or a wrapped error) has the given name.
func IsErrorNamed(err error, name string) bool {
	for err != nil {
		if n, ok := err.(NamedError); ok && n.Name() == name {
			return true
		}
		err = errors.Unwrap(err)
	}
	return false
}

// EmptyResponseBodyError is AI_EmptyResponseBodyError.
func EmptyResponseBodyError() error {
	return NewError("AI_EmptyResponseBodyError", "Empty response body", nil)
}

// InvalidResponseDataError is AI_InvalidResponseDataError.
type InvalidResponseDataError struct {
	Data    any
	Message string
}

// NewInvalidResponseDataError builds the error with the default message.
func NewInvalidResponseDataError(data any, message string) *InvalidResponseDataError {
	if message == "" {
		message = fmt.Sprintf("Invalid response data: %s.", jsjson.MarshalString(data))
	}
	return &InvalidResponseDataError{Data: data, Message: message}
}

func (e *InvalidResponseDataError) Error() string { return e.Message }
func (e *InvalidResponseDataError) Name() string  { return "AI_InvalidResponseDataError" }

// UnsupportedFunctionalityError is AI_UnsupportedFunctionalityError.
type UnsupportedFunctionalityError struct {
	Functionality string
	Message       string
}

// NewUnsupportedFunctionalityError builds the error with the default message.
func NewUnsupportedFunctionalityError(functionality, message string) *UnsupportedFunctionalityError {
	if message == "" {
		message = fmt.Sprintf("'%s' functionality not supported.", functionality)
	}
	return &UnsupportedFunctionalityError{Functionality: functionality, Message: message}
}

func (e *UnsupportedFunctionalityError) Error() string { return e.Message }
func (e *UnsupportedFunctionalityError) Name() string  { return "AI_UnsupportedFunctionalityError" }

// InvalidPromptError is AI_InvalidPromptError.
func InvalidPromptError(message string, cause error) error {
	return NewError("AI_InvalidPromptError", "Invalid prompt: "+message, cause)
}

// InvalidArgumentError is AI_InvalidArgumentError.
func InvalidArgumentError(argument, message string) error {
	return NewError("AI_InvalidArgumentError", message, nil)
}

// JSONParseError is AI_JSONParseError.
type JSONParseError struct {
	Text  string
	Cause error
}

func (e *JSONParseError) Error() string {
	return "JSON parsing failed: Text: " + e.Text + ".\nError message: " + GetErrorMessage(e.Cause)
}
func (e *JSONParseError) Name() string  { return "AI_JSONParseError" }
func (e *JSONParseError) Unwrap() error { return e.Cause }

// TypeValidationError is AI_TypeValidationError.
type TypeValidationError struct {
	Value any
	Cause error
}

func (e *TypeValidationError) Error() string {
	return "Type validation failed: Value: " + jsjson.MarshalString(e.Value) + ".\nError message: " + GetErrorMessage(e.Cause)
}
func (e *TypeValidationError) Name() string  { return "AI_TypeValidationError" }
func (e *TypeValidationError) Unwrap() error { return e.Cause }

// LoadAPIKeyError is AI_LoadAPIKeyError.
func LoadAPIKeyError(message string) error { return NewError("AI_LoadAPIKeyError", message, nil) }
