package anthropic

import (
	"encoding/json"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// thinkingOptions is the thinking discriminated union.
type thinkingOptions struct {
	Type         string   `json:"type"`
	Display      string   `json:"display,omitempty"`
	BudgetTokens *float64 `json:"budgetTokens,omitempty"`
}

type cacheControlOptions struct {
	Type string  `json:"type"`
	TTL  *string `json:"ttl,omitempty"`
}

type mcpServerOptions struct {
	Type               string  `json:"type"`
	Name               string  `json:"name"`
	URL                string  `json:"url"`
	AuthorizationToken *string `json:"authorizationToken"`
	ToolConfiguration  *struct {
		Enabled      *bool    `json:"enabled"`
		AllowedTools []string `json:"allowedTools"`
	} `json:"toolConfiguration"`
}

type skillOptions struct {
	Type              string            `json:"type"`
	SkillID           string            `json:"skillId"`
	ProviderReference map[string]string `json:"providerReference"`
	Version           *string           `json:"version"`
}

type taskBudgetOptions struct {
	Type      string   `json:"type"`
	Total     float64  `json:"total"`
	Remaining *float64 `json:"remaining"`
}

type fallbackOptions struct {
	Model        string         `json:"model"`
	MaxTokens    *float64       `json:"max_tokens"`
	Thinking     *jsjson.Object `json:"thinking"`
	OutputConfig *jsjson.Object `json:"output_config"`
	Speed        string         `json:"speed"`
}

// languageModelOptions is anthropicLanguageModelOptions.
type languageModelOptions struct {
	SendReasoning          *bool                `json:"sendReasoning"`
	StructuredOutputMode   string               `json:"structuredOutputMode"`
	Thinking               *thinkingOptions     `json:"thinking"`
	DisableParallelToolUse *bool                `json:"disableParallelToolUse"`
	CacheControl           *cacheControlOptions `json:"cacheControl"`
	Metadata               *struct {
		UserID *string `json:"userId"`
	} `json:"metadata"`
	MCPServers []mcpServerOptions `json:"mcpServers"`
	Container  *struct {
		ID     *string        `json:"id"`
		Skills []skillOptions `json:"skills"`
	} `json:"container"`
	ToolStreaming     *bool              `json:"toolStreaming"`
	Effort            string             `json:"effort"`
	TaskBudget        *taskBudgetOptions `json:"taskBudget"`
	Speed             string             `json:"speed"`
	InferenceGeo      string             `json:"inferenceGeo"`
	Fallbacks         []fallbackOptions  `json:"fallbacks"`
	AnthropicBeta     []string           `json:"anthropicBeta"`
	ContextManagement *struct {
		Edits []*jsjson.Object `json:"edits"`
	} `json:"contextManagement"`

	// raw is the merged options object (for nullish fields whose null must
	// survive into the request body).
	raw *jsjson.Object
}

func oneOf(v string, allowed ...string) bool {
	if v == "" {
		return true
	}
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

func (o *languageModelOptions) validate() bool {
	if !oneOf(o.StructuredOutputMode, "outputFormat", "jsonTool", "auto") ||
		!oneOf(o.Effort, "low", "medium", "high", "xhigh", "max") ||
		!oneOf(o.Speed, "fast", "standard") ||
		!oneOf(o.InferenceGeo, "us", "global") {
		return false
	}
	if t := o.Thinking; t != nil {
		switch t.Type {
		case "adaptive":
			if !oneOf(t.Display, "omitted", "summarized") {
				return false
			}
		case "enabled", "disabled":
		default:
			return false
		}
	}
	if c := o.CacheControl; c != nil {
		if c.Type != "ephemeral" || (c.TTL != nil && *c.TTL != "5m" && *c.TTL != "1h") {
			return false
		}
	}
	if b := o.TaskBudget; b != nil {
		if b.Type != "tokens" || b.Total < 20000 || b.Total != float64(int64(b.Total)) {
			return false
		}
		if b.Remaining != nil && (*b.Remaining < 0 || *b.Remaining != float64(int64(*b.Remaining))) {
			return false
		}
	}
	for _, s := range o.MCPServers {
		if s.Type != "url" {
			return false
		}
	}
	if o.Container != nil {
		for _, s := range o.Container.Skills {
			if s.Type != "anthropic" && s.Type != "custom" {
				return false
			}
		}
	}
	for _, f := range o.Fallbacks {
		if !oneOf(f.Speed, "fast", "standard") {
			return false
		}
	}
	if o.ContextManagement != nil {
		if o.ContextManagement.Edits == nil {
			return false
		}
		for _, e := range o.ContextManagement.Edits {
			if e == nil {
				return false
			}
			switch e.GetString("type") {
			case "clear_tool_uses_20250919", "clear_thinking_20251015", "compact_20260112":
			default:
				return false
			}
		}
	}
	return true
}

func invalidOptions(name string) error {
	return provider.InvalidArgumentError("providerOptions", "invalid "+name+" provider options")
}

func checkOptions(obj *jsjson.Object, name string) error {
	var o languageModelOptions
	if err := json.Unmarshal(jsjson.MustMarshal(obj), &o); err != nil || !o.validate() {
		return invalidOptions(name)
	}
	return nil
}

// parseOptions mirrors parsing 'anthropic' plus the custom provider key and
// merging them with Object.assign. used reports whether the custom key was
// present.
func parseOptions(po provider.ProviderOptions, customName string) (*languageModelOptions, bool, error) {
	merged := jsjson.NewObject()
	used := false
	names := []string{"anthropic"}
	if customName != "anthropic" {
		names = append(names, customName)
	}
	for _, n := range names {
		obj := po.Get(n)
		if obj == nil {
			continue
		}
		if err := checkOptions(obj, n); err != nil {
			return nil, false, err
		}
		if n != "anthropic" {
			used = true
		}
		for _, k := range obj.Keys() {
			v, _ := obj.Get(k)
			merged.Set(k, v)
		}
	}
	var o languageModelOptions
	if err := json.Unmarshal(jsjson.MustMarshal(merged), &o); err != nil {
		return nil, false, invalidOptions("anthropic")
	}
	o.raw = merged
	return &o, used, nil
}

// filePartOptions is anthropicFilePartProviderOptions.
type filePartOptions struct {
	ContainerUpload *bool `json:"containerUpload"`
	Citations       *struct {
		Enabled bool `json:"enabled"`
	} `json:"citations"`
	Title   *string `json:"title"`
	Context *string `json:"context"`
}

func parseFilePartOptions(po provider.ProviderOptions) (*filePartOptions, error) {
	obj := po.Get("anthropic")
	var o filePartOptions
	if obj == nil {
		return &o, nil
	}
	if err := json.Unmarshal(jsjson.MustMarshal(obj), &o); err != nil {
		return nil, invalidOptions("anthropic")
	}
	return &o, nil
}

// reasoningMetadata is anthropicReasoningMetadataSchema.
type reasoningMetadata struct {
	Signature    *string `json:"signature"`
	RedactedData *string `json:"redactedData"`
}

func parseReasoningMetadata(po provider.ProviderOptions) (*reasoningMetadata, error) {
	obj := po.Get("anthropic")
	if obj == nil {
		return nil, nil
	}
	var o reasoningMetadata
	if err := json.Unmarshal(jsjson.MustMarshal(obj), &o); err != nil {
		return nil, invalidOptions("anthropic")
	}
	return &o, nil
}
