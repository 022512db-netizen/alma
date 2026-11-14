package ai

import "github.com/yetone/alma/server-go/ai/provider"

// InputTokenDetails is LanguageModelUsage.inputTokenDetails.
type InputTokenDetails struct {
	NoCacheTokens    *int `json:"noCacheTokens,omitempty"`
	CacheReadTokens  *int `json:"cacheReadTokens,omitempty"`
	CacheWriteTokens *int `json:"cacheWriteTokens,omitempty"`
}

// OutputTokenDetails is LanguageModelUsage.outputTokenDetails.
type OutputTokenDetails struct {
	TextTokens      *int `json:"textTokens,omitempty"`
	ReasoningTokens *int `json:"reasoningTokens,omitempty"`
}

// Usage is LanguageModelUsage. Nil counts are JS undefined.
type Usage struct {
	InputTokens        *int               `json:"inputTokens,omitempty"`
	InputTokenDetails  InputTokenDetails  `json:"inputTokenDetails"`
	OutputTokens       *int               `json:"outputTokens,omitempty"`
	OutputTokenDetails OutputTokenDetails `json:"outputTokenDetails"`
	TotalTokens        *int               `json:"totalTokens,omitempty"`
	Raw                any                `json:"raw,omitempty"`
}

// AsUsage is asLanguageModelUsage.
func AsUsage(u provider.Usage) Usage {
	return Usage{
		InputTokens: u.InputTokens.Total,
		InputTokenDetails: InputTokenDetails{
			NoCacheTokens:    u.InputTokens.NoCache,
			CacheReadTokens:  u.InputTokens.CacheRead,
			CacheWriteTokens: u.InputTokens.CacheWrite,
		},
		OutputTokens: u.OutputTokens.Total,
		OutputTokenDetails: OutputTokenDetails{
			TextTokens:      u.OutputTokens.Text,
			ReasoningTokens: u.OutputTokens.Reasoning,
		},
		TotalTokens: addTokenCounts(u.InputTokens.Total, u.OutputTokens.Total),
		Raw:         u.Raw,
	}
}

// AddUsage is addLanguageModelUsage (raw is dropped).
func AddUsage(a, b Usage) Usage {
	return Usage{
		InputTokens: addTokenCounts(a.InputTokens, b.InputTokens),
		InputTokenDetails: InputTokenDetails{
			NoCacheTokens:    addTokenCounts(a.InputTokenDetails.NoCacheTokens, b.InputTokenDetails.NoCacheTokens),
			CacheReadTokens:  addTokenCounts(a.InputTokenDetails.CacheReadTokens, b.InputTokenDetails.CacheReadTokens),
			CacheWriteTokens: addTokenCounts(a.InputTokenDetails.CacheWriteTokens, b.InputTokenDetails.CacheWriteTokens),
		},
		OutputTokens: addTokenCounts(a.OutputTokens, b.OutputTokens),
		OutputTokenDetails: OutputTokenDetails{
			TextTokens:      addTokenCounts(a.OutputTokenDetails.TextTokens, b.OutputTokenDetails.TextTokens),
			ReasoningTokens: addTokenCounts(a.OutputTokenDetails.ReasoningTokens, b.OutputTokenDetails.ReasoningTokens),
		},
		TotalTokens: addTokenCounts(a.TotalTokens, b.TotalTokens),
	}
}

func addTokenCounts(a, b *int) *int {
	if a == nil && b == nil {
		return nil
	}
	n := 0
	if a != nil {
		n += *a
	}
	if b != nil {
		n += *b
	}
	return &n
}
