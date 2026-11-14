package ai

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// Schema is the Go stand-in for FlexibleSchema: a JSON schema plus a
// validator. Validate returns the (possibly transformed) value.
type Schema struct {
	// JSONSchema is the schema sent to providers (*jsjson.Object keeps key
	// order; a JSON string is decoded by JSONSchemaFromString).
	JSONSchema any
	// Validate overrides the built-in JSON-schema validator when set.
	Validate func(value any) (any, error)
}

// JSONSchema wraps a JSON schema value (jsonSchema()).
func JSONSchema(schema any) *Schema { return &Schema{JSONSchema: schema} }

// MustJSONSchema decodes a JSON schema document, preserving key order.
func MustJSONSchema(doc string) *Schema {
	v, err := jsjson.DecodeString(doc)
	if err != nil {
		panic(err)
	}
	return &Schema{JSONSchema: v}
}

// JSONSchemaValue returns the schema value (an empty object schema for nil).
func (s *Schema) JSONSchemaValue() any {
	if s == nil || s.JSONSchema == nil {
		return jsjson.Obj("properties", jsjson.NewObject(), "additionalProperties", false)
	}
	return s.JSONSchema
}

// ValidateValue validates v, returning a TypeValidationError on failure
// (safeValidateTypes).
func (s *Schema) ValidateValue(v any) (any, error) {
	if s == nil {
		return v, nil
	}
	if s.Validate != nil {
		out, err := s.Validate(v)
		if err != nil {
			return nil, &provider.TypeValidationError{Value: v, Cause: err}
		}
		return out, nil
	}
	// jsonSchema() without a validate function accepts any value.
	return v, nil
}

// ValidatedJSONSchema is a schema whose input is checked by the built-in
// validator with zod object semantics (unknown keys are stripped, defaults
// filled in). It stands in for zodSchema(z.object(...)) tools.
func ValidatedJSONSchema(schema any) *Schema {
	return &Schema{JSONSchema: schema, Validate: func(v any) (any, error) {
		return validateJSONSchema(schema, v, "")
	}}
}

// MustValidatedJSONSchema decodes doc and returns ValidatedJSONSchema.
func MustValidatedJSONSchema(doc string) *Schema {
	return ValidatedJSONSchema(MustJSONSchema(doc).JSONSchema)
}

// ValidationError is a JSON-schema validation failure.
type ValidationError struct {
	Path    string
	Message string
}

func (e *ValidationError) Error() string {
	if e.Path == "" {
		return e.Message
	}
	return e.Path + ": " + e.Message
}

func verr(path, format string, a ...any) error {
	return &ValidationError{Path: path, Message: fmt.Sprintf(format, a...)}
}

func schemaObj(s any) *jsjson.Object {
	o, _ := s.(*jsjson.Object)
	return o
}

func jsType(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case float64:
		if x == math.Trunc(x) {
			return "integer"
		}
		return "number"
	case int:
		return "integer"
	case string:
		return "string"
	case []any:
		return "array"
	case *jsjson.Object:
		return "object"
	}
	return fmt.Sprintf("%T", v)
}

func typeMatches(want string, v any) bool {
	got := jsType(v)
	switch want {
	case "number":
		return got == "number" || got == "integer"
	case "integer":
		return got == "integer"
	}
	return got == want
}

// validateJSONSchema is a pragmatic subset validator: type, enum, const,
// properties/required/additionalProperties (+defaults), items, anyOf/oneOf,
// allOf, min/max length/items, minimum/maximum and pattern.
func validateJSONSchema(schema any, v any, path string) (any, error) {
	if b, ok := schema.(bool); ok {
		if !b {
			return nil, verr(path, "value not allowed")
		}
		return v, nil
	}
	s := schemaObj(schema)
	if s == nil {
		return v, nil
	}
	if t, ok := s.Get("type"); ok {
		var types []string
		switch tt := t.(type) {
		case string:
			types = []string{tt}
		case []any:
			for _, x := range tt {
				if str, ok := x.(string); ok {
					types = append(types, str)
				}
			}
		}
		if len(types) > 0 {
			ok := false
			for _, want := range types {
				if typeMatches(want, v) {
					ok = true
					break
				}
			}
			if !ok {
				return nil, verr(path, "expected %s, received %s", strings.Join(types, " | "), jsType(v))
			}
		}
	}
	if e, ok := s.Get("enum"); ok {
		if arr, ok := e.([]any); ok {
			found := false
			for _, x := range arr {
				if jsonEqual(x, v) {
					found = true
					break
				}
			}
			if !found {
				return nil, verr(path, "invalid enum value %s", jsjson.MarshalString(v))
			}
		}
	}
	if c, ok := s.Get("const"); ok && !jsonEqual(c, v) {
		return nil, verr(path, "expected %s", jsjson.MarshalString(c))
	}
	for _, key := range []string{"anyOf", "oneOf"} {
		if alts, ok := s.Get(key); ok {
			if arr, ok := alts.([]any); ok && len(arr) > 0 {
				var firstErr error
				matched := false
				for _, alt := range arr {
					out, err := validateJSONSchema(alt, v, path)
					if err == nil {
						v = out
						matched = true
						break
					}
					if firstErr == nil {
						firstErr = err
					}
				}
				if !matched {
					return nil, verr(path, "value does not match any of the allowed schemas")
				}
			}
		}
	}
	if all, ok := s.Get("allOf"); ok {
		if arr, ok := all.([]any); ok {
			for _, sub := range arr {
				out, err := validateJSONSchema(sub, v, path)
				if err != nil {
					return nil, err
				}
				v = out
			}
		}
	}
	switch x := v.(type) {
	case *jsjson.Object:
		return validateObject(s, x, path)
	case []any:
		if n, ok := numberOf(s, "minItems"); ok && float64(len(x)) < n {
			return nil, verr(path, "array must contain at least %s element(s)", jsjson.FormatNumber(n))
		}
		if n, ok := numberOf(s, "maxItems"); ok && float64(len(x)) > n {
			return nil, verr(path, "array must contain at most %s element(s)", jsjson.FormatNumber(n))
		}
		if items, ok := s.Get("items"); ok && !jsjson.IsUndefined(items) {
			out := make([]any, len(x))
			for i, el := range x {
				r, err := validateJSONSchema(items, el, fmt.Sprintf("%s[%d]", path, i))
				if err != nil {
					return nil, err
				}
				out[i] = r
			}
			return out, nil
		}
	case string:
		n := float64(len([]rune(x)))
		if m, ok := numberOf(s, "minLength"); ok && n < m {
			return nil, verr(path, "string must contain at least %s character(s)", jsjson.FormatNumber(m))
		}
		if m, ok := numberOf(s, "maxLength"); ok && n > m {
			return nil, verr(path, "string must contain at most %s character(s)", jsjson.FormatNumber(m))
		}
		if p := s.GetString("pattern"); p != "" {
			if re, err := regexp.Compile(p); err == nil && !re.MatchString(x) {
				return nil, verr(path, "string does not match pattern %s", p)
			}
		}
	case float64:
		if m, ok := numberOf(s, "minimum"); ok && x < m {
			return nil, verr(path, "number must be greater than or equal to %s", jsjson.FormatNumber(m))
		}
		if m, ok := numberOf(s, "maximum"); ok && x > m {
			return nil, verr(path, "number must be less than or equal to %s", jsjson.FormatNumber(m))
		}
	}
	return v, nil
}

func numberOf(s *jsjson.Object, k string) (float64, bool) {
	v, ok := s.Get(k)
	if !ok {
		return 0, false
	}
	f, ok := v.(float64)
	return f, ok
}

func validateObject(s *jsjson.Object, x *jsjson.Object, path string) (any, error) {
	props := schemaObj(func() any { v, _ := s.Get("properties"); return v }())
	out := x.Clone()
	if req, ok := s.Get("required"); ok {
		if arr, ok := req.([]any); ok {
			for _, r := range arr {
				name, _ := r.(string)
				if !x.Has(name) {
					if props != nil {
						if ps := schemaObj(func() any { v, _ := props.Get(name); return v }()); ps != nil && ps.Has("default") {
							continue
						}
					}
					return nil, verr(joinPath(path, name), "required")
				}
			}
		}
	}
	if props == nil {
		return out, nil
	}
	// Output keys follow the schema's property order (zod object semantics).
	res := jsjson.NewObject()
	for _, name := range props.Keys() {
		ps, _ := props.Get(name)
		val, has := x.Get(name)
		if !has {
			if o := schemaObj(ps); o != nil {
				if d, ok := o.Get("default"); ok {
					res.Set(name, d)
				}
			}
			continue
		}
		r, err := validateJSONSchema(ps, val, joinPath(path, name))
		if err != nil {
			return nil, err
		}
		res.Set(name, r)
	}
	ap, hasAP := s.Get("additionalProperties")
	for _, k := range x.Keys() {
		if props.Has(k) {
			continue
		}
		val, _ := x.Get(k)
		if !hasAP {
			res.Set(k, val)
			continue
		}
		if b, ok := ap.(bool); ok {
			if b {
				res.Set(k, val)
			}
			// false: zod's default object mode strips unknown keys.
			continue
		}
		r, err := validateJSONSchema(ap, val, joinPath(path, k))
		if err != nil {
			return nil, err
		}
		res.Set(k, r)
	}
	return res, nil
}

func joinPath(path, k string) string {
	if path == "" {
		return k
	}
	return path + "." + k
}

func jsonEqual(a, b any) bool {
	return jsjson.MarshalString(a) == jsjson.MarshalString(b)
}
