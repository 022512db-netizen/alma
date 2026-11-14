package anthropic

import (
	"strings"
	"unicode"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

var supportedStringFormats = map[string]bool{
	"date-time": true, "time": true, "date": true, "duration": true, "email": true,
	"hostname": true, "uri": true, "ipv4": true, "ipv6": true, "uuid": true,
}

var descriptionConstraintKeys = []string{
	"minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf",
	"minLength", "maxLength", "pattern", "minItems", "maxItems", "uniqueItems",
	"minProperties", "maxProperties", "not",
}

// sanitizeJSONSchema mirrors sanitizeJsonSchema (output_config.format).
func sanitizeJSONSchema(schema any) any {
	o, ok := schema.(*jsjson.Object)
	if !ok || o == nil {
		return schema
	}
	return sanitizeSchema(o)
}

func sanitizeDefinition(d any) any {
	if o, ok := d.(*jsjson.Object); ok && o != nil {
		return sanitizeSchema(o)
	}
	return d
}

func notNull(o *jsjson.Object, k string) (any, bool) {
	v, ok := o.Get(k)
	if !ok || v == nil {
		return nil, false
	}
	return v, true
}

func sanitizeMap(v any) any {
	m, ok := v.(*jsjson.Object)
	if !ok || m == nil {
		return jsjson.NewObject()
	}
	out := jsjson.NewObject()
	for _, k := range m.Keys() {
		d, _ := m.Get(k)
		out.Set(k, sanitizeDefinition(d))
	}
	return out
}

func sanitizeList(v any) any {
	arr, ok := v.([]any)
	if !ok {
		return v
	}
	out := make([]any, len(arr))
	for i, d := range arr {
		out[i] = sanitizeDefinition(d)
	}
	return out
}

func sanitizeSchema(s *jsjson.Object) *jsjson.Object {
	r := jsjson.NewObject()
	if v, ok := notNull(s, "$ref"); ok {
		return jsjson.Obj("$ref", v)
	}
	for _, k := range []string{"$schema", "$id", "title", "description"} {
		if v, ok := notNull(s, k); ok {
			r.Set(k, v)
		}
	}
	for _, k := range []string{"default", "const"} {
		if v, ok := s.Get(k); ok {
			r.Set(k, v)
		}
	}
	for _, k := range []string{"enum", "type"} {
		if v, ok := notNull(s, k); ok {
			r.Set(k, v)
		}
	}
	if v, ok := notNull(s, "anyOf"); ok {
		r.Set("anyOf", sanitizeList(v))
	} else if v, ok := notNull(s, "oneOf"); ok {
		r.Set("anyOf", sanitizeList(v))
	}
	if v, ok := notNull(s, "allOf"); ok {
		r.Set("allOf", sanitizeList(v))
	}
	if v, ok := notNull(s, "definitions"); ok {
		r.Set("definitions", sanitizeMap(v))
	}
	if v, ok := notNull(s, "$defs"); ok {
		r.Set("$defs", sanitizeMap(v))
	}
	props, hasProps := notNull(s, "properties")
	if t, _ := s.Get("type"); t == "object" || hasProps {
		if hasProps {
			r.Set("properties", sanitizeMap(props))
		}
		r.Set("additionalProperties", false)
		if v, ok := notNull(s, "required"); ok {
			r.Set("required", v)
		}
	}
	if v, ok := notNull(s, "items"); ok {
		if _, isArr := v.([]any); isArr {
			r.Set("items", sanitizeList(v))
		} else {
			r.Set("items", sanitizeDefinition(v))
		}
	}
	format, _ := s.Get("format")
	if fs, ok := format.(string); ok && supportedStringFormats[fs] {
		r.Set("format", fs)
	}
	if c, ok := constraintDescription(s); ok {
		if d, ok := r.Get("description"); ok {
			r.Set("description", jsString(d)+"\n"+c)
		} else {
			r.Set("description", c)
		}
	}
	return r
}

func constraintDescription(s *jsjson.Object) (string, bool) {
	var parts []string
	for _, k := range descriptionConstraintKeys {
		v, ok := s.Get(k)
		if !ok || v == nil || v == false {
			continue
		}
		parts = append(parts, formatConstraintName(k)+": "+formatConstraintValue(v))
	}
	if f, ok := s.Get("format"); ok {
		if fs, ok := f.(string); ok && !supportedStringFormats[fs] {
			parts = append(parts, "format: "+fs)
		}
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "; ") + ".", true
}

func formatConstraintName(k string) string {
	var b strings.Builder
	for _, r := range k {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte(' ')
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func formatConstraintValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return jsjson.MarshalString(v)
}

// jsString is `${v}` for the JSON values a schema description can hold.
func jsString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return jsjson.FormatNumber(t)
	case bool:
		if t {
			return "true"
		}
		return "false"
	case nil:
		return "null"
	case *jsjson.Object:
		return "[object Object]"
	}
	return jsjson.MarshalString(v)
}
