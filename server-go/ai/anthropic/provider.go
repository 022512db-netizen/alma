// Package anthropic ports @ai-sdk/anthropic 4.0.15: createAnthropic and the
// Messages API language model (anthropic.messages).
package anthropic

import (
	"os"
	"regexp"
	"strings"

	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// Version is the @ai-sdk/anthropic version this package mirrors.
const Version = "4.0.15"

const (
	apiURL          = "https://api.anthropic.com"
	apiVersionedURL = apiURL + "/v1"
)

// Settings is AnthropicProviderSettings.
type Settings struct {
	// BaseURL overrides ANTHROPIC_BASE_URL / https://api.anthropic.com/v1.
	BaseURL *string
	// APIKey is sent as x-api-key (default: ANTHROPIC_API_KEY). A pointer so
	// an explicit "" (Alma's claude-subscription) is kept.
	APIKey *string
	// AuthToken is sent as Authorization: Bearer (exclusive with APIKey).
	AuthToken string
	Headers   map[string]string
	Fetch     providerutils.FetchFunc
	// GenerateID defaults to providerutils.GenerateID.
	GenerateID providerutils.IDGenerator
	// Name is the provider id (default "anthropic.messages").
	Name string
	// Getenv defaults to os.LookupEnv.
	Getenv func(string) (string, bool)
}

// Provider is the AnthropicProvider.
type Provider struct {
	baseURL string
	name    string
	s       Settings
}

// New mirrors createAnthropic.
func New(s Settings) (*Provider, error) {
	if s.Getenv == nil {
		s.Getenv = os.LookupEnv
	}
	var base *string
	if s.BaseURL != nil {
		base = s.BaseURL
	} else if v, ok := s.Getenv("ANTHROPIC_BASE_URL"); ok {
		base = &v
	}
	baseURL := apiVersionedURL
	if base != nil {
		if strings.TrimSpace(*base) == "" {
			return nil, provider.InvalidArgumentError("baseURL", "baseURL must be a non-empty string.")
		}
		baseURL = providerutils.WithoutTrailingSlash(*base)
		if baseURL == apiURL {
			baseURL = apiVersionedURL
		}
	}
	name := s.Name
	if name == "" {
		name = "anthropic.messages"
	}
	if s.APIKey != nil && *s.APIKey != "" && s.AuthToken != "" {
		return nil, provider.InvalidArgumentError("apiKey/authToken", "Both apiKey and authToken were provided. Please use only one authentication method.")
	}
	if s.GenerateID == nil {
		s.GenerateID = providerutils.GenerateID
	}
	return &Provider{baseURL: baseURL, name: name, s: s}, nil
}

// headers is getHeaders (evaluated per request, like TS).
func (p *Provider) headers() (map[string]string, error) {
	h := map[string]string{"anthropic-version": "2023-06-01"}
	if p.s.AuthToken != "" {
		h["Authorization"] = "Bearer " + p.s.AuthToken
	} else {
		key, err := providerutils.LoadAPIKey(p.s.APIKey, "ANTHROPIC_API_KEY", "apiKey", "Anthropic", p.s.Getenv)
		if err != nil {
			return nil, err
		}
		h["x-api-key"] = key
	}
	h = providerutils.CombineHeaders(h, p.s.Headers)
	return providerutils.WithUserAgentSuffix(h, "ai-sdk/anthropic/"+Version), nil
}

var httpURL = regexp.MustCompile(`^https?://.*$`)

// LanguageModel returns the Messages model (also provider(modelId), chat,
// messages in TS).
func (p *Provider) LanguageModel(modelID string) provider.LanguageModel {
	return &Model{
		modelID: modelID,
		cfg: Config{
			Provider:   p.name,
			BaseURL:    p.baseURL,
			Headers:    p.headers,
			Fetch:      p.s.Fetch,
			GenerateID: p.s.GenerateID,
			SupportedURLs: func() map[string][]*regexp.Regexp {
				return map[string][]*regexp.Regexp{
					"image/*":         {httpURL},
					"application/pdf": {httpURL},
				}
			},
		},
	}
}

// Chat is an alias of LanguageModel.
func (p *Provider) Chat(modelID string) provider.LanguageModel { return p.LanguageModel(modelID) }

// Messages is an alias of LanguageModel.
func (p *Provider) Messages(modelID string) provider.LanguageModel { return p.LanguageModel(modelID) }
