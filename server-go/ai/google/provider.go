// Package google ports @ai-sdk/google 4.0.17: createGoogleGenerativeAI and
// the Gemini generative language model (google.generative-ai).
package google

import (
	"context"
	"os"
	"regexp"
	"strings"

	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// Version is the @ai-sdk/google version this package mirrors.
const Version = "4.0.17"

const defaultBaseURL = "https://generativelanguage.googleapis.com/v1beta"

// Settings is GoogleGenerativeAIProviderSettings.
type Settings struct {
	// BaseURL defaults to https://generativelanguage.googleapis.com/v1beta.
	BaseURL string
	// APIKey is sent as x-goog-api-key (default: GOOGLE_GENERATIVE_AI_API_KEY).
	APIKey  *string
	Headers map[string]string
	Fetch   providerutils.FetchFunc
	// GenerateID defaults to providerutils.GenerateID.
	GenerateID providerutils.IDGenerator
	// Name is the provider id (default "google.generative-ai").
	Name string
	// Getenv defaults to os.LookupEnv.
	Getenv func(string) (string, bool)
}

// Provider is the GoogleGenerativeAIProvider.
type Provider struct {
	baseURL string
	name    string
	s       Settings
}

// New mirrors createGoogleGenerativeAI.
func New(s Settings) *Provider {
	if s.Getenv == nil {
		s.Getenv = os.LookupEnv
	}
	if s.GenerateID == nil {
		s.GenerateID = providerutils.GenerateID
	}
	baseURL := defaultBaseURL
	if s.BaseURL != "" {
		baseURL = providerutils.WithoutTrailingSlash(s.BaseURL)
	}
	name := s.Name
	if name == "" {
		name = "google.generative-ai"
	}
	return &Provider{baseURL: baseURL, name: name, s: s}
}

// headers mirrors getHeaders (the API key is loaded per request).
func (p *Provider) headers() (map[string]string, error) {
	key, err := providerutils.LoadAPIKey(p.s.APIKey, "GOOGLE_GENERATIVE_AI_API_KEY", "apiKey", "Google Generative AI", p.s.Getenv)
	if err != nil {
		return nil, err
	}
	h := map[string]string{"x-goog-api-key": key}
	h = providerutils.CombineHeaders(h, p.s.Headers)
	return providerutils.WithUserAgentSuffix(h, "ai-sdk/google/"+Version), nil
}

// LanguageModel returns the Gemini model (provider(modelId) /
// provider.languageModel(modelId) / provider.chat(modelId)).
func (p *Provider) LanguageModel(modelID string) *LanguageModel {
	return &LanguageModel{modelID: modelID, p: p}
}

var supportedExternalURLMediaTypes = []string{
	"text/html", "text/css", "text/plain", "text/xml", "text/csv", "text/rtf", "text/javascript",
	"application/json", "application/pdf",
	"image/bmp", "image/jpeg", "image/png", "image/webp",
	"video/mp4", "video/mpeg", "video/quicktime", "video/avi", "video/x-flv", "video/mpg", "video/webm", "video/wmv", "video/3gpp",
}

var (
	youtubeWatchRe = regexp.MustCompile(`^https://(?:www\.)?youtube\.com/watch\?v=[\w-]+(?:&[\w=&.-]*)?$`)
	youtuBeRe      = regexp.MustCompile(`^https://youtu\.be/[\w-]+(?:\?[\w=&.-]*)?$`)
	externalURLRe  = regexp.MustCompile(`^https://.*$`)
	geminiRe       = regexp.MustCompile(`(^|/)gemini-`)
	gemini20Re     = regexp.MustCompile(`(^|/)gemini-2\.0`)
)

func supportsExternalFileURLs(modelID string) bool {
	return geminiRe.MatchString(modelID) && !gemini20Re.MatchString(modelID)
}

// LanguageModel is GoogleLanguageModel.
type LanguageModel struct {
	modelID string
	p       *Provider
}

var _ provider.LanguageModel = (*LanguageModel)(nil)

// Provider returns the provider id.
func (m *LanguageModel) Provider() string { return m.p.name }

// ModelID returns the model id.
func (m *LanguageModel) ModelID() string { return m.modelID }

// SupportedURLs mirrors supportedUrls.
func (m *LanguageModel) SupportedURLs(ctx context.Context) map[string][]*regexp.Regexp {
	all := []*regexp.Regexp{}
	// The TS builds this from the unescaped baseURL.
	if re, err := regexp.Compile("^" + m.p.baseURL + "/files/.*$"); err == nil {
		all = append(all, re)
	}
	all = append(all, youtubeWatchRe, youtuBeRe)
	out := map[string][]*regexp.Regexp{"*": all}
	if supportsExternalFileURLs(m.modelID) {
		for _, mt := range supportedExternalURLMediaTypes {
			out[mt] = []*regexp.Regexp{externalURLRe}
		}
	}
	return out
}

func modelPath(id string) string {
	if strings.Contains(id, "/") {
		return id
	}
	return "models/" + id
}
