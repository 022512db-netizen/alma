package provider

import "github.com/yetone/alma/server-go/ai/jsjson"

// JS omits undefined token counts from JSON (JSON.stringify drops undefined),
// so nil counts are left out rather than rendered as null.

func optInt(p *int) any {
	if p == nil {
		return jsjson.Undefined
	}
	return *p
}

// MarshalJSON renders the input token counts, omitting unknown ones.
func (t InputTokens) MarshalJSON() ([]byte, error) {
	return jsjson.Obj("total", optInt(t.Total), "noCache", optInt(t.NoCache), "cacheRead", optInt(t.CacheRead), "cacheWrite", optInt(t.CacheWrite)).MarshalJSON()
}

// MarshalJSON renders the output token counts, omitting unknown ones.
func (t OutputTokens) MarshalJSON() ([]byte, error) {
	return jsjson.Obj("total", optInt(t.Total), "text", optInt(t.Text), "reasoning", optInt(t.Reasoning)).MarshalJSON()
}
