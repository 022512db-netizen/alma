package provider

import (
	"encoding/json"
	"fmt"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

func optPO(p ProviderOptions) any {
	if p == nil {
		return jsjson.Undefined
	}
	return p
}

func optStr(s string) any {
	if s == "" {
		return jsjson.Undefined
	}
	return s
}

func optBool(b *bool) any {
	if b == nil {
		return jsjson.Undefined
	}
	return *b
}

func optStrPtr(s *string) any {
	if s == nil {
		return jsjson.Undefined
	}
	return *s
}

func optAny(v any) any {
	if v == nil {
		return jsjson.Undefined
	}
	return v
}

// MarshalJSON renders the file data like the JS object.
func (f FileData) MarshalJSON() ([]byte, error) {
	switch f.Type {
	case "data":
		return jsjson.Obj("type", "data", "data", f.Data).MarshalJSON()
	case "url":
		return jsjson.Obj("type", "url", "url", f.URL).MarshalJSON()
	case "reference":
		ref := jsjson.NewObject()
		for _, k := range sortedKeys(f.Reference) {
			ref.Set(k, f.Reference[k])
		}
		return jsjson.Obj("type", "reference", "reference", ref).MarshalJSON()
	case "text":
		return jsjson.Obj("type", "text", "text", f.Text).MarshalJSON()
	}
	return []byte("null"), nil
}

// MarshalJSON renders a prompt message.
func (m Message) MarshalJSON() ([]byte, error) {
	var content any
	if m.Role == RoleSystem {
		content = m.System
	} else {
		parts := m.Content
		if parts == nil {
			parts = []Part{}
		}
		content = parts
	}
	return jsjson.Obj("role", m.Role, "content", content, "providerOptions", optPO(m.ProviderOptions)).MarshalJSON()
}

// UnmarshalJSON parses a prompt message (user/assistant string content is
// converted to a single text part).
func (m *Message) UnmarshalJSON(b []byte) error {
	var raw struct {
		Role            string          `json:"role"`
		Content         json.RawMessage `json:"content"`
		ProviderOptions ProviderOptions `json:"providerOptions"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*m = Message{Role: raw.Role, ProviderOptions: raw.ProviderOptions}
	if len(raw.Content) > 0 && raw.Content[0] == '"' {
		var s string
		if err := json.Unmarshal(raw.Content, &s); err != nil {
			return err
		}
		if raw.Role == RoleSystem {
			m.System = s
		} else {
			m.Content = []Part{{Type: PartText, Text: s}}
		}
		return nil
	}
	if len(raw.Content) > 0 {
		return json.Unmarshal(raw.Content, &m.Content)
	}
	return nil
}

// MarshalJSON renders a part with its JS field order.
func (p Part) MarshalJSON() ([]byte, error) {
	var o *jsjson.Object
	switch p.Type {
	case PartText, PartReasoning:
		o = jsjson.Obj("type", p.Type, "text", p.Text)
	case PartFile:
		o = jsjson.Obj("type", p.Type, "mediaType", p.MediaType, "filename", optStr(p.Filename), "data", p.Data)
	case PartReasoningFile:
		o = jsjson.Obj("type", p.Type, "data", p.Data, "mediaType", p.MediaType)
	case PartCustom:
		o = jsjson.Obj("type", p.Type, "kind", p.Kind)
	case PartToolCall:
		o = jsjson.Obj("type", p.Type, "toolCallId", p.ToolCallID, "toolName", p.ToolName, "input", optAny(p.Input), "providerExecuted", optBool(p.ProviderExecuted))
	case PartToolResult:
		o = jsjson.Obj("type", p.Type, "toolCallId", p.ToolCallID, "toolName", p.ToolName, "output", p.Output)
	case PartToolApprovalResponse:
		o = jsjson.Obj("type", p.Type, "approvalId", p.ApprovalID, "approved", p.Approved, "reason", optStrPtr(p.Reason), "providerExecuted", optBool(p.ProviderExecuted))
	case PartToolApprovalRequest:
		o = jsjson.Obj("type", p.Type, "approvalId", p.ApprovalID, "toolCallId", p.ToolCallID, "isAutomatic", optBool(p.IsAutomatic), "signature", optStr(p.Signature))
	default:
		return nil, fmt.Errorf("provider: unknown part type %q", p.Type)
	}
	if p.ProviderOptions != nil {
		o.Set("providerOptions", p.ProviderOptions)
	}
	return o.MarshalJSON()
}

// UnmarshalJSON decodes a tool keeping the schema's key order.
func (t *Tool) UnmarshalJSON(b []byte) error {
	type alias Tool
	var a struct {
		alias
		InputSchema json.RawMessage `json:"inputSchema"`
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*t = Tool(a.alias)
	if len(a.InputSchema) > 0 {
		v, err := jsjson.Decode(a.InputSchema)
		if err != nil {
			return err
		}
		t.InputSchema = v
	}
	return nil
}

// UnmarshalJSON decodes a response format keeping the schema's key order.
func (r *ResponseFormat) UnmarshalJSON(b []byte) error {
	type alias ResponseFormat
	var a struct {
		alias
		Schema json.RawMessage `json:"schema"`
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*r = ResponseFormat(a.alias)
	if len(a.Schema) > 0 {
		v, err := jsjson.Decode(a.Schema)
		if err != nil {
			return err
		}
		r.Schema = v
	}
	return nil
}

// UnmarshalJSON parses a part; tool-call input is kept as a JS-like value.
func (p *Part) UnmarshalJSON(b []byte) error {
	type alias Part
	var a struct {
		alias
		Input json.RawMessage `json:"input"`
		Data  json.RawMessage `json:"data"`
		Image json.RawMessage `json:"image"`
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*p = Part(a.alias)
	if len(a.Input) > 0 {
		v, err := jsjson.Decode(a.Input)
		if err != nil {
			return err
		}
		p.Input = v
	}
	data := a.Data
	if p.Type == "image" {
		p.Type = PartFile
		data = a.Image
		if p.MediaType == "" {
			p.MediaType = "image"
		}
	}
	if len(data) > 0 {
		fd, err := parseFileData(data)
		if err != nil {
			return err
		}
		p.Data = fd
	}
	return nil
}

// parseFileData accepts a tagged {type,...} object, a base64 string, or a URL
// string ("http..."/"data:...").
func parseFileData(b json.RawMessage) (FileData, error) {
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return FileData{}, err
		}
		if len(s) > 5 && (s[:5] == "data:" || s[:5] == "http:" || s[:6] == "https:") {
			return FileData{Type: "url", URL: s}, nil
		}
		return FileData{Type: "data", Data: s}, nil
	}
	var fd struct {
		Type      string            `json:"type"`
		Data      string            `json:"data"`
		URL       string            `json:"url"`
		Reference map[string]string `json:"reference"`
		Text      string            `json:"text"`
	}
	if err := json.Unmarshal(b, &fd); err != nil {
		return FileData{}, err
	}
	return FileData(fd), nil
}

// UnmarshalJSON parses tagged file data.
func (f *FileData) UnmarshalJSON(b []byte) error {
	fd, err := parseFileData(b)
	if err != nil {
		return err
	}
	*f = fd
	return nil
}

// MarshalJSON renders a tool result output.
func (t ToolResultOutput) MarshalJSON() ([]byte, error) {
	var o *jsjson.Object
	switch t.Type {
	case "text", "error-text":
		o = jsjson.Obj("type", t.Type, "value", t.Value)
	case "json", "error-json":
		v := t.Value
		o = jsjson.Obj("type", t.Type, "value", v)
		if v == nil {
			o.Set("value", nil)
		}
	case "execution-denied":
		o = jsjson.Obj("type", t.Type, "reason", optStrPtr(t.Reason))
	case "content":
		items := t.Content
		if items == nil {
			items = []ToolResultContent{}
		}
		o = jsjson.Obj("type", t.Type, "value", items)
	default:
		o = jsjson.Obj("type", t.Type, "value", optAny(t.Value))
	}
	if t.ProviderOptions != nil {
		o.Set("providerOptions", t.ProviderOptions)
	}
	return o.MarshalJSON()
}

// UnmarshalJSON parses a tool result output.
func (t *ToolResultOutput) UnmarshalJSON(b []byte) error {
	var raw struct {
		Type            string          `json:"type"`
		Value           json.RawMessage `json:"value"`
		Reason          *string         `json:"reason"`
		ProviderOptions ProviderOptions `json:"providerOptions"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*t = ToolResultOutput{Type: raw.Type, Reason: raw.Reason, ProviderOptions: raw.ProviderOptions}
	if raw.Type == "content" {
		return json.Unmarshal(raw.Value, &t.Content)
	}
	if len(raw.Value) > 0 {
		v, err := jsjson.Decode(raw.Value)
		if err != nil {
			return err
		}
		t.Value = v
	}
	return nil
}

// MarshalJSON renders a content item of a tool result.
func (c ToolResultContent) MarshalJSON() ([]byte, error) {
	var o *jsjson.Object
	switch c.Type {
	case "text":
		o = jsjson.Obj("type", c.Type, "text", c.Text)
	case "file":
		switch c.Order {
		case OrderConverted:
			o = jsjson.Obj("type", c.Type, "mediaType", c.MediaType, "filename", optStr(c.Filename), "data", c.Data)
		case OrderFileData:
			o = jsjson.Obj("type", c.Type, "data", c.Data, "filename", optStr(c.Filename), "mediaType", c.MediaType)
		default:
			o = jsjson.Obj("type", c.Type, "data", c.Data, "mediaType", c.MediaType, "filename", optStr(c.Filename))
		}
	default:
		o = jsjson.Obj("type", c.Type, "kind", optStr(c.Kind))
	}
	if c.ProviderOptions != nil {
		o.Set("providerOptions", c.ProviderOptions)
	}
	return o.MarshalJSON()
}

// MarshalJSON renders a stream part / content item like the JS object.
func (s StreamPart) MarshalJSON() ([]byte, error) {
	o := jsjson.Obj("type", s.Type)
	set := func(k string, v any) {
		if !jsjson.IsUndefined(v) {
			o.Set(k, v)
		}
	}
	set("id", optStr(s.ID))
	set("delta", optStr(s.Delta))
	if s.Type == StreamTextDelta || s.Type == StreamReasoningDelta || s.Type == StreamToolInputDelta {
		o.Set("delta", s.Delta)
	}
	if s.Type == ContentText || s.Type == ContentReasoning {
		o.Set("text", s.Text)
	}
	set("approvalId", optStr(s.ApprovalID))
	set("toolCallId", optStr(s.ToolCallID))
	set("toolName", optStr(s.ToolName))
	if s.Type == StreamToolCall {
		o.Set("input", s.Input)
	}
	set("providerExecuted", optBool(s.ProviderExecuted))
	set("dynamic", optBool(s.Dynamic))
	set("title", optStr(s.Title))
	if s.Type == StreamToolResult {
		o.Set("result", s.Result)
	}
	set("isError", optBool(s.IsError))
	set("preliminary", optBool(s.Preliminary))
	set("kind", optStr(s.Kind))
	set("sourceType", optStr(s.SourceType))
	set("url", optStr(s.URL))
	set("mediaType", optStr(s.MediaType))
	set("filename", optStr(s.Filename))
	if s.Data != nil {
		o.Set("data", *s.Data)
	}
	if s.Type == StreamStreamStart {
		w := s.Warnings
		if w == nil {
			w = []Warning{}
		}
		o.Set("warnings", w)
	}
	if s.Timestamp != nil {
		o.Set("timestamp", s.Timestamp.UTC().Format("2006-01-02T15:04:05.000Z"))
	}
	set("modelId", optStr(s.ModelID))
	if s.FinishReason != nil {
		o.Set("finishReason", s.FinishReason)
	}
	if s.Usage != nil {
		o.Set("usage", s.Usage)
	}
	if s.Type == StreamRaw {
		o.Set("rawValue", s.RawValue)
	}
	if s.Type == StreamError {
		o.Set("error", errorValue(s.Error))
	}
	if s.ProviderMetadata != nil {
		o.Set("providerMetadata", s.ProviderMetadata)
	}
	return o.MarshalJSON()
}

// errorValue renders an error for JSON dumps as {name, message}.
func errorValue(e any) any {
	if err, ok := e.(error); ok {
		name := "Error"
		if n, ok := err.(NamedError); ok {
			name = n.Name()
		}
		return jsjson.Obj("name", name, "message", err.Error())
	}
	return e
}

// ErrorJSON renders an error for JSON dumps as {name, message}.
func ErrorJSON(e any) any { return errorValue(e) }

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}
