package openai

import (
	"net/http"
	"os"

	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// Version is the @ai-sdk/openai version this package mirrors.
const Version = "4.0.15"

// Settings is OpenAIProviderSettings.
type Settings struct {
	// APIKey defaults to $OPENAI_API_KEY (nil = unset; "" is a valid key).
	APIKey *string
	// BaseURL defaults to $OPENAI_BASE_URL, then https://api.openai.com/v1.
	BaseURL      string
	Name         string // provider name prefix, default "openai"
	Organization string
	Project      string
	Headers      map[string]string
	Fetch        providerutils.FetchFunc
	// Getenv defaults to os.LookupEnv.
	Getenv func(string) (string, bool)
}

// Provider is the OpenAI provider (createOpenAI).
type Provider struct {
	baseURL string
	name    string
	s       Settings
}

// New is createOpenAI.
func New(s Settings) *Provider {
	if s.Getenv == nil {
		s.Getenv = os.LookupEnv
	}
	base := s.BaseURL
	if base == "" {
		if v, ok := s.Getenv("OPENAI_BASE_URL"); ok {
			base = v
		}
	}
	base = providerutils.WithoutTrailingSlash(base)
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	name := s.Name
	if name == "" {
		name = "openai"
	}
	return &Provider{baseURL: base, name: name, s: s}
}

// headers is getHeaders; a missing API key panics with ConfigError (see
// ResolveHeaders).
func (p *Provider) headers() map[string]string {
	key, err := providerutils.LoadAPIKey(p.s.APIKey, "OPENAI_API_KEY", "", "OpenAI", p.s.Getenv)
	if err != nil {
		panic(ConfigError{Err: err})
	}
	h := map[string]string{"Authorization": "Bearer " + key}
	if p.s.Organization != "" {
		h["OpenAI-Organization"] = p.s.Organization
	}
	if p.s.Project != "" {
		h["OpenAI-Project"] = p.s.Project
	}
	h = providerutils.CombineHeaders(h, p.s.Headers)
	return providerutils.WithUserAgentSuffix(h, "ai-sdk/openai/"+Version)
}

func (p *Provider) config(kind string) Config {
	return Config{
		Provider: p.name + "." + kind,
		URL:      func(_, path string) string { return p.baseURL + path },
		Headers:  p.headers,
		Fetch:    p.s.Fetch,
	}
}

// Chat returns a Chat Completions model.
func (p *Provider) Chat(modelID string) provider.LanguageModel {
	return NewChatModel(modelID, p.config("chat"))
}

// Responses returns a Responses API model.
func (p *Provider) Responses(modelID string) provider.LanguageModel {
	cfg := p.config("responses")
	cfg.FileIDPrefixes = []string{"file-"}
	return NewResponsesModel(modelID, cfg)
}

// LanguageModel is the default model (Responses API).
func (p *Provider) LanguageModel(modelID string) provider.LanguageModel { return p.Responses(modelID) }

// ConfigError is panicked by Config.URL / Config.Headers implementations
// when a setting cannot be loaded (missing API key, resource name, ...): the
// TS functions throw, and the call fails with that error. Models convert it
// back with ResolveURL / ResolveHeaders.
type ConfigError struct{ Err error }

func (e ConfigError) Error() string { return e.Err.Error() }
func (e ConfigError) Unwrap() error { return e.Err }

func recoverConfig(err *error) {
	if r := recover(); r != nil {
		ce, ok := r.(ConfigError)
		if !ok {
			panic(r)
		}
		*err = ce.Err
	}
}

// ResolveURL calls cfg.URL, turning a ConfigError panic into an error.
func ResolveURL(cfg Config, modelID, path string) (u string, err error) {
	defer recoverConfig(&err)
	return cfg.URL(modelID, path), nil
}

// ResolveHeaders calls cfg.Headers (nil-safe), turning a ConfigError panic
// into an error.
func ResolveHeaders(cfg Config) (h map[string]string, err error) {
	defer recoverConfig(&err)
	if cfg.Headers == nil {
		return nil, nil
	}
	return cfg.Headers(), nil
}

type chatHTTPResult struct {
	resp    *http.Response
	headers map[string]string
}

// combineCallHeaders is combineHeaders(configHeaders, options.headers); a call
// header overrides a config one in any letter case (providerutils.CombineHeaders).
func combineCallHeaders(config, call map[string]string) map[string]string {
	return providerutils.CombineHeaders(config, call)
}
