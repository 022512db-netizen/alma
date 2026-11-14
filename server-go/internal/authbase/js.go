package authbase

import (
	"fmt"
	"math"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// JavaScript value helpers for code that ports the services' property
// reads on parsed JSON (B16): undefined is a value of its own, so `a || b`,
// `a ?? b` and JSON.stringify's dropped keys come out as in Node.

type undefined struct{}

// Undefined is JavaScript's undefined (never stored in a jsonx.Object).
var Undefined any = undefined{}

// IsUndef reports v === undefined.
func IsUndef(v any) bool { _, ok := v.(undefined); return ok }

// Nullish is v == null.
func Nullish(v any) bool { return v == nil || IsUndef(v) }

// Get is v[k] for a parsed JSON value: a TypeError for null/undefined,
// undefined for a missing key or a primitive without that property.
func Get(v any, k string) (any, error) {
	switch x := v.(type) {
	case nil:
		return nil, fmt.Errorf("Cannot read properties of null (reading '%s')", k)
	case undefined:
		return nil, fmt.Errorf("Cannot read properties of undefined (reading '%s')", k)
	case *jsonx.Object:
		if x == nil {
			return nil, fmt.Errorf("Cannot read properties of null (reading '%s')", k)
		}
		if val, ok := x.Get(k); ok {
			return val, nil
		}
	case string:
		if k == "length" {
			return float64(len([]rune(x))), nil
		}
	case []any:
		if k == "length" {
			return float64(len(x)), nil
		}
	}
	return Undefined, nil
}

// Opt is v?.[k]: undefined for null/undefined v.
func Opt(v any, k string) any {
	if Nullish(v) {
		return Undefined
	}
	r, _ := Get(v, k)
	return r
}

// Truthy is JS truthiness (undefined is falsy).
func Truthy(v any) bool {
	if IsUndef(v) {
		return false
	}
	return jsonx.Truthy(v)
}

// Or is a || b.
func Or(a, b any) any {
	if Truthy(a) {
		return a
	}
	return b
}

// Number is Number(v) (undefined → NaN).
func Number(v any) float64 {
	if IsUndef(v) {
		return math.NaN()
	}
	return jsonx.ToNumber(v)
}

// String is String(v) / a template literal's `${v}`.
func String(v any) string {
	if IsUndef(v) {
		return "undefined"
	}
	return jsonx.ToString(v)
}

// Round is Math.round.
func Round(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	return math.Floor(x + 0.5)
}

// Set is o[k] = v for an object JSON.stringify later writes: undefined is
// not stored (stringify drops it).
func Set(o *jsonx.Object, k string, v any) {
	if !IsUndef(v) {
		o.Set(k, v)
	}
}
