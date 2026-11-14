// Package openaicompat ports @ai-sdk/openai-compatible 3.0.11: the
// createOpenAICompatible factory and its chat language model.
package openaicompat

import (
	"context"
	"net/http"
	"net/url"
	"regexp"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// Version is the @ai-sdk/openai-compatible version mirrored here.
const Version = "3.0.11"

// MetadataExtractor mirrors the TS MetadataExtractor: it turns provider
// specific response fields into provider metadata.
type MetadataExtractor interface {
	// ExtractMetadata receives the raw (JS-like) JSON response body.
	ExtractMetadata(parsedBody any) provider.ProviderMetadata
	CreateStreamExtractor() StreamMetadataExtractor
}

// StreamMetadataExtractor accumulates metadata over raw stream chunks.
type StreamMetadataExtractor interface {
	ProcessChunk(rawChunk any)
	BuildMetadata() provider.ProviderMetadata
}

// Settings are the createOpenAICompatible options.
type Settings struct {
	// Name is the provider name; the model provider id is Name + ".chat"
	// and provider options are read under Name (and its camelCase form).
	Name    string
	BaseURL string
	// APIKey, when non-empty, is sent as "Authorization: Bearer <key>".
	APIKey  string
	Headers map[string]string
	// QueryParams are appended to every request URL (encoded with sorted
	// keys; JS keeps insertion order).
	QueryParams map[string]string
	Fetch       providerutils.FetchFunc
	// IncludeUsage sends stream_options.include_usage when streaming.
	IncludeUsage              bool
	SupportsStructuredOutputs bool
	// TransformRequestBody may rewrite the request body (nil keeps it).
	TransformRequestBody func(args *jsjson.Object) *jsjson.Object
	SupportedURLs        func() map[string][]*regexp.Regexp
	MetadataExtractor    MetadataExtractor
	// ConvertUsage replaces the default usage conversion; it receives the
	// raw usage value (nil when absent).
	ConvertUsage func(usage any) provider.Usage
	// GenerateID makes ids for tool calls without one (default random).
	GenerateID providerutils.IDGenerator
}

// Provider is the createOpenAICompatible result.
type Provider struct {
	s       Settings
	baseURL string
}

// New is createOpenAICompatible.
func New(s Settings) *Provider {
	return &Provider{s: s, baseURL: providerutils.WithoutTrailingSlash(s.BaseURL)}
}

func (p *Provider) headers() map[string]string {
	h := map[string]string{}
	if p.s.APIKey != "" {
		h["Authorization"] = "Bearer " + p.s.APIKey
	}
	h = providerutils.CombineHeaders(h, p.s.Headers)
	return providerutils.WithUserAgentSuffix(h, "ai-sdk/openai-compatible/"+Version)
}

func (p *Provider) url(path string) string {
	raw := p.baseURL + path
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if len(p.s.QueryParams) > 0 {
		q := url.Values{}
		for k, v := range p.s.QueryParams {
			q.Set(k, v)
		}
		u.RawQuery = q.Encode()
	}
	return u.String()
}

// LanguageModel returns the chat model (provider(modelId)).
func (p *Provider) LanguageModel(modelID string) provider.LanguageModel { return p.ChatModel(modelID) }

// ChatModel returns an OpenAI-compatible chat model.
func (p *Provider) ChatModel(modelID string) *ChatModel {
	gen := p.s.GenerateID
	if gen == nil {
		gen = providerutils.GenerateID
	}
	return &ChatModel{
		modelID:  modelID,
		provider: p.s.Name + ".chat",
		cfg:      p.s,
		url:      p.url,
		headers:  p.headers,
		genID:    gen,
	}
}

// SupportedURLs implements provider.LanguageModel.
func (m *ChatModel) SupportedURLs(context.Context) map[string][]*regexp.Regexp {
	if m.cfg.SupportedURLs != nil {
		if u := m.cfg.SupportedURLs(); u != nil {
			return u
		}
	}
	return map[string][]*regexp.Regexp{}
}

type providerutilsResp struct {
	resp    *http.Response
	headers map[string]string
	url     string
}
