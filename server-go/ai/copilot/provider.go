// Package copilot ports electron/copilot-sdk: opencode's GitHub Copilot fork
// of @ai-sdk/openai-compatible (chat) and @ai-sdk/openai (responses). It
// differs from the upstream providers in the reasoning_text /
// reasoning_opaque round trip, the thinking_budget option, and in reading
// its prompt metadata from providerOptions.copilot.
package copilot

import (
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// Version is the user-agent version the fork reports.
const Version = "0.1.0"

// DefaultBaseURL is used when Settings.BaseURL is empty.
const DefaultBaseURL = "https://api.openai.com/v1"

// Settings are the createOpenaiCompatible options.
type Settings struct {
	// Name prefixes the model provider ids (<name>.chat, <name>.responses);
	// default "openai-compatible".
	Name string
	// APIKey, when non-empty, is sent as "Authorization: Bearer <key>".
	APIKey  string
	BaseURL string
	Headers map[string]string
	Fetch   providerutils.FetchFunc
	// GenerateID makes ids for tool calls without one and for sources
	// (default random, as the TS generateId).
	GenerateID providerutils.IDGenerator
}

// Provider is the createOpenaiCompatible result.
type Provider struct {
	s       Settings
	name    string
	baseURL string
	genID   providerutils.IDGenerator
}

// New is createOpenaiCompatible.
func New(s Settings) *Provider {
	base := s.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	name := s.Name
	if name == "" {
		name = "openai-compatible"
	}
	gen := s.GenerateID
	if gen == nil {
		gen = providerutils.GenerateID
	}
	return &Provider{s: s, name: name, baseURL: providerutils.WithoutTrailingSlash(base), genID: gen}
}

func (p *Provider) headers() map[string]string {
	h := map[string]string{}
	if p.s.APIKey != "" {
		h["Authorization"] = "Bearer " + p.s.APIKey
	}
	h = providerutils.CombineHeaders(h, p.s.Headers)
	return providerutils.WithUserAgentSuffix(h, "ai-sdk/openai-compatible/"+Version)
}

func (p *Provider) url(path string) string { return p.baseURL + path }

func (p *Provider) config(suffix string) config {
	return config{provider: p.name + suffix, url: p.url, headers: p.headers, fetch: p.s.Fetch, genID: p.genID}
}

type config struct {
	provider string
	url      func(path string) string
	headers  func() map[string]string
	fetch    providerutils.FetchFunc
	genID    providerutils.IDGenerator
}

// Chat returns the chat-completions model (provider.chat(modelId)).
func (p *Provider) Chat(modelID string) provider.LanguageModel {
	return &ChatModel{modelID: modelID, cfg: p.config(".chat")}
}

// Responses returns the Responses API model (provider.responses(modelId)).
func (p *Provider) Responses(modelID string) provider.LanguageModel {
	return &ResponsesModel{modelID: modelID, cfg: p.config(".responses")}
}

// LanguageModel is provider(modelId) / provider.languageModel: the chat
// model.
func (p *Provider) LanguageModel(modelID string) provider.LanguageModel { return p.Chat(modelID) }
