package mcpclient

import (
	"errors"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The SDK parses every result with its zod schemas: known keys come out in
// schema order (unknown ones dropped, or kept after them for loose
// objects), and a value of the wrong type fails the whole call. These
// helpers do the parts that change what Alma stores or answers.

var errInvalidResult = errors.New("Invalid result")

// pick copies keys (in this order) that are present in o.
func pick(o *jsonx.Object, keys ...string) *jsonx.Object {
	out := jsonx.NewObject()
	for _, k := range keys {
		if v, ok := o.Get(k); ok {
			out.Set(k, v)
		}
	}
	return out
}

// loose is a catchall object: known keys first, then the rest in order.
func loose(o *jsonx.Object, known ...string) *jsonx.Object {
	out := pick(o, known...)
	for _, k := range o.Keys() {
		if !out.Has(k) {
			out.Set(k, o.Val(k))
		}
	}
	return out
}

func optString(o *jsonx.Object, k string) bool {
	v, ok := o.Get(k)
	if !ok {
		return true
	}
	_, isStr := v.(string)
	return isStr
}

// annotations is AnnotationsSchema (audience, priority, lastModified).
func annotations(v any) (any, bool) {
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, false
	}
	return pick(o, "audience", "priority", "lastModified"), true
}

// toolEntry is one tools/list entry as MCPClientManager keeps it:
// {name, description, _meta, inputSchema}; hasOutput reports an
// outputSchema (the SDK then requires structuredContent from tools/call).
func toolEntry(v any) (entry *jsonx.Object, hasOutput bool, err error) {
	t, ok := jsonx.AsObject(v)
	if !ok {
		return nil, false, errInvalidResult
	}
	if _, ok := t.Val("name").(string); !ok || !optString(t, "description") {
		return nil, false, errInvalidResult
	}
	in, ok := jsonx.AsObject(t.Val("inputSchema"))
	if !ok || in.Val("type") != "object" {
		return nil, false, errInvalidResult
	}
	if p, has := in.Get("properties"); has {
		if _, ok := jsonx.AsObject(p); !ok {
			return nil, false, errInvalidResult
		}
	}
	if r, has := in.Get("required"); has {
		list, ok := r.([]any)
		if !ok {
			return nil, false, errInvalidResult
		}
		for _, e := range list {
			if _, ok := e.(string); !ok {
				return nil, false, errInvalidResult
			}
		}
	}
	out := jsonx.NewObject()
	out.Set("name", t.Val("name"))
	if d, ok := t.Get("description"); ok {
		out.Set("description", d)
	}
	if m, ok := t.Get("_meta"); ok {
		if _, isObj := jsonx.AsObject(m); !isObj {
			return nil, false, errInvalidResult
		}
		out.Set("_meta", m)
	}
	out.Set("inputSchema", loose(in, "type", "properties", "required"))
	_, hasOutput = jsonx.AsObject(t.Val("outputSchema"))
	return out, hasOutput, nil
}

// resourceEntry is a resources/list entry as kept:
// {uri, name, title, description, mimeType, size, annotations} (size is
// not in the SDK's ResourceSchema, so it is always stripped).
func resourceEntry(v any) (*jsonx.Object, error) {
	r, ok := jsonx.AsObject(v)
	if !ok {
		return nil, errInvalidResult
	}
	if _, ok := r.Val("uri").(string); !ok {
		return nil, errInvalidResult
	}
	if _, ok := r.Val("name").(string); !ok {
		return nil, errInvalidResult
	}
	for _, k := range []string{"title", "description", "mimeType"} {
		if !optString(r, k) {
			return nil, errInvalidResult
		}
	}
	out := pick(r, "uri", "name", "title", "description", "mimeType")
	if a, has := r.Get("annotations"); has {
		ann, ok := annotations(a)
		if !ok {
			return nil, errInvalidResult
		}
		out.Set("annotations", ann)
	}
	return out, nil
}

// templateEntry is a resources/templates/list entry as kept:
// {uriTemplate, name, title, description, mimeType, annotations}.
func templateEntry(v any) (*jsonx.Object, error) {
	r, ok := jsonx.AsObject(v)
	if !ok {
		return nil, errInvalidResult
	}
	if _, ok := r.Val("uriTemplate").(string); !ok {
		return nil, errInvalidResult
	}
	if _, ok := r.Val("name").(string); !ok {
		return nil, errInvalidResult
	}
	for _, k := range []string{"title", "description", "mimeType"} {
		if !optString(r, k) {
			return nil, errInvalidResult
		}
	}
	out := pick(r, "uriTemplate", "name", "title", "description", "mimeType")
	if a, has := r.Get("annotations"); has {
		ann, ok := annotations(a)
		if !ok {
			return nil, errInvalidResult
		}
		out.Set("annotations", ann)
	}
	return out, nil
}

// listOf reads result[key] as an array (missing: empty).
func listOf(v any, key string, required bool) ([]any, error) {
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, errInvalidResult
	}
	l, has := o.Get(key)
	if !has {
		if required {
			return nil, errInvalidResult
		}
		return nil, nil
	}
	list, ok := l.([]any)
	if !ok {
		return nil, errInvalidResult
	}
	return list, nil
}

// callToolResult is CallToolResultSchema (a loose object): _meta,
// content (default []), structuredContent, isError, then the rest.
func callToolResult(v any) (*jsonx.Object, error) {
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, errInvalidResult
	}
	if c, has := o.Get("content"); has {
		if _, ok := c.([]any); !ok {
			return nil, errInvalidResult
		}
	}
	out := jsonx.NewObject()
	if m, has := o.Get("_meta"); has {
		out.Set("_meta", m)
	}
	if c, has := o.Get("content"); has {
		out.Set("content", c)
	} else {
		out.Set("content", []any{})
	}
	for _, k := range []string{"structuredContent", "isError"} {
		if x, has := o.Get(k); has {
			out.Set(k, x)
		}
	}
	for _, k := range o.Keys() {
		if !out.Has(k) {
			out.Set(k, o.Val(k))
		}
	}
	return out, nil
}
