package providerutils

import (
	"github.com/yetone/alma/server-go/ai/jsjson"
)

// RawGet returns o[k] for a decoded JSON object (nil otherwise).
func RawGet(v any, k string) any {
	o, ok := v.(*jsjson.Object)
	if !ok || o == nil {
		return nil
	}
	x, _ := o.Get(k)
	return x
}

// RawPath walks nested objects.
func RawPath(v any, keys ...string) any {
	for _, k := range keys {
		v = RawGet(v, k)
	}
	return v
}

// RawInt returns a JSON number as *int (nil for null/absent/non-number).
func RawInt(v any) *int {
	f, ok := v.(float64)
	if !ok {
		return nil
	}
	n := int(f)
	return &n
}

// RawString returns (s, true) for a JSON string.
func RawString(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

// RawPick returns a copy of an object holding only the listed keys that are
// present (zod z.object strips unknown keys). Non-objects pass through.
func RawPick(v any, keys ...string) any {
	o, ok := v.(*jsjson.Object)
	if !ok || o == nil {
		return v
	}
	out := jsjson.NewObject()
	for _, k := range keys {
		if x, ok := o.Get(k); ok {
			out.Set(k, x)
		}
	}
	return out
}

// RawIsNull reports a JSON null / absent value.
func RawIsNull(v any) bool { return v == nil || jsjson.IsUndefined(v) }
