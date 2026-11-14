// Package azure ports @ai-sdk/azure 4.0.16 (createAzure): Azure OpenAI on
// top of the openai package's Chat Completions and Responses models.
package azure

import (
	"net/url"
	"os"
	"strings"

	"github.com/yetone/alma/server-go/ai/openai"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// Version is the @ai-sdk/azure version this package mirrors.
const Version = "4.0.16"

// Settings is AzureOpenAIProviderSettings (tokenProvider is not ported).
type Settings struct {
	// ResourceName defaults to $AZURE_RESOURCE_NAME; used when BaseURL is "".
	ResourceName string
	// BaseURL replaces https://{resourceName}.openai.azure.com/openai.
	BaseURL string
	// APIKey defaults to $AZURE_API_KEY (sent as the api-key header).
	APIKey  *string
	Headers map[string]string
	Fetch   providerutils.FetchFunc
	// APIVersion defaults to "v1".
	APIVersion string
	// UseDeploymentBasedURLs uses {base}/deployments/{id}{path}.
	UseDeploymentBasedURLs bool
	// Getenv defaults to os.LookupEnv.
	Getenv func(string) (string, bool)
}

// Provider is the Azure OpenAI provider.
type Provider struct {
	s              Settings
	apiVersion     string
	azureEndpoint  bool
	baseURLInvalid bool
}

// New is createAzure.
func New(s Settings) *Provider {
	if s.Getenv == nil {
		s.Getenv = os.LookupEnv
	}
	p := &Provider{s: s, apiVersion: s.APIVersion, azureEndpoint: true}
	if p.apiVersion == "" {
		p.apiVersion = "v1"
	}
	if s.BaseURL != "" {
		u, err := url.Parse(s.BaseURL)
		if err != nil || u.Scheme == "" {
			p.baseURLInvalid = true
		} else {
			p.azureEndpoint = strings.HasSuffix(strings.ToLower(u.Hostname()), ".openai.azure.com")
		}
	}
	return p
}

func (p *Provider) headers() map[string]string {
	key, err := providerutils.LoadAPIKey(p.s.APIKey, "AZURE_API_KEY", "", "Azure OpenAI", p.s.Getenv)
	if err != nil {
		panic(openai.ConfigError{Err: err})
	}
	h := map[string]string{"api-key": key}
	h = providerutils.CombineHeaders(h, p.s.Headers)
	return providerutils.WithUserAgentSuffix(h, "ai-sdk/azure/"+Version)
}

func (p *Provider) resourceName() string {
	if p.s.ResourceName != "" {
		return p.s.ResourceName
	}
	if v, ok := p.s.Getenv("AZURE_RESOURCE_NAME"); ok {
		return v
	}
	panic(openai.ConfigError{Err: provider.NewError("AI_LoadSettingError",
		"Azure OpenAI resource name setting is missing. Pass it using the 'resourceName' parameter or the AZURE_RESOURCE_NAME environment variable.", nil)})
}

// url mirrors the TS url builder (new URL(...) + searchParams.set).
func (p *Provider) url(modelID, path string) string {
	if p.baseURLInvalid {
		panic(openai.ConfigError{Err: provider.NewError("TypeError", "Invalid URL", nil)})
	}
	base := p.s.BaseURL
	if base == "" {
		base = "https://" + p.resourceName() + ".openai.azure.com/openai"
	}
	prefix := providerutils.WithoutTrailingSlash(base)
	var full string
	switch {
	case p.s.UseDeploymentBasedURLs:
		full = prefix + "/deployments/" + modelID + path
	case !p.azureEndpoint:
		full = prefix + path
	default:
		full = prefix + "/v1" + path
	}
	u, err := url.Parse(full)
	if err != nil {
		panic(openai.ConfigError{Err: provider.NewError("TypeError", "Invalid URL", nil)})
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	if p.azureEndpoint || p.s.UseDeploymentBasedURLs {
		u.RawQuery = setSearchParam(u.RawQuery, "api-version", p.apiVersion)
	}
	return u.String()
}

// setSearchParam is URLSearchParams#set followed by serialization
// (application/x-www-form-urlencoded).
func setSearchParam(raw, key, value string) string {
	type kv struct{ k, v string }
	var pairs []kv
	if raw != "" {
		for _, s := range strings.Split(raw, "&") {
			if s == "" {
				continue
			}
			k, v, _ := strings.Cut(s, "=")
			k, _ = url.QueryUnescape(k)
			v, _ = url.QueryUnescape(v)
			pairs = append(pairs, kv{k, v})
		}
	}
	out := pairs[:0:0]
	set := false
	for _, pr := range pairs {
		if pr.k == key {
			if !set {
				out = append(out, kv{key, value})
				set = true
			}
			continue
		}
		out = append(out, pr)
	}
	if !set {
		out = append(out, kv{key, value})
	}
	enc := make([]string, len(out))
	for i, pr := range out {
		enc[i] = url.QueryEscape(pr.k) + "=" + url.QueryEscape(pr.v)
	}
	return strings.Join(enc, "&")
}

func (p *Provider) config(kind string) openai.Config {
	return openai.Config{Provider: "azure." + kind, URL: p.url, Headers: p.headers, Fetch: p.s.Fetch}
}

// Chat returns an Azure Chat Completions model for a deployment.
func (p *Provider) Chat(deploymentID string) provider.LanguageModel {
	return openai.NewChatModel(deploymentID, p.config("chat"))
}

// Responses returns an Azure Responses API model.
func (p *Provider) Responses(deploymentID string) provider.LanguageModel {
	cfg := p.config("responses")
	cfg.FileIDPrefixes = []string{"assistant-"}
	return openai.NewResponsesModel(deploymentID, cfg)
}

// LanguageModel is the default model (Responses API).
func (p *Provider) LanguageModel(deploymentID string) provider.LanguageModel {
	return p.Responses(deploymentID)
}
