// Package openrouter ports @openrouter/ai-sdk-provider 3.0.0: createOpenRouter
// and its chat language model. (The completion, embedding, image and video
// models are not ported.)
package openrouter

import (
	"os"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// Version is the @openrouter/ai-sdk-provider version mirrored here.
const Version = "3.0.0"

// providerUtilsVersion is the provider-utils copy bundled into the TS package
// (it names itself in the user-agent).
const providerUtilsVersion = "5.0.0"

// DefaultBaseURL is the OpenRouter API base URL.
const DefaultBaseURL = "https://openrouter.ai/api/v1"

// Settings are the createOpenRouter options.
type Settings struct {
	// APIKey; nil reads OPENROUTER_API_KEY.
	APIKey  *string
	BaseURL string
	Headers map[string]string
	// AppName and AppURL become X-OpenRouter-Title and HTTP-Referer.
	AppName string
	AppURL  string
	// APIKeys (provider -> key, BYOK) are sent as X-Provider-API-Keys.
	APIKeys *jsjson.Object
	// Compatibility is "compatible" (default) or "strict"; strict streams
	// ask for usage via stream_options.
	Compatibility string
	// ExtraBody is merged into every request body.
	ExtraBody *jsjson.Object
	Fetch     providerutils.FetchFunc
	// Getenv looks up environment variables (default os.LookupEnv).
	Getenv func(string) (string, bool)
	// GenerateID makes ids for reasoning/text blocks and id-less tool calls.
	GenerateID providerutils.IDGenerator
}

// Provider is the createOpenRouter result.
type Provider struct {
	s       Settings
	baseURL string
}

// New is createOpenRouter.
func New(s Settings) *Provider {
	b := s.BaseURL
	if b == "" {
		b = DefaultBaseURL
	} else {
		b = providerutils.WithoutTrailingSlash(b)
	}
	if s.Compatibility == "" {
		s.Compatibility = "compatible"
	}
	if s.Getenv == nil {
		s.Getenv = os.LookupEnv
	}
	if s.GenerateID == nil {
		s.GenerateID = providerutils.GenerateID
	}
	return &Provider{s: s, baseURL: b}
}

func (p *Provider) headers() (map[string]string, error) {
	key, err := providerutils.LoadAPIKey(p.s.APIKey, "OPENROUTER_API_KEY", "apiKey", "OpenRouter", p.s.Getenv)
	if err != nil {
		return nil, err
	}
	h := map[string]string{"Authorization": "Bearer " + key}
	if p.s.AppName != "" {
		h["X-OpenRouter-Title"] = p.s.AppName
	}
	if p.s.AppURL != "" {
		h["HTTP-Referer"] = p.s.AppURL
	}
	h = providerutils.CombineHeaders(h, p.s.Headers)
	if p.s.APIKeys != nil && p.s.APIKeys.Len() > 0 {
		h["X-Provider-API-Keys"] = jsjson.MarshalString(p.s.APIKeys)
	}
	// withUserAgentSuffix (OpenRouter's own): an existing user-agent wins
	// over the suffix instead of being extended.
	ua := ""
	for k, v := range h {
		if strings.EqualFold(k, "user-agent") {
			if strings.TrimSpace(v) != "" {
				ua = v
			}
			delete(h, k)
		}
	}
	if ua == "" {
		ua = "ai-sdk/openrouter/" + Version
	}
	h["user-agent"] = ua
	return h, nil
}

// LanguageModel is provider(modelId, settings) for chat models.
func (p *Provider) LanguageModel(modelID string) provider.LanguageModel {
	return p.Chat(modelID, ChatSettings{})
}

// Chat returns an OpenRouter chat model.
func (p *Provider) Chat(modelID string, settings ChatSettings) *ChatModel {
	return &ChatModel{modelID: modelID, settings: settings, p: p}
}
