package ai

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// JS value conventions of the UI-message layer.
//
// Fields typed `any` that hold arbitrary JSON (tool input/output/rawInput,
// data part data, message metadata) use nil for JS `undefined` (the key is
// absent) and JSNull for an explicit JSON null. Nested nulls inside objects
// and arrays stay plain nil, as jsjson.Decode produces them.

type jsNullT struct{}

// MarshalJSON renders null.
func (jsNullT) MarshalJSON() ([]byte, error) { return []byte("null"), nil }

// JSNull is an explicit JSON null in a UI-layer `any` field.
var JSNull any = jsNullT{}

// IsJSNull reports v == JSNull.
func IsJSNull(v any) bool { _, ok := v.(jsNullT); return ok }

// isNullish is JS `v == null` under the UI-layer convention.
func isNullish(v any) bool { return v == nil || IsJSNull(v) || jsjson.IsUndefined(v) }

// fromJSValue maps a jsjson-decoded / StreamPart value onto the UI-layer
// convention: nil (JSON null) becomes JSNull, Undefined becomes nil.
func fromJSValue(v any) any {
	if v == nil {
		return JSNull
	}
	if jsjson.IsUndefined(v) {
		return nil
	}
	return v
}

// toJSValue maps a UI-layer value onto the jsjson convention: nil becomes
// Undefined, JSNull becomes nil.
func toJSValue(v any) any {
	if v == nil {
		return jsjson.Undefined
	}
	if IsJSNull(v) {
		return nil
	}
	return v
}

// cloneJS deep-copies a JSON-like value (structuredClone).
func cloneJS(v any) any {
	switch t := v.(type) {
	case *jsjson.Object:
		if t == nil {
			return t
		}
		o := jsjson.NewObject()
		for _, k := range t.Keys() {
			x, _ := t.Get(k)
			o.Set(k, cloneJS(x))
		}
		return o
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = cloneJS(x)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = cloneJS(x)
		}
		return out
	}
	return v
}

func cloneObj(o *jsjson.Object) *jsjson.Object {
	if o == nil {
		return nil
	}
	return cloneJS(o).(*jsjson.Object)
}

func clonePM(pm provider.ProviderMetadata) provider.ProviderMetadata {
	if pm == nil {
		return nil
	}
	out := make(provider.ProviderMetadata, len(pm))
	for k, v := range pm {
		out[k] = cloneObj(v)
	}
	return out
}

// UI tool part states.
const (
	ToolStateInputStreaming    = "input-streaming"
	ToolStateInputAvailable    = "input-available"
	ToolStateApprovalRequested = "approval-requested"
	ToolStateApprovalResponded = "approval-responded"
	ToolStateOutputAvailable   = "output-available"
	ToolStateOutputError       = "output-error"
	ToolStateOutputDenied      = "output-denied"
)

// UIMessage is the ai UIMessage: {id, role, metadata?, parts}.
type UIMessage struct {
	ID   string
	Role string // system | user | assistant
	// Metadata is nil when undefined (JSNull for null).
	Metadata any
	Parts    []UIMessagePart
}

// UIToolApproval is a tool part's approval.
type UIToolApproval struct {
	ID          string
	Approved    *bool
	Reason      *string
	IsAutomatic *bool
	Signature   *string
}

// UIMessagePart is one part of a UIMessage, a flat union keyed by Type:
//
//	text{text, state?, providerMetadata?}
//	custom{kind, providerMetadata?}
//	reasoning{text, state?, providerMetadata?}
//	source-url{sourceId, url, title?, providerMetadata?}
//	source-document{sourceId, mediaType, title, filename?, providerMetadata?}
//	file{mediaType, filename?, url, providerReference?, providerMetadata?}
//	reasoning-file{mediaType, url, providerMetadata?}
//	step-start{}
//	data-NAME{id?, data}
//	tool-NAME / dynamic-tool{toolName (dynamic only), toolCallId, state,
//	  title?, toolMetadata?, providerExecuted?, input?, output?, errorText?,
//	  rawInput?, callProviderMetadata?, resultProviderMetadata?,
//	  preliminary?, approval?}
type UIMessagePart struct {
	Type string

	Text  string
	State string // "" = undefined

	ProviderMetadata provider.ProviderMetadata

	Kind string

	SourceID  string
	URL       string
	Title     *string
	MediaType string
	Filename  *string
	// FilenameFirst keeps a file part's key order when its source object
	// wrote filename before mediaType (send-photo's injected part does);
	// the AI SDK order is mediaType, filename.
	FilenameFirst bool
	// ProviderReference is the file part's provider reference
	// (Record<string,string>) or nil.
	ProviderReference map[string]string

	// data parts
	DataID *string
	Data   any // nil = undefined, JSNull = null

	// tool parts
	ToolName               string // dynamic-tool only
	ToolCallID             string
	ToolMetadata           *jsjson.Object
	ProviderExecuted       *bool
	Input                  any // nil = undefined, JSNull = null
	Output                 any // nil = undefined (null in output-available), JSNull = null
	RawInput               any // nil = undefined, JSNull = null
	ErrorText              *string
	CallProviderMetadata   provider.ProviderMetadata
	ResultProviderMetadata provider.ProviderMetadata
	Preliminary            *bool
	Approval               *UIToolApproval

	// Extra holds keys this port does not model; they round-trip as is.
	Extra *jsjson.Object
}

// IsToolUIPart reports a static (tool-*) or dynamic tool part.
func (p *UIMessagePart) IsToolUIPart() bool { return p.IsStaticToolUIPart() || p.Type == "dynamic-tool" }

// IsStaticToolUIPart reports a tool-* part.
func (p *UIMessagePart) IsStaticToolUIPart() bool { return strings.HasPrefix(p.Type, "tool-") }

// IsDataUIPart reports a data-* part.
func (p *UIMessagePart) IsDataUIPart() bool { return strings.HasPrefix(p.Type, "data-") }

// GetToolName returns the tool name of a static or dynamic tool part.
func (p *UIMessagePart) GetToolName() string {
	if p.Type == "dynamic-tool" {
		return p.ToolName
	}
	return GetStaticToolName(p.Type)
}

// GetStaticToolName mirrors getStaticToolName: "tool-a-b" -> "a-b".
func GetStaticToolName(typ string) string {
	i := strings.IndexByte(typ, '-')
	if i < 0 {
		return ""
	}
	return typ[i+1:]
}

// Clone deep-copies the part (structuredClone).
func (p UIMessagePart) Clone() UIMessagePart {
	q := p
	q.ProviderMetadata = clonePM(p.ProviderMetadata)
	q.CallProviderMetadata = clonePM(p.CallProviderMetadata)
	q.ResultProviderMetadata = clonePM(p.ResultProviderMetadata)
	q.ToolMetadata = cloneObj(p.ToolMetadata)
	q.Input = cloneJS(p.Input)
	q.Output = cloneJS(p.Output)
	q.RawInput = cloneJS(p.RawInput)
	q.Data = cloneJS(p.Data)
	q.Extra = cloneObj(p.Extra)
	if p.ProviderReference != nil {
		q.ProviderReference = make(map[string]string, len(p.ProviderReference))
		for k, v := range p.ProviderReference {
			q.ProviderReference[k] = v
		}
	}
	if p.Approval != nil {
		a := *p.Approval
		q.Approval = &a
	}
	return q
}

// Clone deep-copies the message (structuredClone).
func (m UIMessage) Clone() UIMessage {
	q := m
	q.Metadata = cloneJS(m.Metadata)
	if m.Parts != nil {
		q.Parts = make([]UIMessagePart, len(m.Parts))
		for i, p := range m.Parts {
			q.Parts[i] = p.Clone()
		}
	}
	return q
}

func setPM(o *jsjson.Object, k string, pm provider.ProviderMetadata) {
	if pm != nil {
		o.Set(k, pm)
	}
}

// MarshalJSON renders the part like the JS object (undefined keys omitted).
func (p UIMessagePart) MarshalJSON() ([]byte, error) {
	o := jsjson.Obj("type", p.Type)
	switch {
	case p.Type == "text" || p.Type == "reasoning":
		o.Set("text", p.Text)
		if p.State != "" {
			o.Set("state", p.State)
		}
		setPM(o, "providerMetadata", p.ProviderMetadata)
	case p.Type == "custom":
		o.Set("kind", p.Kind)
		setPM(o, "providerMetadata", p.ProviderMetadata)
	case p.Type == "source-url":
		o.Set("sourceId", p.SourceID)
		o.Set("url", p.URL)
		if p.Title != nil {
			o.Set("title", *p.Title)
		}
		setPM(o, "providerMetadata", p.ProviderMetadata)
	case p.Type == "source-document":
		o.Set("sourceId", p.SourceID)
		o.Set("mediaType", p.MediaType)
		if p.Title != nil {
			o.Set("title", *p.Title)
		}
		if p.Filename != nil {
			o.Set("filename", *p.Filename)
		}
		setPM(o, "providerMetadata", p.ProviderMetadata)
	case p.Type == "file" || p.Type == "reasoning-file":
		if p.FilenameFirst && p.Filename != nil {
			o.Set("filename", *p.Filename)
		}
		o.Set("mediaType", p.MediaType)
		if p.Filename != nil && !p.FilenameFirst {
			o.Set("filename", *p.Filename)
		}
		o.Set("url", p.URL)
		if p.ProviderReference != nil {
			ref := jsjson.NewObject()
			for _, k := range sortedKeys(p.ProviderReference) {
				ref.Set(k, p.ProviderReference[k])
			}
			o.Set("providerReference", ref)
		}
		setPM(o, "providerMetadata", p.ProviderMetadata)
	case p.Type == "step-start":
	case p.IsDataUIPart():
		if p.DataID != nil {
			o.Set("id", *p.DataID)
		}
		o.Set("data", toJSValue(p.Data))
		if p.Data == nil {
			o.Set("data", nil)
		}
	case p.IsToolUIPart():
		if p.Type == "dynamic-tool" {
			o.Set("toolName", p.ToolName)
		}
		o.Set("toolCallId", p.ToolCallID)
		o.Set("state", p.State)
		if p.Title != nil {
			o.Set("title", *p.Title)
		}
		if p.ToolMetadata != nil {
			o.Set("toolMetadata", p.ToolMetadata)
		}
		if p.ProviderExecuted != nil {
			o.Set("providerExecuted", *p.ProviderExecuted)
		}
		if p.Input != nil {
			o.Set("input", toJSValue(p.Input))
		}
		if p.Output != nil {
			o.Set("output", toJSValue(p.Output))
		} else if p.State == ToolStateOutputAvailable {
			o.Set("output", nil)
		}
		if p.ErrorText != nil {
			o.Set("errorText", *p.ErrorText)
		}
		if p.RawInput != nil {
			o.Set("rawInput", toJSValue(p.RawInput))
		}
		setPM(o, "callProviderMetadata", p.CallProviderMetadata)
		setPM(o, "resultProviderMetadata", p.ResultProviderMetadata)
		if p.Preliminary != nil {
			o.Set("preliminary", *p.Preliminary)
		}
		if p.Approval != nil {
			a := jsjson.Obj("id", p.Approval.ID)
			if p.Approval.Approved != nil {
				a.Set("approved", *p.Approval.Approved)
			}
			if p.Approval.Reason != nil {
				a.Set("reason", *p.Approval.Reason)
			}
			if p.Approval.IsAutomatic != nil {
				a.Set("isAutomatic", *p.Approval.IsAutomatic)
			}
			if p.Approval.Signature != nil {
				a.Set("signature", *p.Approval.Signature)
			}
			o.Set("approval", a)
		}
	}
	if p.Extra != nil {
		for _, k := range p.Extra.Keys() {
			if !o.Has(k) {
				v, _ := p.Extra.Get(k)
				o.Set(k, v)
			}
		}
	}
	return o.MarshalJSON()
}

func sortedKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sortStrings(ks)
	return ks
}

// objReader pulls typed fields out of a decoded JS object, recording the
// keys it consumed so the rest can land in Extra.
type objReader struct {
	o    *jsjson.Object
	used map[string]bool
	err  error
}

func (r *objReader) raw(k string) (any, bool) {
	r.used[k] = true
	return r.o.Get(k)
}

func (r *objReader) str(k string) string {
	v, ok := r.raw(k)
	if !ok || v == nil {
		return ""
	}
	s, isStr := v.(string)
	if !isStr && r.err == nil {
		r.err = fmt.Errorf("ui message: %s must be a string", k)
	}
	return s
}

func (r *objReader) strPtr(k string) *string {
	v, ok := r.raw(k)
	if !ok || v == nil {
		return nil
	}
	s, isStr := v.(string)
	if !isStr {
		if r.err == nil {
			r.err = fmt.Errorf("ui message: %s must be a string", k)
		}
		return nil
	}
	return &s
}

func (r *objReader) boolPtr(k string) *bool {
	v, ok := r.raw(k)
	if !ok || v == nil {
		return nil
	}
	b, isBool := v.(bool)
	if !isBool {
		if r.err == nil {
			r.err = fmt.Errorf("ui message: %s must be a boolean", k)
		}
		return nil
	}
	return &b
}

// value returns a JSON value under the UI-layer convention (absent -> nil,
// null -> JSNull).
func (r *objReader) value(k string) any {
	v, ok := r.raw(k)
	if !ok {
		return nil
	}
	return fromJSValue(v)
}

func (r *objReader) obj(k string) *jsjson.Object {
	v, ok := r.raw(k)
	if !ok || v == nil {
		return nil
	}
	o, isObj := v.(*jsjson.Object)
	if !isObj && r.err == nil {
		r.err = fmt.Errorf("ui message: %s must be an object", k)
	}
	return o
}

func (r *objReader) pm(k string) provider.ProviderMetadata {
	o := r.obj(k)
	if o == nil {
		return nil
	}
	pm := provider.ProviderMetadata{}
	for _, name := range o.Keys() {
		v, _ := o.Get(name)
		inner, _ := v.(*jsjson.Object)
		pm[name] = inner
	}
	return pm
}

func (r *objReader) extra() *jsjson.Object {
	var ex *jsjson.Object
	for _, k := range r.o.Keys() {
		if r.used[k] {
			continue
		}
		if ex == nil {
			ex = jsjson.NewObject()
		}
		v, _ := r.o.Get(k)
		ex.Set(k, v)
	}
	return ex
}

func newObjReader(b []byte) (*objReader, error) {
	v, err := jsjson.Decode(b)
	if err != nil {
		return nil, err
	}
	o, ok := v.(*jsjson.Object)
	if !ok {
		return nil, fmt.Errorf("ui message: expected an object, got %s", string(b))
	}
	return &objReader{o: o, used: map[string]bool{}}, nil
}

// keyBefore reports that o holds a before b (or a without b).
func keyBefore(o *jsjson.Object, a, b string) bool {
	for _, k := range o.Keys() {
		switch k {
		case a:
			return true
		case b:
			return false
		}
	}
	return false
}

// UnmarshalJSON parses a JS-shaped part.
func (p *UIMessagePart) UnmarshalJSON(b []byte) error {
	r, err := newObjReader(b)
	if err != nil {
		return err
	}
	*p = UIMessagePart{Type: r.str("type")}
	switch {
	case p.Type == "text" || p.Type == "reasoning":
		p.Text = r.str("text")
		p.State = r.str("state")
		p.ProviderMetadata = r.pm("providerMetadata")
	case p.Type == "custom":
		p.Kind = r.str("kind")
		p.ProviderMetadata = r.pm("providerMetadata")
	case p.Type == "source-url":
		p.SourceID = r.str("sourceId")
		p.URL = r.str("url")
		p.Title = r.strPtr("title")
		p.ProviderMetadata = r.pm("providerMetadata")
	case p.Type == "source-document":
		p.SourceID = r.str("sourceId")
		p.MediaType = r.str("mediaType")
		p.Title = r.strPtr("title")
		p.Filename = r.strPtr("filename")
		p.ProviderMetadata = r.pm("providerMetadata")
	case p.Type == "file" || p.Type == "reasoning-file":
		p.MediaType = r.str("mediaType")
		p.Filename = r.strPtr("filename")
		p.FilenameFirst = p.Filename != nil && keyBefore(r.o, "filename", "mediaType")
		p.URL = r.str("url")
		if ref := r.obj("providerReference"); ref != nil {
			p.ProviderReference = map[string]string{}
			for _, k := range ref.Keys() {
				p.ProviderReference[k] = ref.GetString(k)
			}
		}
		p.ProviderMetadata = r.pm("providerMetadata")
	case p.Type == "step-start":
	case p.IsDataUIPart():
		p.DataID = r.strPtr("id")
		p.Data = r.value("data")
	case p.IsToolUIPart():
		if p.Type == "dynamic-tool" {
			p.ToolName = r.str("toolName")
		}
		p.ToolCallID = r.str("toolCallId")
		p.State = r.str("state")
		p.Title = r.strPtr("title")
		p.ToolMetadata = r.obj("toolMetadata")
		p.ProviderExecuted = r.boolPtr("providerExecuted")
		p.Input = r.value("input")
		p.Output = r.value("output")
		p.ErrorText = r.strPtr("errorText")
		p.RawInput = r.value("rawInput")
		p.CallProviderMetadata = r.pm("callProviderMetadata")
		p.ResultProviderMetadata = r.pm("resultProviderMetadata")
		p.Preliminary = r.boolPtr("preliminary")
		if a := r.obj("approval"); a != nil {
			ar := &objReader{o: a, used: map[string]bool{}}
			p.Approval = &UIToolApproval{ID: ar.str("id"), Approved: ar.boolPtr("approved"),
				Reason: ar.strPtr("reason"), IsAutomatic: ar.boolPtr("isAutomatic"), Signature: ar.strPtr("signature")}
			if ar.err != nil && r.err == nil {
				r.err = ar.err
			}
		}
	}
	p.Extra = r.extra()
	return r.err
}

// MarshalJSON renders the message like the JS object.
func (m UIMessage) MarshalJSON() ([]byte, error) {
	o := jsjson.Obj("id", m.ID, "role", m.Role)
	if m.Metadata != nil {
		o.Set("metadata", toJSValue(m.Metadata))
	}
	parts := m.Parts
	if parts == nil {
		parts = []UIMessagePart{}
	}
	o.Set("parts", parts)
	return o.MarshalJSON()
}

// UnmarshalJSON parses a JS-shaped message.
func (m *UIMessage) UnmarshalJSON(b []byte) error {
	var raw struct {
		ID       string          `json:"id"`
		Role     string          `json:"role"`
		Metadata json.RawMessage `json:"metadata"`
		Parts    []UIMessagePart `json:"parts"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*m = UIMessage{ID: raw.ID, Role: raw.Role, Parts: raw.Parts}
	if len(raw.Metadata) > 0 {
		v, err := jsjson.Decode(raw.Metadata)
		if err != nil {
			return err
		}
		m.Metadata = fromJSValue(v)
	}
	return nil
}
