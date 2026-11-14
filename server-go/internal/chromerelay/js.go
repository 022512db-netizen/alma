package chromerelay

import (
	"errors"
	"math"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The relay's values come from the extension's JSON, and the Node code that
// handles them is JavaScript: property reads on whatever arrived, ||
// fallbacks, === and String(). These helpers are those operations on jsonx
// values, with undefinedV for a missing value.

type undefinedT struct{}

// undefinedV is JavaScript's undefined (a missing key, a missing result).
var undefinedV any = undefinedT{}

func isUndef(v any) bool { _, ok := v.(undefinedT); return ok }

// get is v[key] for an own property (undefined for a missing key and for
// every non-object; the caller handles null/undefined receivers).
func get(v any, key string) any {
	if o, ok := jsonx.AsObject(v); ok {
		if x, ok := o.Get(key); ok {
			return x
		}
	}
	return undefinedV
}

// field is o[key] (undefined when absent).
func field(o *jsonx.Object, key string) any {
	if x, ok := o.Get(key); ok {
		return x
	}
	return undefinedV
}

// truthy is JS truthiness (undefined is falsy).
func truthy(v any) bool {
	if isUndef(v) {
		return false
	}
	return jsonx.Truthy(v)
}

// or is `a || b`.
func or(a, b any) any {
	if truthy(a) {
		return a
	}
	return b
}

// strictEq is a === b for two values parsed from separate JSON documents
// (objects and arrays are never the same object).
func strictEq(a, b any) bool {
	switch x := a.(type) {
	case undefinedT:
		return isUndef(b)
	case nil:
		return b == nil
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	}
	return false
}

// setDef is `{ ..., [key]: v }` as JSON.stringify sees it: an undefined
// value leaves the key out.
func setDef(o *jsonx.Object, key string, v any) {
	if isUndef(v) {
		o.Delete(key)
		return
	}
	o.Set(key, v)
}

// errNoPrimitive is ToPrimitive's TypeError for an object whose own
// toString (and valueOf) are not callable: a JSON object with a "toString"
// key.
var errNoPrimitive = errors.New("Cannot convert object to primitive value")

// jsString is String(v) (template literals, Error(msg), RegExp#test): ok is
// false where JavaScript throws — an object with its own toString key,
// anywhere an array's join reaches.
func jsString(v any) (string, bool) {
	switch x := v.(type) {
	case undefinedT:
		return "undefined", true
	case *jsonx.Object:
		if x.Has("toString") {
			return "", false
		}
		return "[object Object]", true
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			if e == nil {
				continue
			}
			s, ok := jsString(e)
			if !ok {
				return "", false
			}
			parts[i] = s
		}
		return strings.Join(parts, ","), true
	}
	return jsonx.ToString(v), true
}

// jsNumber is Number(v) (unary minus's operand), ok false where it throws.
func jsNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case undefinedT:
		return math.NaN(), true
	case *jsonx.Object:
		if x.Has("toString") {
			return 0, false
		}
		return math.NaN(), true
	case []any:
		s, ok := jsString(x)
		if !ok {
			return 0, false
		}
		return jsonx.StringToNumber(s), true
	}
	return jsonx.ToNumber(v), true
}

// numString is String(n) for a number.
func numString(n float64) string { return jsonx.ToString(n) }

// readProp is `v.key` where v may be null or undefined: JavaScript's
// TypeError message for those.
func readProp(v any, key string) (any, error) {
	if v == nil {
		return nil, errors.New("Cannot read properties of null (reading '" + key + "')")
	}
	if isUndef(v) {
		return nil, errors.New("Cannot read properties of undefined (reading '" + key + "')")
	}
	return get(v, key), nil
}

// errorMessage is the message of `new Error(x)` for an error value the
// extension sent (handleMessage): a string as is, else x.message || JSON.
// ok is false where String() throws (Node leaves the request pending).
func errorMessage(e any) (string, bool) {
	if s, ok := e.(string); ok {
		return s, true
	}
	m := get(e, "message")
	if truthy(m) {
		return jsString(m)
	}
	return string(jsonx.Marshal(e)), true
}
