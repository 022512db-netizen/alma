package providerutils

import "github.com/yetone/alma/server-go/ai/jsjson"

// ObjU builds an object like a JS object literal: unlike jsjson.Obj, keys
// whose value is Undefined keep their position (as placeholders that are not
// serialised), so a later spread or assignment of the same key lands there,
// exactly as in `{a: undefined, ...rest}`.
func ObjU(kv ...any) *jsjson.Object {
	o := jsjson.NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		k, _ := kv[i].(string)
		o.Set(k, kv[i+1])
	}
	return o
}

// Spread copies src's keys into dst in order (`{...dst, ...src}` applied in
// place): existing keys keep their position, new keys are appended.
func Spread(dst, src *jsjson.Object) *jsjson.Object {
	if src == nil {
		return dst
	}
	for _, k := range src.Keys() {
		v, _ := src.Get(k)
		dst.Set(k, v)
	}
	return dst
}

// OrUndef returns Undefined for a nil pointer, else the pointee.
func OrUndef[T any](p *T) any {
	if p == nil {
		return jsjson.Undefined
	}
	return *p
}

// StrOrUndef returns Undefined for "", else s.
func StrOrUndef(s string) any {
	if s == "" {
		return jsjson.Undefined
	}
	return s
}
