// Package api is the native client's view of the Alma backend: its JSON
// types and an HTTP/WebSocket client for 127.0.0.1:23001.
//
// Types mirror shared/types/chat.ts and electron/database-schema.ts. Fields the
// native client does not interpret are kept verbatim (Extra / Raw) so a
// message written back to the server loses nothing.
package api

import (
	"encoding/json"
)

// Thread is ChatThread (shared/types/chat.ts).
type Thread struct {
	ID                  string          `json:"id"`
	Title               string          `json:"title"`
	Model               string          `json:"model,omitempty"`
	Tools               json.RawMessage `json:"tools,omitempty"`
	ToolsCompactView    bool            `json:"toolsCompactView,omitempty"`
	PromptAppID         *string         `json:"promptAppId,omitempty"`
	WorkspaceID         *string         `json:"workspaceId,omitempty"`
	ArtifactWorkspaceID *string         `json:"artifactWorkspaceId,omitempty"`
	IsGenerating        bool            `json:"isGenerating"`
	IsFavorited         bool            `json:"isFavorited,omitempty"`
	IsFavoritePinned    bool            `json:"isFavoritePinned,omitempty"`
	FavoritePinnedOrder *float64        `json:"favoritePinnedOrder,omitempty"`
	SidebarPinSlot      *int            `json:"sidebarPinSlot,omitempty"`
	IsIncognito         bool            `json:"isIncognito,omitempty"`
	EnableArtifacts     bool            `json:"enableArtifacts,omitempty"`
	ParentThreadID      *string         `json:"parentThreadId,omitempty"` // a branch's source, or the chat a channel's /new continued
	ReasoningEffort     string          `json:"reasoningEffort,omitempty"`
	FastMode            *bool           `json:"fastMode,omitempty"`
	SkillIDs            json.RawMessage `json:"skillIds,omitempty"`
	Metadata            json.RawMessage `json:"metadata,omitempty"`
	CreatedAt           string          `json:"createdAt"`
	UpdatedAt           string          `json:"updatedAt"`
}

// ThreadWithMessages is ChatThreadWithMessages.
type ThreadWithMessages struct {
	Thread
	Messages []Message `json:"messages"`
	// A windowed read (ThreadWindow) carries where its messages sit on
	// the active path: MessagesOffset is the path index of the first,
	// MessagesTotal the path's length. Nil from a whole read or an older
	// server, which sends every message.
	MessagesOffset *int `json:"messagesOffset,omitempty"`
	MessagesTotal  *int `json:"messagesTotal,omitempty"`
}

// Message is ChatMessage: one persisted row wrapping a UIMessage.
type Message struct {
	ID               string    `json:"id"`
	ThreadID         string    `json:"threadId"`
	Message          UIMessage `json:"message"`
	Timestamp        string    `json:"timestamp"`
	Metadata         Meta      `json:"metadata"`
	CreatedAt        string    `json:"createdAt"`
	UpdatedAt        string    `json:"updatedAt"`
	ParentToolCallID *string   `json:"parentToolCallId,omitempty"`
	SlotID           *string   `json:"slotId,omitempty"`
}

// Role of the wrapped UIMessage.
func (m *Message) Role() string { return m.Message.Role }

// UIMessage is the Vercel AI SDK v5 UIMessage.
type UIMessage struct {
	ID       string          `json:"id"`
	Role     string          `json:"role"`
	Parts    []Part          `json:"parts"`
	Metadata json.RawMessage `json:"metadata,omitempty"`
}

// Part is one UIMessage part. Common fields are decoded; Raw keeps the whole
// part so renderers can read type-specific fields.
type Part struct {
	Type string `json:"-"`
	// text / reasoning
	Text  string `json:"-"`
	State string `json:"-"`
	// tool-* / dynamic-tool
	ToolCallID string          `json:"-"`
	ToolName   string          `json:"-"`
	Input      json.RawMessage `json:"-"`
	Output     json.RawMessage `json:"-"`
	ErrorText  string          `json:"-"`
	// file
	MediaType string `json:"-"`
	URL       string `json:"-"`
	Filename  string `json:"-"`
	// streamingOutput: live stdout/stderr tails of a running tool (bash).
	Stream *StreamOutput `json:"-"`

	Raw json.RawMessage `json:"-"`
}

// StreamOutput is a tool part's streamingOutput.
type StreamOutput struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
}

type partFields struct {
	Type       string          `json:"type"`
	Text       string          `json:"text"`
	State      string          `json:"state"`
	ToolCallID string          `json:"toolCallId"`
	ToolName   string          `json:"toolName"`
	Input      json.RawMessage `json:"input"`
	Output     json.RawMessage `json:"output"`
	ErrorText  string          `json:"errorText"`
	MediaType  string          `json:"mediaType"`
	URL        string          `json:"url"`
	Filename   string          `json:"filename"`
	Stream     *StreamOutput   `json:"streamingOutput"`
}

func (p *Part) UnmarshalJSON(b []byte) error {
	var f partFields
	if err := json.Unmarshal(b, &f); err != nil {
		return err
	}
	*p = Part{
		Type: f.Type, Text: f.Text, State: f.State,
		ToolCallID: f.ToolCallID, ToolName: f.ToolName, Input: f.Input, Output: f.Output, ErrorText: f.ErrorText,
		MediaType: f.MediaType, URL: f.URL, Filename: f.Filename, Stream: f.Stream,
		Raw: append(json.RawMessage(nil), b...),
	}
	return nil
}

func (p Part) MarshalJSON() ([]byte, error) {
	m := map[string]any{}
	if len(p.Raw) > 0 {
		if err := json.Unmarshal(p.Raw, &m); err != nil {
			return nil, err
		}
	}
	m["type"] = p.Type
	set := func(k, v string) {
		if v != "" {
			m[k] = v
		}
	}
	setRaw := func(k string, v json.RawMessage) {
		if len(v) > 0 {
			m[k] = v
		}
	}
	if p.Type == "text" || p.Type == "reasoning" {
		m["text"] = p.Text
	}
	set("state", p.State)
	set("toolCallId", p.ToolCallID)
	set("toolName", p.ToolName)
	setRaw("input", p.Input)
	setRaw("output", p.Output)
	set("errorText", p.ErrorText)
	set("mediaType", p.MediaType)
	set("url", p.URL)
	set("filename", p.Filename)
	if p.Stream != nil {
		m["streamingOutput"] = p.Stream
	}
	return json.Marshal(m)
}

// Merge shallow-merges JSON fields into the part (Object.assign).
func (p *Part) Merge(updates map[string]json.RawMessage) error {
	b, err := p.MarshalJSON()
	if err != nil {
		return err
	}
	m := map[string]json.RawMessage{}
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	for k, v := range updates {
		if len(v) == 0 {
			delete(m, k)
		} else {
			m[k] = v
		}
	}
	b, err = json.Marshal(m)
	if err != nil {
		return err
	}
	return p.UnmarshalJSON(b)
}

// IsToolPrefixed reports a tool-<name> part (dynamic-tool excluded), the
// parts the delta protocol's tool_* deltas apply to.
func (p *Part) IsToolPrefixed() bool { return len(p.Type) > 5 && p.Type[:5] == "tool-" }

// IsTool reports whether the part is a tool call (tool-<name> or dynamic-tool).
func (p *Part) IsTool() bool {
	return p.Type == "dynamic-tool" || (len(p.Type) > 5 && p.Type[:5] == "tool-")
}

// Tool returns the tool's name.
func (p *Part) Tool() string {
	if p.Type == "dynamic-tool" {
		return p.ToolName
	}
	if p.IsTool() {
		return p.Type[5:]
	}
	return ""
}

// Meta is ChatMessageMetadata. The fields the client reasons about are
// typed; everything else round-trips through Extra.
type Meta struct {
	SlotID             string
	Depth              *int
	VersionIndex       *int
	VersionCount       *int
	OptimisticID       string
	FromNewChatPreview bool
	Extra              map[string]json.RawMessage
}

var metaKeys = []string{"slotId", "depth", "versionIndex", "versionCount", "optimisticId", "fromNewChatPreview"}

func (m *Meta) UnmarshalJSON(b []byte) error {
	*m = Meta{}
	if string(b) == "null" {
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	str := func(k string) string {
		var s string
		if v, ok := raw[k]; ok {
			_ = json.Unmarshal(v, &s)
		}
		return s
	}
	num := func(k string) *int {
		v, ok := raw[k]
		if !ok || string(v) == "null" {
			return nil
		}
		var f float64
		if json.Unmarshal(v, &f) != nil {
			return nil
		}
		n := int(f)
		return &n
	}
	m.SlotID = str("slotId")
	m.OptimisticID = str("optimisticId")
	m.Depth = num("depth")
	m.VersionIndex = num("versionIndex")
	m.VersionCount = num("versionCount")
	if v, ok := raw["fromNewChatPreview"]; ok {
		_ = json.Unmarshal(v, &m.FromNewChatPreview)
	}
	for _, k := range metaKeys {
		delete(raw, k)
	}
	if len(raw) > 0 {
		m.Extra = raw
	}
	return nil
}

func (m Meta) MarshalJSON() ([]byte, error) {
	out := map[string]any{}
	for k, v := range m.Extra {
		out[k] = v
	}
	if m.SlotID != "" {
		out["slotId"] = m.SlotID
	}
	if m.Depth != nil {
		out["depth"] = *m.Depth
	}
	if m.VersionIndex != nil {
		out["versionIndex"] = *m.VersionIndex
	}
	if m.VersionCount != nil {
		out["versionCount"] = *m.VersionCount
	}
	if m.OptimisticID != "" {
		out["optimisticId"] = m.OptimisticID
	}
	if m.FromNewChatPreview {
		out["fromNewChatPreview"] = true
	}
	return json.Marshal(out)
}

// Get decodes an extra metadata field into v, reporting whether it was set.
func (m *Meta) Get(key string, v any) bool {
	raw, ok := m.Extra[key]
	if !ok {
		return false
	}
	return json.Unmarshal(raw, v) == nil
}

// Merge spreads fields over the metadata ({...meta, ...updates}).
func (m *Meta) Merge(updates map[string]json.RawMessage) error {
	b, err := m.MarshalJSON()
	if err != nil {
		return err
	}
	all := map[string]json.RawMessage{}
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	for k, v := range updates {
		all[k] = v
	}
	b, err = json.Marshal(all)
	if err != nil {
		return err
	}
	return m.UnmarshalJSON(b)
}

// Clone deep-copies a message so accumulators never alias rendered state.
func (m Message) Clone() Message {
	out := m
	out.Message.Parts = append([]Part(nil), m.Message.Parts...)
	for i := range out.Message.Parts {
		if s := out.Message.Parts[i].Stream; s != nil {
			c := *s
			out.Message.Parts[i].Stream = &c
		}
	}
	if m.Metadata.Extra != nil {
		out.Metadata.Extra = make(map[string]json.RawMessage, len(m.Metadata.Extra))
		for k, v := range m.Metadata.Extra {
			out.Metadata.Extra[k] = v
		}
	}
	return out
}
