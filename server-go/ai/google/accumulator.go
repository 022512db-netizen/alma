package google

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// jsonAccumulator mirrors GoogleJSONAccumulator: it rebuilds a function
// call's arguments from Vertex streamed partialArgs and emits JSON text
// deltas.
type jsonAccumulator struct {
	accumulated *jsjson.Object
	jsonText    string
	pathStack   []stackEntry
	stringOpen  bool
}

// segment is a string (object key) or an int (array index).
type segment = any

type stackEntry struct {
	segment    segment
	isArray    bool
	childCount int
}

// jsArray is a JS array that can grow by index (holes render as null).
type jsArray struct{ items []any }

func (a *jsArray) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, v := range a.items {
		if i > 0 {
			buf.WriteByte(',')
		}
		b, err := jsjson.Marshal(v)
		if err != nil {
			return nil, err
		}
		buf.Write(b)
	}
	buf.WriteByte(']')
	return buf.Bytes(), nil
}

func newJSONAccumulator() *jsonAccumulator {
	return &jsonAccumulator{accumulated: jsjson.NewObject()}
}

type partialArg struct {
	jsonPath     string
	stringValue  *string
	numberValue  *float64
	boolValue    *bool
	hasNullValue bool
	willContinue bool
}

func parsePartialArg(v any) partialArg {
	o, _ := v.(*jsjson.Object)
	var p partialArg
	if o == nil {
		return p
	}
	p.jsonPath, _ = getStr(o, "jsonPath")
	if s, ok := getStr(o, "stringValue"); ok {
		p.stringValue = &s
	}
	if n, ok := o.Get("numberValue"); ok {
		if f, ok := n.(float64); ok {
			p.numberValue = &f
		}
	}
	if b, ok := o.Get("boolValue"); ok {
		if bb, ok := b.(bool); ok {
			p.boolValue = &bb
		}
	}
	p.hasNullValue = o.Has("nullValue")
	p.willContinue = isTrue(o, "willContinue")
	return p
}

func jsonString(v any) string { return jsjson.MarshalString(v) }

func (a *jsonAccumulator) processPartialArgs(args []partialArg) string {
	delta := ""
	for _, arg := range args {
		rawPath := strings.TrimPrefix(arg.jsonPath, "$.")
		if rawPath == "" {
			continue
		}
		segments := parsePath(rawPath)
		existing, exists := getNestedValue(a.accumulated, segments)
		if arg.stringValue != nil && exists {
			escaped := jsonString(*arg.stringValue)
			escaped = escaped[1 : len(escaped)-1]
			prev, _ := existing.(string)
			setNestedValue(a.accumulated, segments, prev+*arg.stringValue)
			delta += escaped
			continue
		}
		var value any
		var valueJSON string
		switch {
		case arg.stringValue != nil:
			value, valueJSON = *arg.stringValue, jsonString(*arg.stringValue)
		case arg.numberValue != nil:
			value, valueJSON = *arg.numberValue, jsonString(*arg.numberValue)
		case arg.boolValue != nil:
			value, valueJSON = *arg.boolValue, jsonString(*arg.boolValue)
		case arg.hasNullValue:
			value, valueJSON = nil, "null"
		default:
			continue
		}
		setNestedValue(a.accumulated, segments, value)
		delta += a.emitNavigationTo(segments, arg, valueJSON)
	}
	a.jsonText += delta
	return delta
}

func (a *jsonAccumulator) finalize() (finalJSON, closingDelta string) {
	finalJSON = jsonString(a.accumulated)
	if len(a.jsonText) <= len(finalJSON) {
		closingDelta = finalJSON[len(a.jsonText):]
	}
	return finalJSON, closingDelta
}

func (a *jsonAccumulator) ensureRoot() string {
	if len(a.pathStack) == 0 {
		a.pathStack = append(a.pathStack, stackEntry{segment: ""})
		return "{"
	}
	return ""
}

func (a *jsonAccumulator) emitNavigationTo(target []segment, arg partialArg, valueJSON string) string {
	fragment := ""
	if a.stringOpen {
		fragment += `"`
		a.stringOpen = false
	}
	fragment += a.ensureRoot()
	container := target[:len(target)-1]
	leaf := target[len(target)-1]
	common := a.findCommonStackDepth(container)
	fragment += a.closeDownTo(common)
	fragment += a.openDownTo(container, leaf)
	fragment += a.emitLeaf(leaf, arg, valueJSON)
	return fragment
}

func (a *jsonAccumulator) findCommonStackDepth(container []segment) int {
	maxDepth := min(len(a.pathStack)-1, len(container))
	common := 0
	for i := 0; i < maxDepth; i++ {
		if a.pathStack[i+1].segment == container[i] {
			common++
		} else {
			break
		}
	}
	return common + 1
}

func (a *jsonAccumulator) closeDownTo(depth int) string {
	fragment := ""
	for len(a.pathStack) > depth {
		e := a.pathStack[len(a.pathStack)-1]
		a.pathStack = a.pathStack[:len(a.pathStack)-1]
		if e.isArray {
			fragment += "]"
		} else {
			fragment += "}"
		}
	}
	return fragment
}

func (a *jsonAccumulator) openDownTo(container []segment, leaf segment) string {
	fragment := ""
	for i := len(a.pathStack) - 1; i < len(container); i++ {
		seg := container[i]
		parent := &a.pathStack[len(a.pathStack)-1]
		if parent.childCount > 0 {
			fragment += ","
		}
		parent.childCount++
		if s, ok := seg.(string); ok {
			fragment += jsonString(s) + ":"
		}
		var child segment = leaf
		if i+1 < len(container) {
			child = container[i+1]
		}
		_, isArray := child.(int)
		if isArray {
			fragment += "["
		} else {
			fragment += "{"
		}
		a.pathStack = append(a.pathStack, stackEntry{segment: seg, isArray: isArray})
	}
	return fragment
}

func (a *jsonAccumulator) emitLeaf(leaf segment, arg partialArg, valueJSON string) string {
	fragment := ""
	c := &a.pathStack[len(a.pathStack)-1]
	if c.childCount > 0 {
		fragment += ","
	}
	c.childCount++
	if s, ok := leaf.(string); ok {
		fragment += jsonString(s) + ":"
	}
	if arg.stringValue != nil && arg.willContinue {
		fragment += valueJSON[:len(valueJSON)-1]
		a.stringOpen = true
	} else {
		fragment += valueJSON
	}
	return fragment
}

var bracketIndexRe = regexp.MustCompile(`\[(\d+)\]`)

func parsePath(raw string) []segment {
	var segs []segment
	for _, part := range strings.Split(raw, ".") {
		idx := strings.IndexByte(part, '[')
		if idx == -1 {
			segs = append(segs, part)
			continue
		}
		if idx > 0 {
			segs = append(segs, part[:idx])
		}
		for _, m := range bracketIndexRe.FindAllStringSubmatch(part, -1) {
			n, _ := strconv.Atoi(m[1])
			segs = append(segs, n)
		}
	}
	return segs
}

func segKey(s segment) string {
	if n, ok := s.(int); ok {
		return strconv.Itoa(n)
	}
	return s.(string)
}

func childOf(container any, s segment) (any, bool) {
	switch c := container.(type) {
	case *jsjson.Object:
		return c.Get(segKey(s))
	case *jsArray:
		if n, ok := s.(int); ok && n < len(c.items) {
			v := c.items[n]
			if jsjson.IsUndefined(v) {
				return nil, false
			}
			return v, true
		}
	}
	return nil, false
}

func setChild(container any, s segment, v any) {
	switch c := container.(type) {
	case *jsjson.Object:
		c.Set(segKey(s), v)
	case *jsArray:
		if n, ok := s.(int); ok {
			for len(c.items) <= n {
				c.items = append(c.items, jsjson.Undefined)
			}
			c.items[n] = v
		}
	}
}

func getNestedValue(root *jsjson.Object, segs []segment) (any, bool) {
	var cur any = root
	for _, s := range segs {
		switch cur.(type) {
		case *jsjson.Object, *jsArray:
		default:
			return nil, false
		}
		v, ok := childOf(cur, s)
		if !ok {
			return nil, false
		}
		cur = v
	}
	return cur, true
}

func setNestedValue(root *jsjson.Object, segs []segment, v any) {
	var cur any = root
	for i := 0; i < len(segs)-1; i++ {
		s := segs[i]
		existing, ok := childOf(cur, s)
		if !ok || existing == nil {
			var fresh any
			if _, isNum := segs[i+1].(int); isNum {
				fresh = &jsArray{}
			} else {
				fresh = jsjson.NewObject()
			}
			setChild(cur, s, fresh)
			existing = fresh
		}
		cur = existing
	}
	setChild(cur, segs[len(segs)-1], v)
}
