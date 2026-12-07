package turns

// G35: an MCP tool's input checked in Go. getMCPToolSet (mcp-client.ts)
// turns each MCP inputSchema into zod through jsonSchemaToZod, and the AI
// SDK validates a call's input against that zod schema. The schema the turn
// carries is that zod's z.toJSONSchema (zodSchema, normalizeToolSchemas), a
// small fixed vocabulary; compileMCPSchema reads it back into the zod it came
// from, and parse is that zod's safeParse when it succeeds. Anything outside
// the vocabulary, and every input zod would reject, goes to Node as before
// (its error message is the AI SDK's).

import (
	"math"
	"slices"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

type zodKind int

const (
	zodAny    zodKind = iota // z.any(): {}
	zodString                // z.string()
	zodEnum                  // z.enum([...]): strings only
	zodNumber                // z.number()
	zodInt                   // z.number().int(): a safe integer
	zodBool                  // z.boolean()
	zodNull                  // z.null()
	zodArray                 // z.array(items)
	zodObject                // z.object(props): unknown keys stripped
	zodRecord                // z.record(z.string(), z.any())
)

// zodMaxSafe is Number.MAX_SAFE_INTEGER, z.number().int()'s bounds.
const zodMaxSafe = 9007199254740991.0

type zodNode struct {
	kind     zodKind
	enum     []string
	items    *zodNode
	keys     []string
	props    []*zodNode
	required []bool
}

// compileMCPSchema reads a tool's inputSchema (decoded) back into its zod;
// ok=false for a schema jsonSchemaToZod and z.toJSONSchema would not write.
func compileMCPSchema(v any) (*zodNode, bool) {
	o, ok := v.(*jsjson.Object)
	if !ok || o == nil {
		return nil, false
	}
	if s, has := o.Get("$schema"); has {
		if s != "http://json-schema.org/draft-07/schema#" {
			return nil, false
		}
		o = o.Clone()
		o.Delete("$schema")
	}
	n, ok := compileZod(o)
	if !ok || n.kind != zodObject {
		return nil, false
	}
	return n, true
}

// zodKeysIn reports that every key of o is one of allowed.
func zodKeysIn(o *jsjson.Object, allowed ...string) bool {
	for _, k := range o.Keys() {
		if !slices.Contains(allowed, k) {
			return false
		}
	}
	return true
}

func compileZod(v any) (*zodNode, bool) {
	o, ok := v.(*jsjson.Object)
	if !ok || o == nil {
		return nil, false
	}
	if o.Len() == 0 {
		return &zodNode{kind: zodAny}, true
	}
	if d, has := o.Get("description"); has {
		if _, ok := d.(string); !ok {
			return nil, false
		}
	}
	typ, _ := o.Get("type")
	ts, _ := typ.(string)
	switch ts {
	case "string":
		if e, has := o.Get("enum"); has {
			list, ok := e.([]any)
			if !ok || len(list) == 0 || !zodKeysIn(o, "type", "enum") {
				return nil, false
			}
			n := &zodNode{kind: zodEnum}
			for _, x := range list {
				s, ok := x.(string)
				if !ok {
					return nil, false
				}
				n.enum = append(n.enum, s)
			}
			return n, true
		}
		if !zodKeysIn(o, "type", "description") {
			return nil, false
		}
		return &zodNode{kind: zodString}, true
	case "number":
		if !zodKeysIn(o, "type", "description") {
			return nil, false
		}
		return &zodNode{kind: zodNumber}, true
	case "integer":
		lo, _ := o.Get("minimum")
		hi, _ := o.Get("maximum")
		if !zodKeysIn(o, "type", "minimum", "maximum", "description") || lo != -zodMaxSafe || hi != zodMaxSafe {
			return nil, false
		}
		return &zodNode{kind: zodInt}, true
	case "boolean", "null":
		if !zodKeysIn(o, "type") {
			return nil, false
		}
		if ts == "null" {
			return &zodNode{kind: zodNull}, true
		}
		return &zodNode{kind: zodBool}, true
	case "array":
		items, has := o.Get("items")
		if !has || !zodKeysIn(o, "type", "items") {
			return nil, false
		}
		it, ok := compileZod(items)
		if !ok {
			return nil, false
		}
		return &zodNode{kind: zodArray, items: it}, true
	case "object":
		if ap, _ := o.Get("additionalProperties"); ap != false {
			return nil, false
		}
		req, hasReq := o.Get("required")
		reqList, ok := req.([]any)
		if hasReq && !ok {
			return nil, false
		}
		if pn, has := o.Get("propertyNames"); has {
			pno, ok := pn.(*jsjson.Object)
			if !ok || pno == nil || pno.Len() != 1 || pno.GetString("type") != "string" || len(reqList) != 0 ||
				!zodKeysIn(o, "type", "propertyNames", "additionalProperties", "required") {
				return nil, false
			}
			return &zodNode{kind: zodRecord}, true
		}
		props, _ := o.Get("properties")
		po, ok := props.(*jsjson.Object)
		if !ok || po == nil || !zodKeysIn(o, "type", "properties", "required", "additionalProperties") {
			return nil, false
		}
		n := &zodNode{kind: zodObject}
		reqd := map[string]bool{}
		for _, r := range reqList {
			s, ok := r.(string)
			if !ok || !po.Has(s) {
				return nil, false
			}
			reqd[s] = true
		}
		for _, k := range po.Keys() {
			if k == "__proto__" {
				return nil, false
			}
			pv, _ := po.Get(k)
			child, ok := compileZod(pv)
			if !ok {
				return nil, false
			}
			n.keys = append(n.keys, k)
			n.props = append(n.props, child)
			n.required = append(n.required, reqd[k])
		}
		return n, true
	}
	return nil, false
}

// parse is the zod's safeParse(x).data when it succeeds; ok=false for a
// failure or an input whose result this port does not mirror.
func (z *zodNode) parse(x any) (any, bool) {
	switch z.kind {
	case zodAny:
		return x, true
	case zodString:
		s, ok := x.(string)
		return s, ok
	case zodEnum:
		s, ok := x.(string)
		return s, ok && slices.Contains(z.enum, s)
	case zodNumber, zodInt:
		n, ok := x.(float64)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, false
		}
		if z.kind == zodInt && (n != math.Trunc(n) || math.Abs(n) > zodMaxSafe) {
			return nil, false
		}
		if n == 0 {
			n = 0 // -0 → 0, as JSON round trips it
		}
		return n, true
	case zodBool:
		b, ok := x.(bool)
		return b, ok
	case zodNull:
		return nil, x == nil
	case zodArray:
		a, ok := x.([]any)
		if !ok {
			return nil, false
		}
		out := make([]any, len(a))
		for i, e := range a {
			v, ok := z.items.parse(e)
			if !ok {
				return nil, false
			}
			out[i] = v
		}
		return out, true
	case zodObject:
		in, ok := x.(*jsjson.Object)
		if !ok || in == nil {
			return nil, false
		}
		out := jsjson.NewObject()
		for i, k := range z.keys {
			v, present := in.Get(k)
			if !present || jsjson.IsUndefined(v) {
				if z.required[i] && z.props[i].kind != zodAny {
					return nil, false
				}
				continue
			}
			pv, ok := z.props[i].parse(v)
			if !ok {
				return nil, false
			}
			out.Set(k, pv)
		}
		return out, true
	case zodRecord:
		in, ok := x.(*jsjson.Object)
		if !ok || in == nil {
			return nil, false
		}
		out := jsjson.NewObject()
		for _, k := range in.Keys() {
			if k == "__proto__" {
				return nil, false // the record's assignment sets the prototype
			}
			v, _ := in.Get(k)
			out.Set(k, v)
		}
		return out, true
	}
	return nil, false
}
