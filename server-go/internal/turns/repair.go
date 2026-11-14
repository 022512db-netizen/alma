package turns

import (
	"errors"
	"log"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// Port of electron/tools/toolCallRepair.ts: streamTurn's repairToolCall.
// It heals NoSuchToolError (a wrong tool name) and InvalidToolInputError
// (wrong param names / types, a missing required field with a safe
// fallback) deterministically against the tool's JSON Schema.

func normalizeKey(key string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(key) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var keyAliases = map[string][]string{
	"path":            {"file_path"},
	"file":            {"file_path"},
	"filename":        {"file_path"},
	"targetfile":      {"file_path"},
	"globpattern":     {"pattern"},
	"searchpattern":   {"pattern"},
	"regex":           {"pattern"},
	"regexp":          {"pattern"},
	"query":           {"pattern"},
	"targetdirectory": {"path"},
	"directory":       {"path"},
	"dir":             {"path"},
	"folder":          {"path"},
	"uri":             {"url"},
	"link":            {"url"},
	"maxresults":      {"head_limit", "limit"},
	"maxcount":        {"head_limit", "limit"},
	"cmd":             {"command"},
	"contents":        {"content"},
	"body":            {"content"},
	"text":            {"content"},
}

var toolNameAliases = map[string][]string{
	"readfile":   {"Read"},
	"openfile":   {"Read"},
	"cat":        {"Read"},
	"writefile":  {"Write"},
	"createfile": {"Write"},
	"editfile":   {"Edit"},
	"grepsearch": {"Grep"},
	"ripgrep":    {"Grep"},
	"rg":         {"Grep"},
	"findfiles":  {"Glob"},
	"globsearch": {"Glob"},
	"fileglob":   {"Glob"},
	"fetch":      {"WebFetch"},
	"fetchurl":   {"WebFetch"},
	"shell":      {"Bash"},
	"terminal":   {"Bash"},
	"runcommand": {"Bash"},
}

// errAliasLookup: KEY_ALIASES / TOOL_NAME_ALIASES are plain JS objects, so
// a normalized key of "constructor" finds Object's constructor and the
// for..of over it throws; Node's repair then gives up (returns null).
var errAliasLookup = errors.New("alias lookup hit Object.prototype")

func aliasesFor(table map[string][]string, norm string) ([]string, error) {
	if norm == "constructor" {
		return nil, errAliasLookup
	}
	return table[norm], nil
}

// jsProtoKeys are the names `key in obj` finds on any plain JS object.
var jsProtoKeys = map[string]bool{
	"constructor": true, "hasOwnProperty": true, "isPrototypeOf": true, "propertyIsEnumerable": true,
	"toLocaleString": true, "toString": true, "valueOf": true, "__proto__": true,
	"__defineGetter__": true, "__defineSetter__": true, "__lookupGetter__": true, "__lookupSetter__": true,
}

func jsIn(o *jsjson.Object, key string) bool { return o.Has(key) || jsProtoKeys[key] }

var requiredFallbacks = map[string]map[string]func(input *jsjson.Object) any{
	"WebFetch": {
		"prompt": func(input *jsjson.Object) any {
			if u, ok := mustGet(input, "url").(string); ok && u != "" {
				return "Extract the main content of " + u + " as concise markdown."
			}
			return "Extract the main content of this page as concise markdown."
		},
	},
}

func mustGet(o *jsjson.Object, k string) any {
	v, _ := o.Get(k)
	return v
}

func collectCandidateTypes(prop any) map[string]bool {
	types := map[string]bool{}
	var visit func(node any)
	visit = func(node any) {
		o, ok := node.(*jsjson.Object)
		if !ok {
			return
		}
		switch t := mustGet(o, "type").(type) {
		case string:
			types[t] = true
		case []any:
			for _, x := range t {
				if s, ok := x.(string); ok {
					types[s] = true
				}
			}
		}
		for _, key := range []string{"anyOf", "oneOf", "allOf"} {
			if arr, ok := mustGet(o, key).([]any); ok {
				for _, branch := range arr {
					visit(branch)
				}
			}
		}
	}
	visit(prop)
	return types
}

func matchesType(value any, typ string) bool {
	switch typ {
	case "string":
		_, ok := value.(string)
		return ok
	case "number":
		_, ok := value.(float64)
		return ok
	case "integer":
		f, ok := value.(float64)
		return ok && !math.IsInf(f, 0) && f == math.Trunc(f)
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "object":
		_, ok := value.(*jsjson.Object)
		return ok
	case "null":
		return value == nil
	}
	return false
}

var numericRe = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)$`)

func jsTypeof(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	}
	return "object"
}

// coerceValue moves a value toward one of the schema-declared types; the
// bool reports a change (Node compares with !==).
func coerceValue(value any, prop any) (any, bool) {
	po, _ := prop.(*jsjson.Object)
	if po == nil {
		return value, false
	}
	types := collectCandidateTypes(po)
	if len(types) == 0 {
		return value, false
	}
	for t := range types {
		if matchesType(value, t) {
			return maybeFixEnumCase(value, po)
		}
	}
	if s, ok := value.(string); ok {
		trimmed := jsTrim(s)
		if (types["number"] || types["integer"]) && numericRe.MatchString(trimmed) {
			num, err := strconv.ParseFloat(trimmed, 64)
			if err == nil && !math.IsInf(num, 0) && (!types["integer"] || types["number"] || num == math.Trunc(num)) {
				return num, true
			}
		}
		if types["boolean"] {
			switch strings.ToLower(trimmed) {
			case "true", "1", "yes", "on":
				return true, true
			case "false", "0", "no", "off":
				return false, true
			}
		}
		if types["array"] && strings.HasPrefix(trimmed, "[") {
			if v, err := jsjson.DecodeString(trimmed); err == nil {
				if arr, ok := v.([]any); ok {
					return arr, true
				}
			}
		}
		if types["object"] && strings.HasPrefix(trimmed, "{") {
			if v, err := jsjson.DecodeString(trimmed); err == nil {
				if o, ok := v.(*jsjson.Object); ok {
					return o, true
				}
			}
		}
		return maybeFixEnumCase(value, po)
	}
	if types["string"] {
		switch x := value.(type) {
		case float64:
			return jsjson.FormatNumber(x), true
		case bool:
			return strconv.FormatBool(x), true
		}
	}
	return value, false
}

func maybeFixEnumCase(value any, prop *jsjson.Object) (any, bool) {
	s, ok := value.(string)
	if !ok {
		return value, false
	}
	enum, ok := mustGet(prop, "enum").([]any)
	if !ok {
		return value, false
	}
	for _, c := range enum {
		if c == any(s) {
			return value, false
		}
	}
	for _, c := range enum {
		if cs, ok := c.(string); ok && strings.ToLower(cs) == strings.ToLower(s) {
			return cs, cs != s
		}
	}
	return value, false
}

// parseRawInput: (nil, false) = unparseable.
func parseRawInput(raw string) (*jsjson.Object, bool) {
	trimmed := jsTrim(raw)
	if trimmed == "" {
		return jsjson.NewObject(), true
	}
	if v, err := jsjson.DecodeString(trimmed); err == nil {
		if o, ok := v.(*jsjson.Object); ok {
			return o, false
		}
	}
	return nil, false
}

// healToolInput is healToolInput (the raw input is the call's JSON text).
func healToolInput(schema any, rawInput string, toolName string) (*jsjson.Object, bool, []string, error) {
	var notes []string
	parsed, reparsed := parseRawInput(rawInput)
	if parsed == nil {
		return jsjson.NewObject(), false, notes, nil
	}
	if reparsed {
		notes = append(notes, "recovered empty/invalid input as {}")
	}
	so, _ := schema.(*jsjson.Object)
	var properties *jsjson.Object
	if so != nil {
		properties, _ = mustGet(so, "properties").(*jsjson.Object)
	}
	if properties == nil {
		return parsed, reparsed, notes, nil
	}
	normalizedToCanonical := map[string]string{}
	for _, name := range properties.Keys() {
		normalizedToCanonical[normalizeKey(name)] = name
	}
	healed := jsjson.NewObject()
	changed := reparsed

	// Pass 1: rename misnamed keys onto schema properties.
	for _, key := range parsed.Keys() {
		value := mustGet(parsed, key)
		if jsIn(properties, key) {
			healed.Set(key, value)
			continue
		}
		target, found := normalizedToCanonical[normalizeKey(key)]
		if !found {
			aliases, err := aliasesFor(keyAliases, normalizeKey(key))
			if err != nil {
				return nil, false, nil, err
			}
			for _, candidate := range aliases {
				if canonical, ok := normalizedToCanonical[normalizeKey(candidate)]; ok {
					target, found = canonical, true
					break
				}
			}
		}
		if found && !jsIn(parsed, target) && !jsIn(healed, target) {
			healed.Set(target, value)
			changed = true
			notes = append(notes, "renamed '"+key+"' -> '"+target+"'")
		} else {
			healed.Set(key, value)
		}
	}

	// Pass 2: coerce values toward their declared types.
	for _, key := range healed.Keys() {
		prop, ok := properties.Get(key)
		if !ok {
			continue
		}
		value := mustGet(healed, key)
		if coerced, did := coerceValue(value, prop); did {
			healed.Set(key, coerced)
			changed = true
			to := jsTypeof(coerced)
			if _, isArr := coerced.([]any); isArr {
				to = "array"
			}
			notes = append(notes, "coerced '"+key+"' ("+jsTypeof(value)+" -> "+to+")")
		}
	}

	// Pass 3: curated fallbacks for still-missing required fields.
	if fallbacks := requiredFallbacks[toolName]; fallbacks != nil {
		required, _ := mustGet(so, "required").([]any)
		for _, f := range required {
			field, ok := f.(string)
			if !ok {
				continue
			}
			if fb := fallbacks[field]; fb != nil && !healed.Has(field) {
				healed.Set(field, fb(healed))
				changed = true
				notes = append(notes, "filled required '"+field+"' with fallback")
			}
		}
	}
	return healed, changed, notes, nil
}

var toolNamespaceRe = regexp.MustCompile(`^[A-Za-z0-9_-]+(?:[:.][A-Za-z0-9_-]+)*[:.]([A-Za-z0-9_-]+)$`)

// stripToolNamespace: "default_api:AttemptCompletion" / "functions.Read" →
// the name after the last ':' or '.'.
func stripToolNamespace(name string) string {
	if m := toolNamespaceRe.FindStringSubmatch(name); m != nil {
		return m[1]
	}
	return name
}

// resolveToolName maps a wrong tool name onto an available one ("" = none).
func resolveToolName(requested string, available []string) (string, error) {
	if slices.Contains(available, requested) {
		return requested, nil
	}
	normalizedToCanonical := map[string]string{}
	for _, name := range available {
		normalizedToCanonical[normalizeKey(name)] = name
	}
	norm := normalizeKey(requested)
	if direct, ok := normalizedToCanonical[norm]; ok {
		return direct, nil
	}
	aliases, err := aliasesFor(toolNameAliases, norm)
	if err != nil {
		return "", err
	}
	for _, candidate := range aliases {
		if canonical, ok := normalizedToCanonical[normalizeKey(candidate)]; ok {
			return canonical, nil
		}
	}
	if bare := stripToolNamespace(requested); bare != requested {
		return resolveToolName(bare, available)
	}
	return "", nil
}

// repairToolCall is streamTurn's repairToolCall. A nil result leaves the
// original error to flow back to the model.
func repairToolCall(o ai.RepairToolCallOptions) (*provider.StreamPart, error) {
	tc := o.ToolCall
	toolName := tc.ToolName
	var nst *ai.NoSuchToolError
	if errors.As(o.Error, &nst) {
		var names []string
		if o.Tools != nil {
			names = o.Tools.Names()
		}
		resolved, err := resolveToolName(toolName, names)
		if err != nil {
			log.Printf("[ToolCallRepair] repair attempt failed: %v", err)
			return nil, nil
		}
		if resolved == "" {
			return nil, nil
		}
		toolName = resolved
	}
	var schema any
	if o.InputSchema != nil {
		schema = o.InputSchema(toolName)
	}
	input, changed, notes, err := healToolInput(schema, tc.Input, toolName)
	if err != nil {
		log.Printf("[ToolCallRepair] repair attempt failed: %v", err)
		return nil, nil
	}
	renamed := toolName != tc.ToolName
	if !renamed && !changed {
		return nil, nil
	}
	var summary []string
	if renamed {
		summary = append(summary, "tool '"+tc.ToolName+"' -> '"+toolName+"'")
	}
	summary = append(summary, notes...)
	log.Printf("[ToolCallRepair] healed %s call: %s", tc.ToolName, strings.Join(summary, "; "))
	out := tc
	out.ToolName = toolName
	out.Input = jsjson.MarshalString(input)
	return &out, nil
}
