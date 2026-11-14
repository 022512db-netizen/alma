package copilot

import (
	"context"
	"net/http"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/openaicompat"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// Raw-value helpers over JS-like decoded JSON (jsjson objects, []any,
// float64, string, bool, nil).

var (
	rget  = providerutils.RawGet
	rpath = providerutils.RawPath
	rnull = providerutils.RawIsNull
)

// rstr returns a string value (nil for absent/null/non-string).
func rstr(v any) *string {
	if s, ok := v.(string); ok {
		return &s
	}
	return nil
}

// rnum returns a number value (nil for absent/null/non-number).
func rnum(v any) *float64 {
	if f, ok := v.(float64); ok {
		return &f
	}
	return nil
}

func rint(v any) *int { return providerutils.RawInt(v) }

func rarr(v any) []any {
	a, _ := v.([]any)
	return a
}

func robj(v any) *jsjson.Object {
	o, _ := v.(*jsjson.Object)
	return o
}

// truthy is JS truthiness of a decoded JSON value.
func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case float64:
		return t != 0
	}
	return !jsjson.IsUndefined(v)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// undef maps nil to Undefined (`x ?? undefined`).
func undef(v any) any {
	if v == nil {
		return jsjson.Undefined
	}
	return v
}

// pick is zod z.object stripping: only the listed keys that are present.
func pick(v any, keys ...string) any { return providerutils.RawPick(v, keys...) }

// timestamp is new Date(seconds * 1000).
func timestamp(sec *float64) *time.Time {
	if sec == nil {
		return nil
	}
	t := time.UnixMilli(int64(*sec * 1000)).UTC()
	return &t
}

func intPtr(f *float64) *int {
	if f == nil {
		return nil
	}
	n := int(*f)
	return &n
}

func intOrNull(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

func boolPtr(b bool) *bool { return &b }

// jsStringify is JSON.stringify(v).
func jsStringify(v any) string { return jsjson.MarshalString(v) }

type posted struct {
	resp    *http.Response
	headers map[string]string
	url     string
}

func post(ctx context.Context, cfg config, path string, opts provider.CallOptions, body any) (*posted, error) {
	url := cfg.url(path)
	resp, headers, err := providerutils.PostJSON(ctx, providerutils.PostJSONOptions{
		URL: url, Headers: providerutils.CombineHeaders(cfg.headers(), opts.Headers), Body: body,
		Fetch: cfg.fetch, OnError: openaicompat.ErrorHandler,
	})
	if err != nil {
		return nil, err
	}
	return &posted{resp: resp, headers: headers, url: url}, nil
}

// unwrapFilePartData is file-part-data.ts unwrapFilePartData: (url, isURL)
// or the string payload.
func unwrapFilePartData(d provider.FileData) (string, bool, error) {
	switch d.Type {
	case "url":
		return d.URL, true, nil
	case "data":
		return d.Data, false, nil
	case "reference":
		for _, k := range []string{"openai", "copilot"} {
			if v, ok := d.Reference[k]; ok {
				return v, false, nil
			}
		}
		for _, v := range d.Reference {
			return v, false, nil
		}
	}
	shape := "undefined"
	if d.Type == "reference" {
		shape = "object"
	}
	return "", false, provider.NewError("Error", "Unsupported file part data shape: "+shape, nil)
}

// toBareBase64 strips a data: URL prefix from a string payload.
func toBareBase64(s string) string {
	if len(s) >= 5 && s[:5] == "data:" {
		for i := 0; i < len(s); i++ {
			if s[i] == ',' {
				return s[i+1:]
			}
		}
		return ""
	}
	return s
}

// metaObj is providerOptions.copilot (nil when absent).
func metaObj(po provider.ProviderOptions) *jsjson.Object { return po.Get("copilot") }

// copilotPM is {copilot:{reasoningOpaque}} when opaque is set.
func copilotPM(opaque string) provider.ProviderMetadata {
	if opaque == "" {
		return nil
	}
	return provider.ProviderMetadata{"copilot": jsjson.Obj("reasoningOpaque", opaque)}
}
