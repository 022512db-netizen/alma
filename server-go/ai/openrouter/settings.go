package openrouter

import (
	"github.com/yetone/alma/server-go/ai/jsjson"
)

// ChatSettings are OpenRouterChatSettings. Free-form values (LogitBias,
// Reasoning, Usage, Plugins, WebSearchOptions, Provider, Debug,
// CacheControl, ExtraBody) are JS-like JSON values (*jsjson.Object, []any,
// float64, ...) sent as given.
type ChatSettings struct {
	Models    []string
	LogitBias any
	// Logprobs is true/false or a number of top logprobs.
	Logprobs          any
	User              *string
	ParallelToolCalls *bool
	MaxTokens         *int
	Temperature       *float64
	TopP              *float64
	FrequencyPenalty  *float64
	PresencePenalty   *float64
	TopK              *float64
	// StructuredOutputsStrict is structuredOutputs.strict (default true).
	StructuredOutputsStrict *bool
	IncludeReasoning        *bool
	Reasoning               any
	Usage                   any
	Plugins                 any
	WebSearchOptions        any
	Provider                any
	Debug                   any
	CacheControl            any
	ExtraBody               *jsjson.Object
}

// UnmarshalJSON reads the TS settings object (camelCase keys, plus the
// snake_case web_search_options and cache_control).
func (s *ChatSettings) UnmarshalJSON(b []byte) error {
	v, err := jsjson.Decode(b)
	if err != nil {
		return err
	}
	o, _ := v.(*jsjson.Object)
	*s = ChatSettings{}
	if o == nil {
		return nil
	}
	get := func(k string) any {
		x, ok := o.Get(k)
		if !ok {
			return nil
		}
		return x
	}
	num := func(k string) *float64 {
		if f, ok := get(k).(float64); ok {
			return &f
		}
		return nil
	}
	boolean := func(k string) *bool {
		if f, ok := get(k).(bool); ok {
			return &f
		}
		return nil
	}
	if arr, ok := get("models").([]any); ok {
		for _, m := range arr {
			if str, ok := m.(string); ok {
				s.Models = append(s.Models, str)
			}
		}
	}
	s.LogitBias = get("logitBias")
	s.Logprobs = get("logprobs")
	if u, ok := get("user").(string); ok {
		s.User = &u
	}
	s.ParallelToolCalls = boolean("parallelToolCalls")
	if f := num("maxTokens"); f != nil {
		n := int(*f)
		s.MaxTokens = &n
	}
	s.Temperature = num("temperature")
	s.TopP = num("topP")
	s.FrequencyPenalty = num("frequencyPenalty")
	s.PresencePenalty = num("presencePenalty")
	s.TopK = num("topK")
	if so, ok := get("structuredOutputs").(*jsjson.Object); ok {
		if st, ok := so.Get("strict"); ok {
			if b, ok := st.(bool); ok {
				s.StructuredOutputsStrict = &b
			}
		}
	}
	s.IncludeReasoning = boolean("includeReasoning")
	s.Reasoning = get("reasoning")
	s.Usage = get("usage")
	s.Plugins = get("plugins")
	s.WebSearchOptions = get("web_search_options")
	s.Provider = get("provider")
	s.Debug = get("debug")
	s.CacheControl = get("cache_control")
	s.ExtraBody, _ = get("extraBody").(*jsjson.Object)
	return nil
}
