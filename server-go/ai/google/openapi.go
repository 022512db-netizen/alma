package google

import "github.com/yetone/alma/server-go/ai/jsjson"

// truthy mirrors JS truthiness for decoded JSON values.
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
	case int:
		return t != 0
	}
	if jsjson.IsUndefined(v) {
		return false
	}
	return true
}

func isEmptyObjectSchema(v any) bool {
	o, ok := v.(*jsjson.Object)
	if !ok || o == nil {
		return false
	}
	if t, _ := o.Get("type"); t != "object" {
		return false
	}
	if p, ok := o.Get("properties"); ok && p != nil {
		if po, ok := p.(*jsjson.Object); ok && po.Len() > 0 {
			return false
		}
		if _, ok := p.(*jsjson.Object); !ok {
			return false
		}
	}
	ap, _ := o.Get("additionalProperties")
	return !truthy(ap)
}

// convertJSONSchemaToOpenAPISchema mirrors the TS function. It returns
// jsjson.Undefined for "undefined".
func convertJSONSchemaToOpenAPISchema(schema any, isRoot bool) any {
	if schema == nil || jsjson.IsUndefined(schema) {
		return jsjson.Undefined
	}
	if isEmptyObjectSchema(schema) {
		if isRoot {
			return jsjson.Undefined
		}
		o := schema.(*jsjson.Object)
		if d, _ := o.Get("description"); truthy(d) {
			return jsjson.Obj("type", "object", "description", d)
		}
		return jsjson.Obj("type", "object")
	}
	if _, ok := schema.(bool); ok {
		return jsjson.Obj("type", "boolean", "properties", jsjson.NewObject())
	}
	s, ok := schema.(*jsjson.Object)
	if !ok || s == nil {
		return jsjson.NewObject()
	}
	result := jsjson.NewObject()
	if d, _ := s.Get("description"); truthy(d) {
		result.Set("description", d)
	}
	if r, _ := s.Get("required"); truthy(r) {
		result.Set("required", r)
	}
	if f, _ := s.Get("format"); truthy(f) {
		result.Set("format", f)
	}
	if c, ok := s.Get("const"); ok {
		result.Set("enum", []any{c})
	}
	if t, _ := s.Get("type"); truthy(t) {
		if ta, ok := t.([]any); ok {
			hasNull := false
			var nonNull []any
			for _, x := range ta {
				if x == "null" {
					hasNull = true
				} else {
					nonNull = append(nonNull, x)
				}
			}
			if len(nonNull) == 0 {
				result.Set("type", "null")
			} else {
				alts := make([]any, len(nonNull))
				for i, x := range nonNull {
					alts[i] = jsjson.Obj("type", x)
				}
				result.Set("anyOf", alts)
				if hasNull {
					result.Set("nullable", true)
				}
			}
		} else {
			result.Set("type", t)
		}
	}
	if e, ok := s.Get("enum"); ok {
		result.Set("enum", e)
	}
	if p, _ := s.Get("properties"); p != nil {
		props := jsjson.NewObject()
		if po, ok := p.(*jsjson.Object); ok {
			for _, k := range po.Keys() {
				v, _ := po.Get(k)
				props.Set(k, convertJSONSchemaToOpenAPISchema(v, false))
			}
		}
		result.Set("properties", props)
	}
	if it, _ := s.Get("items"); truthy(it) {
		if ia, ok := it.([]any); ok {
			result.Set("items", convertList(ia))
		} else {
			result.Set("items", convertJSONSchemaToOpenAPISchema(it, false))
		}
	}
	if a, _ := s.Get("allOf"); truthy(a) {
		la, _ := a.([]any)
		result.Set("allOf", convertList(la))
	}
	if a, _ := s.Get("anyOf"); truthy(a) {
		la, _ := a.([]any)
		isNull := func(x any) bool {
			o, ok := x.(*jsjson.Object)
			if !ok || o == nil {
				return false
			}
			t, _ := o.Get("type")
			return t == "null"
		}
		hasNull := false
		var nonNull []any
		for _, x := range la {
			if isNull(x) {
				hasNull = true
			} else {
				nonNull = append(nonNull, x)
			}
		}
		if hasNull {
			if len(nonNull) == 1 {
				conv := convertJSONSchemaToOpenAPISchema(nonNull[0], false)
				if co, ok := conv.(*jsjson.Object); ok {
					result.Set("nullable", true)
					for _, k := range co.Keys() {
						v, _ := co.Get(k)
						result.Set(k, v)
					}
				}
			} else {
				result.Set("anyOf", convertList(nonNull))
				result.Set("nullable", true)
			}
		} else {
			result.Set("anyOf", convertList(la))
		}
	}
	if a, _ := s.Get("oneOf"); truthy(a) {
		la, _ := a.([]any)
		result.Set("oneOf", convertList(la))
	}
	if m, ok := s.Get("minLength"); ok {
		result.Set("minLength", m)
	}
	return result
}

func convertList(in []any) []any {
	out := make([]any, len(in))
	for i, x := range in {
		out[i] = convertJSONSchemaToOpenAPISchema(x, false)
	}
	return out
}
