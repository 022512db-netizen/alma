package openaicompat

import (
	"testing"

	"github.com/yetone/alma/server-go/ai/internal/golden"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

type caseSettings struct {
	Name                      string            `json:"name"`
	BaseURL                   string            `json:"baseURL"`
	APIKey                    string            `json:"apiKey"`
	Headers                   map[string]string `json:"headers"`
	QueryParams               map[string]string `json:"queryParams"`
	IncludeUsage              bool              `json:"includeUsage"`
	SupportsStructuredOutputs bool              `json:"supportsStructuredOutputs"`
	Transform                 bool              `json:"transform"`
	Extractor                 bool              `json:"extractor"`
}

// testExtractor mirrors the extractor preset in gen/openaicompat.mjs.
type testExtractor struct{}

func fingerprint(raw any) any {
	if v := providerutils.RawGet(raw, "system_fingerprint"); v != nil {
		return v
	}
	return nil
}

func (testExtractor) ExtractMetadata(raw any) provider.ProviderMetadata {
	return provider.ProviderMetadata{"test": jsjson.Obj("systemFingerprint", fingerprint(raw))}
}

func (testExtractor) CreateStreamExtractor() StreamMetadataExtractor { return &testStreamExtractor{} }

type testStreamExtractor struct{ fp any }

func (e *testStreamExtractor) ProcessChunk(raw any) {
	if v := fingerprint(raw); v != nil {
		e.fp = v
	}
}

func (e *testStreamExtractor) BuildMetadata() provider.ProviderMetadata {
	return provider.ProviderMetadata{"test": jsjson.Obj("systemFingerprint", e.fp)}
}

func TestOpenAICompatGolden(t *testing.T) {
	for _, c := range golden.Load(t, "openaicompat") {
		t.Run(c.Name, func(t *testing.T) {
			fetch, rec := golden.Serve(t, c)
			var cs caseSettings
			c.Field("settings", &cs)
			s := Settings{
				Name: cs.Name, BaseURL: cs.BaseURL, APIKey: cs.APIKey, Headers: cs.Headers,
				QueryParams: cs.QueryParams, IncludeUsage: cs.IncludeUsage,
				SupportsStructuredOutputs: cs.SupportsStructuredOutputs, Fetch: fetch,
				GenerateID: func() string { return "generated-id" },
			}
			if cs.Transform {
				s.TransformRequestBody = func(args *jsjson.Object) *jsjson.Object {
					o := args.Clone()
					o.Set("custom_flag", true)
					return o
				}
			}
			if cs.Extractor {
				s.MetadataExtractor = testExtractor{}
			}
			model := New(s).ChatModel(c.String("modelId"))
			golden.Compare(t, "openaicompat", c.Name, golden.RunModel(t, model, c, rec))
		})
	}
}
