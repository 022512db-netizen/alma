// Package jsjson reproduces JavaScript's JSON.parse / JSON.stringify behaviour
// closely enough that bytes produced in Go match bytes produced by the AI SDK
// running in Node: object keys keep insertion order (integer-like keys first,
// ascending, as V8 orders them), no HTML escaping, numbers in ECMAScript form.
package jsjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Object is an insertion-ordered JSON object, the Go stand-in for a plain JS
// object. A nil *Object marshals as null.
type Object struct {
	keys []string
	vals map[string]any
}

// NewObject returns an empty object.
func NewObject() *Object { return &Object{vals: map[string]any{}} }

// Obj builds an object from alternating key, value arguments. Values that are
// Undefined are skipped, mirroring `...(x != null ? {k: x} : {})` patterns.
func Obj(kv ...any) *Object {
	o := NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		k, _ := kv[i].(string)
		if IsUndefined(kv[i+1]) {
			continue
		}
		o.Set(k, kv[i+1])
	}
	return o
}

// Set assigns k=v, keeping the original position of an existing key.
func (o *Object) Set(k string, v any) {
	if o.vals == nil {
		o.vals = map[string]any{}
	}
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = v
}

// Get returns the value for k.
func (o *Object) Get(k string) (any, bool) {
	if o == nil || o.vals == nil {
		return nil, false
	}
	v, ok := o.vals[k]
	return v, ok
}

// GetString returns the string value for k, or "" when absent or not a string.
func (o *Object) GetString(k string) string {
	v, _ := o.Get(k)
	s, _ := v.(string)
	return s
}

// Has reports whether k is present.
func (o *Object) Has(k string) bool { _, ok := o.Get(k); return ok }

// Delete removes k.
func (o *Object) Delete(k string) {
	if o == nil || o.vals == nil {
		return
	}
	if _, ok := o.vals[k]; !ok {
		return
	}
	delete(o.vals, k)
	for i, kk := range o.keys {
		if kk == k {
			o.keys = append(o.keys[:i:i], o.keys[i+1:]...)
			break
		}
	}
}

// Len returns the number of keys.
func (o *Object) Len() int {
	if o == nil {
		return 0
	}
	return len(o.keys)
}

// Keys returns the keys in JS enumeration order.
func (o *Object) Keys() []string {
	if o == nil {
		return nil
	}
	return jsKeyOrder(o.keys)
}

// Clone returns a shallow copy.
func (o *Object) Clone() *Object {
	if o == nil {
		return nil
	}
	c := &Object{keys: append([]string(nil), o.keys...), vals: make(map[string]any, len(o.vals))}
	for k, v := range o.vals {
		c.vals[k] = v
	}
	return c
}

// ToMap converts to a plain map (order is lost).
func (o *Object) ToMap() map[string]any {
	if o == nil {
		return nil
	}
	m := make(map[string]any, len(o.vals))
	for k, v := range o.vals {
		m[k] = v
	}
	return m
}

func isArrayIndex(k string) bool {
	if k == "" || len(k) > 10 {
		return false
	}
	if k != "0" && k[0] == '0' {
		return false
	}
	for i := 0; i < len(k); i++ {
		if k[i] < '0' || k[i] > '9' {
			return false
		}
	}
	n, err := strconv.ParseUint(k, 10, 64)
	return err == nil && n < 4294967295
}

func jsKeyOrder(keys []string) []string {
	var idx, rest []string
	for _, k := range keys {
		if isArrayIndex(k) {
			idx = append(idx, k)
		} else {
			rest = append(rest, k)
		}
	}
	if len(idx) == 0 {
		return append([]string(nil), keys...)
	}
	sort.Slice(idx, func(i, j int) bool {
		a, _ := strconv.ParseUint(idx[i], 10, 64)
		b, _ := strconv.ParseUint(idx[j], 10, 64)
		return a < b
	})
	return append(idx, rest...)
}

// MarshalJSON implements json.Marshaler with JS key order.
func (o *Object) MarshalJSON() ([]byte, error) {
	if o == nil {
		return []byte("null"), nil
	}
	var buf bytes.Buffer
	buf.WriteByte('{')
	first := true
	for _, k := range o.Keys() {
		v := o.vals[k]
		if IsUndefined(v) {
			continue
		}
		if !first {
			buf.WriteByte(',')
		}
		first = false
		kb, _ := Marshal(k)
		buf.Write(kb)
		buf.WriteByte(':')
		vb, err := Marshal(v)
		if err != nil {
			return nil, err
		}
		buf.Write(vb)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// UnmarshalJSON decodes preserving order; nested objects become *Object.
func (o *Object) UnmarshalJSON(b []byte) error {
	v, err := Decode(b)
	if err != nil {
		return err
	}
	obj, ok := v.(*Object)
	if !ok {
		if v == nil {
			*o = Object{}
			return nil
		}
		return fmt.Errorf("jsjson: expected object, got %T", v)
	}
	*o = *obj
	return nil
}

// undefinedT marks a JS `undefined` value: object keys holding it are omitted.
type undefinedT struct{}

// Undefined is the JS undefined value.
var Undefined any = undefinedT{}

// IsUndefined reports whether v is Undefined.
func IsUndefined(v any) bool { _, ok := v.(undefinedT); return ok }

// Marshal is JSON.stringify for Go values. Go maps marshal with sorted keys;
// use *Object or json.RawMessage (normalized) to control order.
func Marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	out := bytes.TrimRight(buf.Bytes(), "\n")
	return unescapeLineSeparators(out), nil
}

// MustMarshal panics on error.
func MustMarshal(v any) []byte {
	b, err := Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// MarshalString returns Marshal(v) as a string ("" on error).
func MarshalString(v any) string {
	b, err := Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// Go always escapes U+2028/U+2029; JSON.stringify does not.
func unescapeLineSeparators(b []byte) []byte {
	if !bytes.Contains(b, []byte(`\u202`)) {
		return b
	}
	var out bytes.Buffer
	for i := 0; i < len(b); i++ {
		if b[i] == '\\' && i+5 < len(b) && b[i+1] == 'u' && b[i+2] == '2' && b[i+3] == '0' && b[i+4] == '2' && (b[i+5] == '8' || b[i+5] == '9') {
			if b[i+5] == '8' {
				out.WriteString(" ")
			} else {
				out.WriteString(" ")
			}
			i += 5
			continue
		}
		if b[i] == '\\' && i+1 < len(b) {
			out.WriteByte(b[i])
			out.WriteByte(b[i+1])
			i++
			continue
		}
		out.WriteByte(b[i])
	}
	return out.Bytes()
}

// Decode is JSON.parse: objects become *Object, numbers float64, arrays []any.
func Decode(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("jsjson: unexpected data after top-level value")
	}
	return v, nil
}

// DecodeString is Decode for a string.
func DecodeString(s string) (any, error) { return Decode([]byte(s)) }

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			o := NewObject()
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, _ := kt.(string)
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				o.Set(k, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return o, nil
		case '[':
			arr := []any{}
			for dec.More() {
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return arr, nil
		}
		return nil, fmt.Errorf("jsjson: unexpected delimiter %v", t)
	case json.Number:
		f, err := strconv.ParseFloat(string(t), 64)
		if err != nil {
			// JSON.parse yields Infinity for huge literals.
			if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
				return f, nil
			}
			return nil, err
		}
		return f, nil
	default:
		return t, nil
	}
}

// Normalize returns JSON.stringify(JSON.parse(raw)).
func Normalize(raw []byte) ([]byte, error) {
	v, err := Decode(raw)
	if err != nil {
		return nil, err
	}
	return Marshal(v)
}

// NormalizeRaw normalizes raw JSON into a json.RawMessage.
func NormalizeRaw(raw []byte) (json.RawMessage, error) {
	b, err := Normalize(raw)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

// ToValue converts any Go value into the JS-like representation (*Object,
// []any, float64, string, bool, nil) by round-tripping through JSON.
func ToValue(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	b, err := Marshal(v)
	if err != nil {
		return nil, err
	}
	return Decode(b)
}

// FormatNumber renders a float64 the way JS Number#toString does in JSON.
func FormatNumber(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "null"
	}
	b, _ := json.Marshal(f)
	return string(b)
}

// IsObjectLike reports whether v is a JSON object value.
func IsObjectLike(v any) bool {
	switch t := v.(type) {
	case *Object:
		return t != nil
	case map[string]any:
		return true
	case json.RawMessage:
		s := strings.TrimSpace(string(t))
		return strings.HasPrefix(s, "{")
	}
	return false
}

// MarshalJSON renders undefined as null (JSON.stringify does so inside arrays).
func (undefinedT) MarshalJSON() ([]byte, error) { return []byte("null"), nil }
