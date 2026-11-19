package hermes

// Port of (@ai-sdk-tool/parser 5.1.4, dist/src-CytHQk7d.js):
//   - hermes-argument-key-policy.ts
//   - hermes-argument-schema.ts
//   - tool-call-array-schema.ts, tool-call-property-deny.ts,
//     tool-call-schema-property-names.ts, tool-call-schema-variant.ts,
//     tool-call-object-property-schema.ts, tool-call-object-schema.ts,
//     tool-call-schema-sanitization.ts, tool-call-coercion.ts
//   - tool-input-streaming.ts (stringifyToolInputWithSchema)
//   - hermes-json-normalization.ts, the hermes-call-parsing.ts policy helpers
//   - the id generators of @ai-sdk/provider-utils
//
// patternProperties: the JS compiles schema-supplied regexes, which RE2
// cannot reproduce in general. Tool sets whose schemas declare
// patternProperties anywhere never reach this package (ToolsSupported
// refuses them and the turn stays in Node), so every pattern-property
// lookup here is the empty result the JS returns for a schema without them.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// ---- ids ----

// generateId is @ai-sdk/provider-utils generateId as the parser uses it:
// the first 13 hex digits of a dashless random UUID.
func generateId() string {
	b := make([]byte, 7)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)[:13]
}

const toolCallIDAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

// generateToolCallId is "call_" plus 24 alphanumerics (byte % 62).
func generateToolCallId() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	out := make([]byte, 0, 29)
	out = append(out, "call_"...)
	for _, c := range b {
		out = append(out, toolCallIDAlphabet[int(c)%len(toolCallIDAlphabet)])
	}
	return string(out)
}

// ---- patternProperties gate ----

// compileSafePatternPropertyRegexCached never compiles: see the file comment.
type jsPatternRegex interface{ Test(string) bool }

var errUnsupportedPattern = errors.New("hermes: patternProperties are not supported in Go")

func compileSafePatternPropertyRegexCached(string) (jsPatternRegex, error) {
	return nil, errUnsupportedPattern
}

// schemaDeclaresPatternProperties reports whether "patternProperties"
// appears as a key anywhere in the schema.
func schemaDeclaresPatternProperties(v any) bool {
	switch t := v.(type) {
	case *jsjson.Object:
		if t == nil {
			return false
		}
		for _, k := range t.Keys() {
			if k == "patternProperties" {
				return true
			}
			if schemaDeclaresPatternProperties(objGet(t, k)) {
				return true
			}
		}
	case []any:
		for _, x := range t {
			if schemaDeclaresPatternProperties(x) {
				return true
			}
		}
	}
	return false
}

// ---- small JS helpers ----

func isRecordValue(v any) bool {
	o, ok := v.(*jsjson.Object)
	return ok && o != nil
}

type schemaSeen map[*jsjson.Object]bool

func (s schemaSeen) copy() schemaSeen {
	out := make(schemaSeen, len(s)+1)
	for k := range s {
		out[k] = true
	}
	return out
}

type nameSet map[string]bool

func addNameSet(dst, src nameSet) {
	for k := range src {
		dst[k] = true
	}
}

// ---- tool-call-array-schema.ts ----

func collectArrayItemSchemasForVariants(variants any, index int, seen schemaSeen) []any {
	arr, ok := variants.([]any)
	if !ok {
		return nil
	}
	var out []any
	for _, variant := range arr {
		if s := getArrayItemSchema(variant, index, seen.copy()); !isUndef(s) {
			out = append(out, s)
		}
	}
	return out
}

func getArrayItemSchema(schema any, index int, seen schemaSeen) any {
	u, ok := asPlain(unwrapJsonSchema(schema))
	if !ok || seen[u] {
		return jsjson.Undefined
	}
	seen[u] = true
	var schemas []any
	direct := func() {
		if prefix, ok := objGet(u, "prefixItems").([]any); ok && index < len(prefix) {
			schemas = append(schemas, prefix[index])
			return
		}
		items := objGet(u, "items")
		if arr, ok := items.([]any); ok {
			if index < len(arr) {
				schemas = append(schemas, arr[index])
			} else if ai := objGet(u, "additionalItems"); !isUndef(ai) {
				schemas = append(schemas, ai)
			}
			return
		}
		if !isUndef(items) {
			schemas = append(schemas, items)
		}
	}
	direct()
	schemas = append(schemas, collectArrayItemSchemasForVariants(objGet(u, "allOf"), index, seen)...)
	if a := collectArrayItemSchemasForVariants(objGet(u, "anyOf"), index, seen); len(a) > 0 {
		schemas = append(schemas, jsjson.Obj("anyOf", a))
	}
	if o := collectArrayItemSchemasForVariants(objGet(u, "oneOf"), index, seen); len(o) > 0 {
		schemas = append(schemas, jsjson.Obj("oneOf", o))
	}
	switch len(schemas) {
	case 0:
		return jsjson.Undefined
	case 1:
		return schemas[0]
	}
	return jsjson.Obj("allOf", schemas)
}

// ---- tool-call-property-deny.ts ----

func collectFalsePropertyNames(schema *jsjson.Object) nameSet {
	names := nameSet{}
	if props, ok := asPlain(objGet(schema, "properties")); ok {
		for _, k := range props.Keys() {
			if isFalse(objGet(props, k)) {
				names[k] = true
			}
		}
	}
	return names
}

func collectDeniedPropertyNames(schema any, seen schemaSeen) nameSet {
	u, ok := asPlain(unwrapJsonSchema(schema))
	if !ok || seen[u] {
		return nameSet{}
	}
	seen[u] = true
	return collectAllOfDeniedPropertyNames(u, seen)
}

func collectAllOfDeniedPropertyNames(schema *jsjson.Object, seen schemaSeen) nameSet {
	names := collectFalsePropertyNames(schema)
	allOf, ok := objGet(schema, "allOf").([]any)
	if !ok {
		return names
	}
	for _, variant := range allOf {
		addNameSet(names, collectDeniedPropertyNames(variant, seen.copy()))
	}
	return names
}

// ---- tool-call-schema-property-names.ts ----

func collectSchemaSelectionPropertyNames(schema any) nameSet {
	names := nameSet{}
	u, ok := asPlain(unwrapJsonSchema(schema))
	if !ok {
		return names
	}
	if props, ok := asPlain(objGet(u, "properties")); ok {
		for _, k := range props.Keys() {
			if !isFalse(objGet(props, k)) {
				names[k] = true
			}
		}
	}
	if req, ok := objGet(u, "required").([]any); ok {
		falseNames := collectFalsePropertyNames(u)
		for _, k := range req {
			if s, ok := k.(string); ok && !falseNames[s] {
				names[s] = true
			}
		}
	}
	if allOf, ok := objGet(u, "allOf").([]any); ok {
		for _, variant := range allOf {
			addNameSet(names, collectSchemaSelectionPropertyNames(variant))
		}
	}
	return names
}

// ---- tool-call-schema-variant.ts ----

func jsonTypeMatches(schemaType string, value any) bool {
	switch schemaType {
	case "object":
		return isRecordValue(value)
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "number":
		f, ok := value.(float64)
		return ok && isFinite(f)
	case "integer":
		f, ok := value.(float64)
		return ok && isFinite(f) && f == math.Trunc(f)
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "null":
		return value == nil
	}
	return true
}

func schemaTypeMatches(schemaType, value any) bool {
	if s, ok := schemaType.(string); ok {
		return jsonTypeMatches(s, value)
	}
	arr, ok := schemaType.([]any)
	if !ok {
		return true
	}
	for _, e := range arr {
		if s, ok := e.(string); ok && jsonTypeMatches(s, value) {
			return true
		}
	}
	return false
}

func schemaAcceptsValue(schema, value any, seen schemaSeen) bool {
	unwrapped := unwrapJsonSchema(schema)
	if isFalse(unwrapped) {
		return false
	}
	u, ok := asPlain(unwrapped)
	if isTrue(unwrapped) || !ok {
		return true
	}
	if seen[u] {
		return true
	}
	seen[u] = true
	if !schemaTypeMatches(objGet(u, "type"), value) {
		return false
	}
	if u.Has("const") && !polLiteralJSONEqual(objGet(u, "const"), value) {
		return false
	}
	if enum, ok := objGet(u, "enum").([]any); ok {
		found := false
		for _, e := range enum {
			if polLiteralJSONEqual(e, value) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if req, ok := objGet(u, "required").([]any); ok {
		rec, isRec := asPlain(value)
		if !isRec {
			return false
		}
		for _, k := range req {
			if s, ok := k.(string); ok && !rec.Has(s) {
				return false
			}
		}
	}
	if rec, isRec := asPlain(value); isRec {
		if props, ok := asPlain(objGet(u, "properties")); ok {
			for _, k := range props.Keys() {
				if !rec.Has(k) {
					continue
				}
				ps := objGet(props, k)
				if isFalse(ps) {
					return false
				}
				if !schemaAcceptsValue(ps, objGet(rec, k), seen.copy()) {
					return false
				}
			}
		}
	}
	if allOf, ok := objGet(u, "allOf").([]any); ok {
		for _, v := range allOf {
			if !schemaAcceptsValue(v, value, seen.copy()) {
				return false
			}
		}
	}
	if anyOf, ok := objGet(u, "anyOf").([]any); ok {
		found := false
		for _, v := range anyOf {
			if schemaAcceptsValue(v, value, seen.copy()) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if oneOf, ok := objGet(u, "oneOf").([]any); ok {
		matches := 0
		for _, v := range oneOf {
			if schemaAcceptsValue(v, value, seen.copy()) {
				matches++
			}
		}
		if matches != 1 {
			return false
		}
	}
	return true
}

func schemaSelectionScore(schema, value any) int {
	rec, ok := asPlain(value)
	if !ok {
		return 0
	}
	names := collectSchemaSelectionPropertyNames(schema)
	score := 0
	for name := range names {
		if rec.Has(name) {
			score += 2
		}
	}
	if u, ok := asPlain(unwrapJsonSchema(schema)); ok && isFalse(objGet(u, "additionalProperties")) {
		for _, k := range rec.Keys() {
			if !names[k] {
				score--
			}
		}
	}
	return score
}

func selectSchemaVariant(variants, value any, seen schemaSeen) any {
	arr, ok := variants.([]any)
	if !ok {
		return jsjson.Undefined
	}
	var best any = jsjson.Undefined
	bestScore := 0
	for _, variant := range arr {
		if !schemaAcceptsValue(variant, value, seen.copy()) {
			continue
		}
		score := schemaSelectionScore(variant, value)
		if isUndef(best) || score > bestScore {
			best = variant
			bestScore = score
		}
	}
	if !isUndef(best) {
		return best
	}
	for _, variant := range arr {
		if score := schemaSelectionScore(variant, value); score > bestScore {
			best = variant
			bestScore = score
		}
	}
	return best
}

// ---- tool-call-object-property-schema.ts ----

func getDeclaredPropertySchema(schema any, key string, value any, seen schemaSeen) any {
	u, ok := asPlain(unwrapJsonSchema(schema))
	if !ok || seen[u] {
		return jsjson.Undefined
	}
	seen[u] = true
	var propertySchemas []any
	if allOf, ok := objGet(u, "allOf").([]any); ok {
		for _, variant := range allOf {
			if ps := getDeclaredPropertySchema(variant, key, value, seen.copy()); !isUndef(ps) {
				propertySchemas = append(propertySchemas, ps)
			}
		}
	}
	for _, comb := range []string{"anyOf", "oneOf"} {
		if ps := getDeclaredPropertySchema(selectSchemaVariant(objGet(u, comb), value, seen), key, value, seen.copy()); !isUndef(ps) {
			propertySchemas = append(propertySchemas, ps)
		}
	}
	if props, ok := asPlain(objGet(u, "properties")); ok && props.Has(key) {
		propertySchemas = append([]any{objGet(props, key)}, propertySchemas...)
	}
	for _, ps := range propertySchemas {
		if isFalse(ps) {
			return false
		}
	}
	if len(propertySchemas) == 0 {
		if ap := objGet(u, "additionalProperties"); isRecordValue(ap) {
			return ap
		}
		return jsjson.Undefined
	}
	if len(propertySchemas) == 1 {
		return propertySchemas[0]
	}
	return jsjson.Obj("allOf", propertySchemas)
}

// ---- tool-call-object-schema.ts ----

func collectDirectDeclaredPropertyNames(schema *jsjson.Object) nameSet {
	names := nameSet{}
	falseNames := collectFalsePropertyNames(schema)
	if props, ok := asPlain(objGet(schema, "properties")); ok {
		for _, k := range props.Keys() {
			if !isFalse(objGet(props, k)) && !isPrototypeSensitiveArgumentKey(k) {
				names[k] = true
			}
		}
	}
	if req, ok := objGet(schema, "required").([]any); ok {
		for _, k := range req {
			s, isStr := k.(string)
			if isStr && !falseNames[s] && !isPrototypeSensitiveArgumentKey(s) {
				names[s] = true
			}
		}
	}
	return names
}

func hasStrictAdditionalProperties(schema any) bool {
	u, ok := asPlain(unwrapJsonSchema(schema))
	return ok && isFalse(objGet(u, "additionalProperties"))
}

func collectAllOfDeclaredPropertyNames(schema *jsjson.Object, value any, seen schemaSeen) nameSet {
	allOf, ok := objGet(schema, "allOf").([]any)
	if !ok {
		return nil
	}
	names := nameSet{}
	found := false
	for _, variant := range allOf {
		if nested := collectDeclaredToolInputPropertyNames(variant, value, seen.copy()); nested != nil {
			addNameSet(names, nested)
			found = true
		}
	}
	if !found {
		return nil
	}
	return names
}

func collectStrictAllOfDeniedPropertyNames(schema *jsjson.Object, value any, seen schemaSeen) nameSet {
	names := nameSet{}
	allOf, ok := objGet(schema, "allOf").([]any)
	rec, isRec := asPlain(value)
	if !ok || !isRec {
		return names
	}
	for _, variant := range allOf {
		u, ok := asPlain(unwrapJsonSchema(variant))
		if !ok || seen[u] {
			continue
		}
		nextSeen := seen.copy()
		nextSeen[u] = true
		if hasStrictAdditionalProperties(u) {
			allowed := collectDeclaredToolInputPropertyNames(variant, value, seen.copy())
			for _, k := range rec.Keys() {
				if !allowed[k] {
					names[k] = true
				}
			}
		}
		addNameSet(names, collectStrictAllOfDeniedPropertyNames(u, value, nextSeen))
	}
	return names
}

func collectSelectedVariantDeclaredPropertyNames(schema *jsjson.Object, value any, seen schemaSeen) nameSet {
	names := nameSet{}
	found := false
	for _, comb := range []string{"anyOf", "oneOf"} {
		if nested := collectDeclaredToolInputPropertyNames(selectSchemaVariant(objGet(schema, comb), value, seen), value, seen.copy()); nested != nil {
			found = true
			addNameSet(names, nested)
		}
	}
	if !found {
		return nil
	}
	return names
}

// collectDeclaredToolInputPropertyNames returns nil for JS null.
func collectDeclaredToolInputPropertyNames(schema, value any, seen schemaSeen) nameSet {
	u, ok := asPlain(unwrapJsonSchema(schema))
	if !ok || seen[u] {
		return nil
	}
	seen[u] = true
	names := collectDirectDeclaredPropertyNames(u)
	_, hasDirectProperties := asPlain(objGet(u, "properties"))
	hasAdditionalPolicy := u.Has("additionalProperties")
	allOfNames := collectAllOfDeclaredPropertyNames(u, value, seen)
	selectedNames := collectSelectedVariantDeclaredPropertyNames(u, value, seen)
	if allOfNames != nil {
		addNameSet(names, allOfNames)
	}
	if selectedNames != nil {
		addNameSet(names, selectedNames)
	}
	ap := objGet(u, "additionalProperties")
	if rec, isRec := asPlain(value); isRec && (isTrue(ap) || isRecordValue(ap)) {
		for _, k := range rec.Keys() {
			if !isPrototypeSensitiveArgumentKey(k) {
				names[k] = true
			}
		}
	}
	for k := range collectAllOfDeniedPropertyNames(u, seen.copy()) {
		delete(names, k)
	}
	for k := range collectStrictAllOfDeniedPropertyNames(u, value, seen.copy()) {
		delete(names, k)
	}
	if len(names) == 0 && !hasDirectProperties && !hasAdditionalPolicy && allOfNames == nil && selectedNames == nil {
		return nil
	}
	return names
}

// ---- tool-call-schema-sanitization.ts ----

func sanitizeToolCallValueBySchema(value, schema any) any {
	if arr, ok := value.([]any); ok {
		out := make([]any, 0, len(arr))
		for i, item := range arr {
			itemSchema := getArrayItemSchema(schema, i, schemaSeen{})
			if isFalse(itemSchema) {
				continue
			}
			if isUndef(itemSchema) {
				out = append(out, item)
				continue
			}
			out = append(out, sanitizeToolCallValueBySchema(item, itemSchema))
		}
		return out
	}
	names := collectDeclaredToolInputPropertyNames(schema, value, schemaSeen{})
	rec, isRec := asPlain(value)
	if names == nil || !isRec {
		return value
	}
	sanitized := jsjson.NewObject()
	for _, k := range rec.Keys() {
		if !names[k] {
			continue
		}
		ps := getDeclaredPropertySchema(schema, k, value, schemaSeen{})
		if isFalse(ps) {
			continue
		}
		sanitized.Set(k, sanitizeToolCallValueBySchema(objGet(rec, k), ps))
	}
	return sanitized
}

func sanitizeToolCallArgsBySchema(args, schema any) any {
	return sanitizeToolCallValueBySchema(args, schema)
}

// ---- tool-call-coercion.ts ----

func schemaAllowsNull(schema any, seen schemaSeen) bool {
	unwrapped := unwrapJsonSchema(schema)
	if isTrue(unwrapped) {
		return true
	}
	u, ok := asPlain(unwrapped)
	if !ok || seen[u] {
		return false
	}
	seen[u] = true
	t := objGet(u, "type")
	if s, ok := t.(string); ok && s == "null" {
		return true
	}
	if arr, ok := t.([]any); ok && includesStr(arr, "null") {
		return true
	}
	if allOf, ok := objGet(u, "allOf").([]any); ok && len(allOf) > 0 {
		all := true
		for _, item := range allOf {
			if !schemaAllowsNull(item, seen.copy()) {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	if anyOf, ok := objGet(u, "anyOf").([]any); ok {
		for _, item := range anyOf {
			if schemaAllowsNull(item, seen.copy()) {
				return true
			}
		}
	}
	if oneOf, ok := objGet(u, "oneOf").([]any); ok {
		for _, item := range oneOf {
			if schemaAllowsNull(item, seen.copy()) {
				return true
			}
		}
	}
	return false
}

// coerceToolCallInput: ok=false is JS undefined.
func coerceToolCallInput(toolName string, input any, tools []Tool) (string, bool) {
	var args any
	switch t := input.(type) {
	case string:
		v, err := jsjson.DecodeString(t)
		if err != nil {
			return "", false
		}
		args = v
	case nil:
		args = nil
	case *jsjson.Object:
		if t == nil {
			args = nil
		} else {
			args = t
		}
	case []any:
		args = t
	default:
		return "", false
	}
	schema := toolInputSchema(tools, toolName)
	if args == nil {
		if schemaAllowsNull(schema, schemaSeen{}) {
			return "null", true
		}
		return "", false
	}
	if toolCallInputHasPrototypeSensitiveKey(args) {
		return "", false
	}
	coerced := coerceBySchema(args, schema)
	if coerced == nil {
		if schemaAllowsNull(schema, schemaSeen{}) {
			return "null", true
		}
		return "", false
	}
	if isUndef(coerced) {
		coerced = jsjson.NewObject()
	}
	sanitized := sanitizeToolCallArgsBySchema(coerced, schema)
	if toolCallInputHasPrototypeSensitiveKey(sanitized) {
		return "", false
	}
	return polJsStringify(sanitized)
}

// coerceToolCallInputString is coerceToolCallPart's view: the part input
// is always the JSON text of a tool-call stream part.
func coerceToolCallPartInput(toolName, input string, tools []Tool) string {
	if toolCallInputHasPrototypeSensitiveKey(input) {
		return "{}"
	}
	if coerced, ok := coerceToolCallInput(toolName, input, tools); ok {
		return coerced
	}
	return input
}

// ---- tool-input-streaming.ts ----

var errPrototypeSensitiveToolCallInput = errors.New("Tool call arguments contain prototype-sensitive keys")

func stringifyToolInputWithSchema(toolName string, args any, tools []Tool, fallback func(any) string) (string, error) {
	if toolCallInputHasPrototypeSensitiveKey(args) {
		return "", errPrototypeSensitiveToolCallInput
	}
	if coerced, ok := coerceToolCallInput(toolName, args, tools); ok {
		return coerced, nil
	}
	if fallback != nil {
		return fallback(args), nil
	}
	return canonicalizeToolInput(args), nil
}

// ---- hermes-json-normalization.ts ----

func canonicalizeToolInput(args any) string {
	if args == nil || isUndef(args) {
		return "{}"
	}
	return jsStringify(args)
}

func stringifyParsedToolInputText(args any) string {
	if args == nil {
		return "null"
	}
	return canonicalizeToolInput(args)
}

func stringifyParsedToolInput(args any) (string, error) {
	return stringifyParsedToolInputText(args), nil
}

func stringifyResolvedToolInput(toolName string, args any, tools []Tool) (string, error) {
	return stringifyToolInputWithSchema(toolName, args, tools, stringifyParsedToolInputText)
}

func isParsedToolCallRecord(value any) bool {
	var has bool
	var name any
	switch t := value.(type) {
	case *jsjson.Object:
		if t == nil {
			return false
		}
		name, has = t.Get("name")
	case []any:
		// Arrays have no own "name".
		return false
	default:
		return false
	}
	_, isStr := name.(string)
	return has && isStr
}

func hasControlCharInString(json string) bool {
	return normalizeJsonStringCtrlScan(json, nil)
}

// normalizeJsonStringCtrlScan walks json like the JS loops; with out == nil
// it only reports whether a control character sits inside a string.
func normalizeJsonStringCtrlScan(json string, out *strings.Builder) bool {
	var quote byte
	esc := false
	chunkStart := 0
	found := false
	escapeFor := func(c byte) string {
		switch c {
		case '\n':
			return `\n`
		case '\r':
			return `\r`
		case '\t':
			return `\t`
		}
		h := strconv.FormatInt(int64(c), 16)
		return `\u` + strings.Repeat("0", 4-len(h)) + h
	}
	for i := 0; i < len(json); i++ {
		c := json[i]
		if esc {
			esc = false
			if c <= 31 {
				if out == nil {
					return true
				}
				found = true
				if chunkStart < i-1 {
					out.WriteString(json[chunkStart : i-1])
				}
				out.WriteString(escapeFor(c))
				chunkStart = i + 1
			}
			continue
		}
		if quote != 0 && c == '\\' {
			esc = true
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
				continue
			}
			if c <= 31 {
				if out == nil {
					return true
				}
				found = true
				if chunkStart < i {
					out.WriteString(json[chunkStart:i])
				}
				out.WriteString(escapeFor(c))
				chunkStart = i + 1
			}
			continue
		}
		if c == '/' && byteAtIs(json, i+1, '/') {
			i += 2
			for i < len(json) && json[i] != '\n' && json[i] != '\r' {
				i++
			}
			continue
		}
		if c == '/' && byteAtIs(json, i+1, '*') {
			i += 2
			for i+1 < len(json) && !(json[i] == '*' && json[i+1] == '/') {
				i++
			}
			i++
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
		}
	}
	if out != nil && chunkStart < len(json) {
		out.WriteString(json[chunkStart:])
	}
	return found
}

func normalizeJsonStringCtrl(json string) string {
	if !hasControlCharInString(json) {
		return json
	}
	var b strings.Builder
	normalizeJsonStringCtrlScan(json, &b)
	return b.String()
}

func isValidJsonEscape(next string, quote byte) bool {
	if next == "" {
		return true
	}
	if len(next) == 1 && next[0] == quote {
		return true
	}
	switch next {
	case "\\", "/", "b", "f", "n", "r", "t", "u":
		return true
	}
	return false
}

func normalizeInvalidJsonEscapes(json string) string {
	var quote byte
	var parts []string
	chunkStart := 0
	for i := 0; i < len(json); i++ {
		ch := json[i]
		if quote == 0 {
			if ch == '"' || ch == '\'' {
				quote = ch
			}
			continue
		}
		if ch == quote {
			quote = 0
			continue
		}
		if ch != '\\' {
			continue
		}
		if !isValidJsonEscape(charAt(json, i+1), quote) {
			parts = append(parts, json[chunkStart:i])
			chunkStart = i + 1
		}
		// JS steps over one UTF-16 unit; a multi-byte next char is never a
		// quote or backslash, so stepping one byte lands on its continuation
		// bytes, which match nothing either.
		i++
	}
	if parts == nil {
		return json
	}
	parts = append(parts, json[chunkStart:])
	return strings.Join(parts, "")
}

// ---- hermes-argument-key-policy.ts ----

type argumentKeyPolicyError struct{ msg string }

func (e *argumentKeyPolicyError) Error() string { return e.msg }

func newArgumentKeyPolicyError(msg string) error { return &argumentKeyPolicyError{msg} }

func isArgumentKeyPolicyError(err error) bool {
	var e *argumentKeyPolicyError
	return errors.As(err, &e)
}

type argumentKeyPolicy struct {
	knownKeys                nameSet
	rejectAll                bool
	rejectNonRecordArguments bool
	schema                   any
}

func collectArgumentKnownKeys(schema any, seen schemaSeen) nameSet {
	keys := nameSet{}
	u, ok := asPlain(unwrapJsonSchema(schema))
	if !ok || seen[u] {
		return keys
	}
	seen[u] = true
	if props, ok := asPlain(objGet(u, "properties")); ok {
		for _, k := range props.Keys() {
			if !isFalse(objGet(props, k)) {
				keys[k] = true
			}
		}
	}
	if req, ok := objGet(u, "required").([]any); ok {
		for _, k := range req {
			if s, ok := k.(string); ok && s != "" {
				keys[s] = true
			}
		}
	}
	for _, comb := range []string{"allOf", "anyOf", "oneOf"} {
		if variants, ok := objGet(u, comb).([]any); ok {
			for _, v := range variants {
				addNameSet(keys, collectArgumentKnownKeys(v, seen.copy()))
			}
		}
	}
	return keys
}

func schemaRejectsNonRecordArguments(schema any, seen schemaSeen) bool {
	unwrapped := unwrapJsonSchema(schema)
	if isFalse(unwrapped) {
		return true
	}
	u, ok := asPlain(unwrapped)
	if !ok || seen[u] {
		return false
	}
	seen[u] = true
	if isObjectSchema(u) {
		return true
	}
	if allOf, ok := objGet(u, "allOf").([]any); ok {
		for _, s := range allOf {
			if schemaRejectsNonRecordArguments(s, seen.copy()) {
				return true
			}
		}
	}
	every := func(key string) bool {
		arr, ok := objGet(u, key).([]any)
		if !ok || len(arr) == 0 {
			return false
		}
		for _, s := range arr {
			if !schemaRejectsNonRecordArguments(s, seen.copy()) {
				return false
			}
		}
		return true
	}
	return every("anyOf") || every("oneOf")
}

// extractArgumentKeyPolicy returns nil for JS undefined.
func extractArgumentKeyPolicy(tools []Tool, toolName string) *argumentKeyPolicy {
	schema := unwrapJsonSchema(toolInputSchema(tools, toolName))
	if isFalse(schema) {
		return &argumentKeyPolicy{knownKeys: nameSet{}, rejectAll: true, rejectNonRecordArguments: true, schema: schema}
	}
	if !isRecordValue(schema) {
		return nil
	}
	return &argumentKeyPolicy{
		knownKeys:                collectArgumentKnownKeys(schema, schemaSeen{}),
		rejectNonRecordArguments: schemaRejectsNonRecordArguments(schema, schemaSeen{}),
		schema:                   schema,
	}
}

// applyArgumentKeyPolicy returns nil for JS null (its non-null results are
// always records).
func applyArgumentKeyPolicy(args any, kp *argumentKeyPolicy) *jsjson.Object {
	if kp != nil && kp.rejectAll {
		return nil
	}
	if toolCallInputHasPrototypeSensitiveKey(args) {
		return nil
	}
	if kp != nil && topLevelOneOfHasConflictingDeclaredKeys(args, kp.schema) {
		return nil
	}
	coerced := args
	if kp != nil {
		coerced = coerceBySchema(args, kp.schema)
	}
	if !isRecordValue(coerced) || toolCallInputHasPrototypeSensitiveKey(coerced) {
		return nil
	}
	policyArgs := coerced
	if kp != nil {
		if s := sanitizeToolCallArgsBySchema(coerced, kp.schema); isRecordValue(s) {
			policyArgs = s
		}
	}
	rec, ok := asPlain(policyArgs)
	if !ok || toolCallInputHasPrototypeSensitiveKey(rec) {
		return nil
	}
	if kp != nil && shouldValidateArgumentSchemaKeyShape(kp) && !argumentValueMatchesSchemaKeyShape(rec, kp.schema, true, 0) {
		return nil
	}
	return rec
}

// applyArgumentKeyPolicyChecked is applyArgumentKeyPolicy for the repair
// path: nil result is JS null.
func applyArgumentKeyPolicyChecked(args any, kp *argumentKeyPolicy) (any, error) {
	if out := applyArgumentKeyPolicy(args, kp); out != nil {
		return out, nil
	}
	return nil, nil
}

func topLevelOneOfHasConflictingDeclaredKeys(args, schema any) bool {
	u, ok := asPlain(unwrapJsonSchema(schema))
	if !ok {
		return false
	}
	oneOf, ok := objGet(u, "oneOf").([]any)
	if !ok {
		return false
	}
	matches := 0
	for _, variant := range oneOf {
		if variantHasLiteralDiscriminatorMatch(variant, args) {
			matches++
		}
	}
	if matches == 1 {
		return false
	}
	branchNames := make([]nameSet, len(oneOf))
	counts := map[string]int{}
	for i, variant := range oneOf {
		branchNames[i] = collectSchemaSelectionPropertyNames(variant)
		for name := range branchNames[i] {
			counts[name]++
		}
	}
	matched := 0
	for _, names := range branchNames {
		for name := range names {
			if counts[name] == 1 && hasOwn(args, name) {
				matched++
				break
			}
		}
	}
	return matched > 1
}

func variantHasLiteralDiscriminatorMatch(variant, args any) bool {
	u, ok := asPlain(unwrapJsonSchema(variant))
	if !ok {
		return false
	}
	props, ok := asPlain(objGet(u, "properties"))
	if !ok {
		return false
	}
	sawMatch := false
	for _, k := range props.Keys() {
		if !hasOwn(args, k) {
			continue
		}
		switch propertySchemaLiteralMatch(objGet(props, k), getProp(args, k)) {
		case 0:
			return false
		case 1:
			sawMatch = true
		}
	}
	return sawMatch
}

// propertySchemaLiteralMatch: 1 true, 0 false, -1 undefined.
func propertySchemaLiteralMatch(schema, value any) int {
	u, ok := asPlain(unwrapJsonSchema(schema))
	if !ok {
		return -1
	}
	if u.Has("const") {
		if polLiteralJSONEqual(objGet(u, "const"), value) {
			return 1
		}
		return 0
	}
	if enum, ok := objGet(u, "enum").([]any); ok {
		for _, e := range enum {
			if polLiteralJSONEqual(e, value) {
				return 1
			}
		}
		return 0
	}
	return -1
}

func shouldValidateArgumentSchemaKeyShape(kp *argumentKeyPolicy) bool {
	if len(kp.knownKeys) > 0 {
		return true
	}
	u, ok := asPlain(unwrapJsonSchema(kp.schema))
	if !ok {
		return true
	}
	if isRecordValue(objGet(u, "patternProperties")) {
		return true
	}
	_, a := objGet(u, "allOf").([]any)
	_, b := objGet(u, "anyOf").([]any)
	_, c := objGet(u, "oneOf").([]any)
	return a || b || c
}

func containsPrototypeSensitiveArgumentKey(value any) bool {
	switch t := value.(type) {
	case []any:
		for _, x := range t {
			if containsPrototypeSensitiveArgumentKey(x) {
				return true
			}
		}
	case *jsjson.Object:
		if t == nil {
			return false
		}
		for _, k := range t.Keys() {
			if isPrototypeSensitiveArgumentKey(k) || containsPrototypeSensitiveArgumentKey(objGet(t, k)) {
				return true
			}
		}
	}
	return false
}

// ---- hermes-argument-schema.ts ----

const maxArgumentShapeDepth = 256

func isObjectSchema(s *jsjson.Object) bool {
	if getSchemaType(s) == "object" || isRecordValue(objGet(s, "properties")) || isRecordValue(objGet(s, "patternProperties")) {
		return true
	}
	if _, ok := objGet(s, "required").([]any); ok {
		return true
	}
	return s.Has("additionalProperties")
}

func isArraySchema(s *jsjson.Object) bool {
	if getSchemaType(s) == "array" {
		return true
	}
	if _, ok := objGet(s, "prefixItems").([]any); ok {
		return true
	}
	_, ok := objGet(s, "items").([]any)
	return ok
}

func explicitSchemaTypes(s *jsjson.Object) []string {
	t := objGet(s, "type")
	if str, ok := t.(string); ok {
		return []string{str}
	}
	arr, ok := t.([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, x := range arr {
		if str, ok := x.(string); ok {
			out = append(out, str)
		}
	}
	return out
}

func valueMatchesSchemaType(value any, schemaType string) bool {
	switch schemaType {
	case "array", "boolean", "integer", "null", "number", "object", "string":
		return jsonTypeMatches(schemaType, value)
	}
	return true
}

// jsonValuesEqual is the JS jsonValuesEqual (Object.is at the leaves).
func jsonValuesEqual(left, right any) bool {
	switch l := left.(type) {
	case float64:
		r, ok := right.(float64)
		if !ok {
			return false
		}
		if math.IsNaN(l) && math.IsNaN(r) {
			return true
		}
		return l == r && math.Signbit(l) == math.Signbit(r)
	case []any:
		r, ok := right.([]any)
		if !ok || len(l) != len(r) {
			return false
		}
		for i := range l {
			if !jsonValuesEqual(l[i], r[i]) {
				return false
			}
		}
		return true
	case *jsjson.Object:
		r, ok := right.(*jsjson.Object)
		if !ok || l == nil || r == nil {
			return l == nil && r == nil && ok
		}
		if l == r {
			return true
		}
		lk := l.Keys()
		if len(lk) != r.Len() {
			return false
		}
		for _, k := range lk {
			if !r.Has(k) || !jsonValuesEqual(objGet(l, k), objGet(r, k)) {
				return false
			}
		}
		return true
	case string:
		r, ok := right.(string)
		return ok && l == r
	case bool:
		r, ok := right.(bool)
		return ok && l == r
	case nil:
		return right == nil
	}
	if _, ok := right.([]any); ok {
		return false
	}
	return isUndef(left) && isUndef(right)
}

func valueMatchesSchemaKind(value any, s *jsjson.Object) bool {
	if s.Has("const") && !jsonValuesEqual(value, objGet(s, "const")) {
		return false
	}
	if enum, ok := objGet(s, "enum").([]any); ok {
		found := false
		for _, e := range enum {
			if jsonValuesEqual(value, e) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if types := explicitSchemaTypes(s); len(types) > 0 {
		for _, t := range types {
			if valueMatchesSchemaType(value, t) {
				return true
			}
		}
		return false
	}
	if value == nil {
		return true
	}
	if isObjectSchema(s) {
		return isRecordValue(value)
	}
	if isArraySchema(s) {
		_, ok := value.([]any)
		return ok
	}
	return true
}

func objectMatchesSchemaKeyShape(value *jsjson.Object, s *jsjson.Object, enforce bool, depth int) bool {
	if req, ok := objGet(s, "required").([]any); ok {
		for _, k := range req {
			if str, ok := k.(string); ok && str != "" && !value.Has(str) {
				return false
			}
		}
	}
	props, _ := asPlain(objGet(s, "properties"))
	for _, k := range value.Keys() {
		nested := objGet(value, k)
		var ps any = jsjson.Undefined
		if props != nil && props.Has(k) {
			ps = objGet(props, k)
		}
		if isFalse(ps) {
			return false
		}
		if !isUndef(ps) {
			if !argumentValueMatchesSchemaKeyShape(nested, ps, enforce, depth+1) {
				return false
			}
			continue
		}
		additional := objGet(s, "additionalProperties")
		if isFalse(additional) {
			return false
		}
		if isRecordValue(additional) && !argumentValueMatchesSchemaKeyShape(nested, additional, enforce, depth+1) {
			return false
		}
	}
	return true
}

func arrayMatchesSchemaKeyShape(value []any, s *jsjson.Object, enforce bool, depth int) bool {
	tuple, isTuple := objGet(s, "prefixItems").([]any)
	_, itemsIsArray := objGet(s, "items").([]any)
	if !isTuple && itemsIsArray {
		tuple, isTuple = objGet(s, "items").([]any)
	}
	for i, item := range value {
		var itemSchema any
		if isTuple {
			if i < len(tuple) && tuple[i] != nil && !isUndef(tuple[i]) {
				itemSchema = tuple[i]
			} else if itemsIsArray {
				itemSchema = objGet(s, "additionalItems")
			} else {
				itemSchema = objGet(s, "items")
			}
			if isFalse(itemSchema) {
				return false
			}
		} else {
			itemSchema = objGet(s, "items")
		}
		if !argumentValueMatchesSchemaKeyShape(item, itemSchema, enforce, depth+1) {
			return false
		}
	}
	return true
}

func schemaCombinatorsMatch(value any, s *jsjson.Object, depth int) bool {
	branchMatches := func(sub any) bool {
		if u, ok := asPlain(unwrapJsonSchema(sub)); ok && !valueMatchesSchemaKind(value, u) {
			return false
		}
		return argumentValueMatchesSchemaKeyShape(value, sub, true, depth+1)
	}
	if allOf, ok := objGet(s, "allOf").([]any); ok {
		for _, sub := range allOf {
			if !branchMatches(sub) {
				return false
			}
		}
	}
	if anyOf, ok := objGet(s, "anyOf").([]any); ok {
		found := false
		for _, sub := range anyOf {
			if branchMatches(sub) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if oneOf, ok := objGet(s, "oneOf").([]any); ok {
		n := 0
		for _, sub := range oneOf {
			if branchMatches(sub) {
				n++
			}
		}
		if n != 1 {
			return false
		}
	}
	return true
}

// argumentValueMatchesSchemaKeyShape: the JS `seen` set only short-circuits
// a value object revisited through a shared reference, which parsed JSON
// never has, so it is not carried.
func argumentValueMatchesSchemaKeyShape(value, schema any, enforce bool, depth int) bool {
	if depth > maxArgumentShapeDepth {
		return false
	}
	unwrapped := unwrapJsonSchema(schema)
	if isFalse(unwrapped) {
		return false
	}
	u, ok := asPlain(unwrapped)
	if !ok {
		return true
	}
	if enforce && !valueMatchesSchemaKind(value, u) {
		return false
	}
	if !schemaCombinatorsMatch(value, u, depth) {
		return false
	}
	if value == nil {
		for _, t := range explicitSchemaTypes(u) {
			if t == "null" {
				return true
			}
		}
	}
	rec, isRec := asPlain(value)
	arr, isArr := value.([]any)
	if isObjectSchema(u) && !isRec {
		return false
	}
	if isArraySchema(u) && !isArr {
		return false
	}
	if isArr {
		return arrayMatchesSchemaKeyShape(arr, u, enforce, depth)
	}
	if isRec && isObjectSchema(u) {
		return objectMatchesSchemaKeyShape(rec, u, enforce, depth)
	}
	return true
}

// ---- hermes-call-parsing.ts ----

func topLevelNullArgumentMatchesToolSchema(toolName string, tools []Tool) bool {
	tool, ok := findTool(tools, toolName)
	if !ok || isUndef(tool.InputSchema) {
		return false
	}
	return argumentValueMatchesSchemaKeyShape(nil, tool.InputSchema, true, 0)
}

func tryParseDoubleEncodedArguments(args string) *jsjson.Object {
	if !strings.HasPrefix(jsTrimStart(args), "{") || hasPrototypeSensitiveKeyInJsonLikeObject(args) {
		return nil
	}
	parsed, err := rjsonParse(normalizeInvalidJsonEscapes(normalizeJsonStringCtrl(args)))
	if err != nil {
		return nil
	}
	rec, ok := asPlain(parsed)
	if !ok || containsPrototypeSensitiveArgumentKey(rec) {
		return nil
	}
	return rec
}

func applyNonRecordArgumentPolicy(toolName string, args any, tools []Tool, kp *argumentKeyPolicy) (any, bool) {
	if args == nil {
		return nil, topLevelNullArgumentMatchesToolSchema(toolName, tools)
	}
	if toolCallInputHasPrototypeSensitiveKey(args) {
		return nil, false
	}
	if kp != nil && argumentValueMatchesSchemaKeyShape(args, kp.schema, true, 0) {
		return args, true
	}
	if s, ok := args.(string); ok {
		if unwrapped := tryParseDoubleEncodedArguments(s); unwrapped != nil {
			if out := applyArgumentKeyPolicy(unwrapped, kp); out != nil {
				return out, true
			}
		}
	}
	if kp != nil && kp.rejectNonRecordArguments {
		return nil, false
	}
	return args, true
}

// applyToolArgumentKeyPolicy: ok=false is JS null. The error is always nil
// (kept for the callers' shape).
func applyToolArgumentKeyPolicy(toolName string, args any, tools []Tool) (any, bool, error) {
	kp := extractArgumentKeyPolicy(tools, toolName)
	if kp != nil && kp.rejectAll {
		return nil, false, nil
	}
	if isUndef(args) {
		args = jsjson.NewObject()
	}
	if !isRecordValue(args) {
		out, ok := applyNonRecordArgumentPolicy(toolName, args, tools, kp)
		return out, ok, nil
	}
	out := applyArgumentKeyPolicy(args, kp)
	if out == nil {
		return nil, false, nil
	}
	return out, true, nil
}
