package openai

import (
	"net/url"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// chatGet returns o[k] for a JS-like object (nil when o is not an object,
// the key is absent, or the value is null).
func chatGet(o any, k string) any {
	obj, ok := o.(*jsjson.Object)
	if !ok || obj == nil {
		return nil
	}
	v, _ := obj.Get(k)
	return v
}

// chatPath walks nested keys.
func chatPath(o any, keys ...string) any {
	for _, k := range keys {
		o = chatGet(o, k)
	}
	return o
}

func chatArr(v any) []any {
	a, _ := v.([]any)
	return a
}

func chatInt(v any) (int, bool) {
	f, ok := v.(float64)
	return int(f), ok
}

// chatField describes the keys a zod object schema keeps (unknown keys are
// stripped; output follows the schema's key order). Sub applies to a nested
// object, or to each element of an array.
type chatField struct {
	Key string
	Sub []chatField
}

// chatPick mirrors zod's object parsing for an already valid value.
func chatPick(v any, spec []chatField) any {
	switch t := v.(type) {
	case *jsjson.Object:
		if t == nil {
			return v
		}
		out := jsjson.NewObject()
		for _, f := range spec {
			fv, ok := t.Get(f.Key)
			if !ok {
				continue
			}
			if f.Sub != nil {
				fv = chatPick(fv, f.Sub)
			}
			out.Set(f.Key, fv)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = chatPick(e, spec)
		}
		return out
	}
	return v
}

var chatUsageSpec = []chatField{
	{Key: "prompt_tokens"}, {Key: "completion_tokens"}, {Key: "total_tokens"},
	{Key: "prompt_tokens_details", Sub: []chatField{{Key: "cached_tokens"}, {Key: "cache_write_tokens"}}},
	{Key: "completion_tokens_details", Sub: []chatField{{Key: "reasoning_tokens"}, {Key: "accepted_prediction_tokens"}, {Key: "rejected_prediction_tokens"}}},
}

var chatLogprobsSpec = []chatField{
	{Key: "token"}, {Key: "logprob"},
	{Key: "top_logprobs", Sub: []chatField{{Key: "token"}, {Key: "logprob"}}},
}

// chatOpt returns providerOptions.openai[k], or Undefined when absent/null.
func chatOpt(o *jsjson.Object, k string) any {
	v, ok := o.Get(k)
	if !ok || v == nil {
		return jsjson.Undefined
	}
	return v
}

// chatURLString approximates WHATWG URL#toString for http(s) URLs: the
// scheme and host are lowercased and an empty path becomes "/".
func chatURLString(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return s
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	if (u.Scheme == "http" || u.Scheme == "https") && u.Path == "" && u.Opaque == "" {
		u.Path = "/"
	}
	return u.String()
}
