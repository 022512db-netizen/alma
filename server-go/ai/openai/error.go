package openai

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// ParseErrorData validates v against openaiErrorDataSchema
// ({error:{message, type?, param?, code?: string|number}}) and returns the
// zod-stripped value and its message.
func ParseErrorData(v any) (*jsjson.Object, string, bool) {
	o, ok := v.(*jsjson.Object)
	if !ok || o == nil {
		return nil, "", false
	}
	ev, _ := o.Get("error")
	e, ok := ev.(*jsjson.Object)
	if !ok || e == nil {
		return nil, "", false
	}
	msg, ok := chatGet(e, "message").(string)
	if !ok {
		return nil, "", false
	}
	if t, present := e.Get("type"); present && t != nil {
		if _, ok := t.(string); !ok {
			return nil, "", false
		}
	}
	if c, present := e.Get("code"); present && c != nil {
		switch c.(type) {
		case string, float64:
		default:
			return nil, "", false
		}
	}
	stripped := chatPick(e, errDataSpec).(*jsjson.Object)
	return jsjson.Obj("error", stripped), msg, true
}

var errDataSpec = []chatField{{Key: "message"}, {Key: "type"}, {Key: "param"}, {Key: "code"}}

// FailedResponseHandler is openaiFailedResponseHandler.
var FailedResponseHandler providerutils.ErrorHandler = providerutils.JSONErrorHandler(func(body []byte) (any, string, bool) {
	v, err := jsjson.Decode(body)
	if err != nil {
		return nil, "", false
	}
	data, msg, ok := ParseErrorData(v)
	if !ok {
		return nil, "", false
	}
	return data, msg, true
}, nil)

// NewStreamError is createOpenAIStreamError (openai-stream-error.ts): the
// APICallError thrown when an error frame arrives before any output.
func NewStreamError(frame any, url string, requestBody any, responseHeaders map[string]string) *provider.APICallError {
	msg := "OpenAI stream failed before any output was generated"
	status := 500
	if se, ok := errParseStreamFrame(frame); ok {
		msg = se.message
		status = errStreamStatus(se)
	}
	return provider.NewAPICallError(provider.APICallError{
		Message: msg, URL: url, RequestBodyValues: requestBody, StatusCode: status,
		ResponseHeaders: responseHeaders, ResponseBody: jsjson.MarshalString(frame), Data: frame,
	}, nil)
}

type errStreamFrame struct {
	message string
	code    any // string | float64 | nil
	typ     any // string | nil
}

func errStringOrNumber(v any) any {
	switch v.(type) {
	case string, float64:
		return v
	}
	return nil
}

func errParseStreamFrame(frame any) (errStreamFrame, bool) {
	value, ok := frame.(*jsjson.Object)
	if !ok || value == nil {
		return errStreamFrame{}, false
	}
	if t, _ := value.Get("type"); t == "response.failed" {
		resp, _ := chatGet(value, "response").(*jsjson.Object)
		re, _ := chatGet(resp, "error").(*jsjson.Object)
		if m, ok := chatGet(re, "message").(string); ok {
			return errStreamFrame{message: m, code: errStringOrNumber(chatGet(re, "code")), typ: "response.failed"}, true
		}
		return errStreamFrame{}, false
	}
	nested, _ := chatGet(value, "error").(*jsjson.Object)
	e := value
	if nested != nil {
		e = nested
	}
	m, ok := chatGet(e, "message").(string)
	if !ok {
		return errStreamFrame{}, false
	}
	_, typIsString := chatGet(e, "type").(string)
	if !(nested != nil || typIsString || e.Has("code") || e.Has("param")) {
		return errStreamFrame{}, false
	}
	se := errStreamFrame{message: m, code: errStringOrNumber(chatGet(e, "code"))}
	if typIsString {
		se.typ = chatGet(e, "type")
	}
	return se, true
}

var errThreeDigits = regexp.MustCompile(`^\d{3}$`)

func errIsHTTPStatus(f float64) bool { return f == float64(int(f)) && f >= 400 && f <= 599 }

func errStreamStatus(e errStreamFrame) int {
	if f, ok := e.code.(float64); ok && errIsHTTPStatus(f) {
		return int(f)
	}
	if s, ok := e.code.(string); ok && errThreeDigits.MatchString(s) {
		n, _ := strconv.Atoi(s)
		if errIsHTTPStatus(float64(n)) {
			return n
		}
	}
	var parts []string
	for _, v := range []any{e.code, e.typ} {
		switch t := v.(type) {
		case string:
			parts = append(parts, t)
		case float64:
			parts = append(parts, jsjson.FormatNumber(t))
		}
	}
	d := strings.ToLower(strings.Join(parts, " "))
	has := func(terms ...string) bool {
		for _, t := range terms {
			if strings.Contains(d, t) {
				return true
			}
		}
		return false
	}
	switch {
	case has("insufficient_quota", "rate_limit"):
		return http.StatusTooManyRequests
	case has("authentication"):
		return 401
	case has("permission"):
		return 403
	case has("not_found"):
		return 404
	case has("invalid", "bad_request", "context_length"):
		return 400
	case has("overload"):
		return 503
	case has("timeout"):
		return 504
	}
	return 500
}
