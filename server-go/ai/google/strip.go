package google

import (
	"errors"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// A small stand-in for the zod response schemas: strip validates a decoded
// JSON value (jsjson representation) and returns it with unknown object keys
// removed and object keys in schema order, which is what zod's parse output
// looks like.

type schema interface {
	strip(v any) (any, bool)
	// acceptsMissing reports whether an absent key is valid.
	acceptsMissing() bool
}

type primSchema struct{ kind string }

func (p primSchema) strip(v any) (any, bool) {
	switch p.kind {
	case "string":
		_, ok := v.(string)
		return v, ok
	case "number":
		_, ok := v.(float64)
		return v, ok
	case "boolean":
		_, ok := v.(bool)
		return v, ok
	}
	return v, true // unknown
}

func (p primSchema) acceptsMissing() bool { return p.kind == "unknown" }

var (
	sString  = primSchema{"string"}
	sNumber  = primSchema{"number"}
	sBool    = primSchema{"boolean"}
	sUnknown = primSchema{"unknown"}
)

type nullishSchema struct{ inner schema }

func (n nullishSchema) strip(v any) (any, bool) {
	if v == nil {
		return nil, true
	}
	return n.inner.strip(v)
}

func (nullishSchema) acceptsMissing() bool { return true }

func nullish(s schema) schema { return nullishSchema{s} }

type field struct {
	key string
	s   schema
}

type objSchema struct{ fields []field }

func obj(kv ...any) objSchema {
	var o objSchema
	for i := 0; i+1 < len(kv); i += 2 {
		o.fields = append(o.fields, field{kv[i].(string), kv[i+1].(schema)})
	}
	return o
}

func (o objSchema) strip(v any) (any, bool) {
	in, ok := v.(*jsjson.Object)
	if !ok || in == nil {
		return nil, false
	}
	out := jsjson.NewObject()
	for _, f := range o.fields {
		val, present := in.Get(f.key)
		if !present {
			if !f.s.acceptsMissing() {
				return nil, false
			}
			continue
		}
		sv, ok := f.s.strip(val)
		if !ok {
			return nil, false
		}
		out.Set(f.key, sv)
	}
	return out, true
}

func (objSchema) acceptsMissing() bool { return false }

type arrSchema struct{ elem schema }

func (a arrSchema) strip(v any) (any, bool) {
	in, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]any, len(in))
	for i, e := range in {
		sv, ok := a.elem.strip(e)
		if !ok {
			return nil, false
		}
		out[i] = sv
	}
	return out, true
}

func (arrSchema) acceptsMissing() bool { return false }

func arr(s schema) schema { return arrSchema{s} }

type unionSchema struct{ opts []schema }

func (u unionSchema) strip(v any) (any, bool) {
	for _, o := range u.opts {
		if sv, ok := o.strip(v); ok {
			return sv, true
		}
	}
	return nil, false
}

func (unionSchema) acceptsMissing() bool { return false }

func union(opts ...schema) schema { return unionSchema{opts} }

var groundingMetadataSchema = obj(
	"webSearchQueries", nullish(arr(sString)),
	"imageSearchQueries", nullish(arr(sString)),
	"retrievalQueries", nullish(arr(sString)),
	"searchEntryPoint", nullish(obj("renderedContent", sString)),
	"groundingChunks", nullish(arr(obj(
		"web", nullish(obj("uri", sString, "title", nullish(sString))),
		"image", nullish(obj("sourceUri", sString, "imageUri", sString, "title", nullish(sString), "domain", nullish(sString))),
		"retrievedContext", nullish(obj("uri", nullish(sString), "title", nullish(sString), "text", nullish(sString), "fileSearchStore", nullish(sString))),
		"maps", nullish(obj("uri", nullish(sString), "title", nullish(sString), "text", nullish(sString), "placeId", nullish(sString))),
	))),
	"groundingSupports", nullish(arr(obj(
		"segment", nullish(obj("startIndex", nullish(sNumber), "endIndex", nullish(sNumber), "text", nullish(sString))),
		"segment_text", nullish(sString),
		"groundingChunkIndices", nullish(arr(sNumber)),
		"supportChunkIndices", nullish(arr(sNumber)),
		"confidenceScores", nullish(arr(sNumber)),
		"confidenceScore", nullish(arr(sNumber)),
	))),
	"retrievalMetadata", nullish(union(obj("webDynamicRetrievalScore", sNumber), obj())),
)

var partialArgSchema = obj(
	"jsonPath", sString,
	"stringValue", nullish(sString),
	"numberValue", nullish(sNumber),
	"boolValue", nullish(sBool),
	"nullValue", nullish(sUnknown),
	"willContinue", nullish(sBool),
)

var contentSchema = obj(
	"parts", nullish(arr(union(
		obj(
			"functionCall", obj(
				"id", nullish(sString),
				"name", nullish(sString),
				"args", nullish(sUnknown),
				"partialArgs", nullish(arr(partialArgSchema)),
				"willContinue", nullish(sBool),
			),
			"thoughtSignature", nullish(sString),
		),
		obj(
			"inlineData", obj("mimeType", sString, "data", sString),
			"thought", nullish(sBool),
			"thoughtSignature", nullish(sString),
		),
		obj(
			"toolCall", obj("toolType", sString, "args", nullish(sUnknown), "id", sString),
			"thoughtSignature", nullish(sString),
		),
		obj(
			"toolResponse", obj("toolType", sString, "response", nullish(sUnknown), "id", sString),
			"thoughtSignature", nullish(sString),
		),
		obj(
			"executableCode", nullish(obj("language", sString, "code", sString)),
			"codeExecutionResult", nullish(obj("outcome", sString, "output", nullish(sString))),
			"text", nullish(sString),
			"thought", nullish(sBool),
			"thoughtSignature", nullish(sString),
		),
	))),
)

var safetyRatingSchema = obj(
	"category", nullish(sString),
	"probability", nullish(sString),
	"probabilityScore", nullish(sNumber),
	"severity", nullish(sString),
	"severityScore", nullish(sNumber),
	"blocked", nullish(sBool),
)

var tokenDetailsSchema = nullish(arr(obj("modality", sString, "tokenCount", sNumber)))

var usageSchema = obj(
	"cachedContentTokenCount", nullish(sNumber),
	"thoughtsTokenCount", nullish(sNumber),
	"promptTokenCount", nullish(sNumber),
	"candidatesTokenCount", nullish(sNumber),
	"totalTokenCount", nullish(sNumber),
	"trafficType", nullish(sString),
	"serviceTier", nullish(sString),
	"promptTokensDetails", tokenDetailsSchema,
	"candidatesTokensDetails", tokenDetailsSchema,
)

var urlContextMetadataSchema = obj(
	"urlMetadata", nullish(arr(obj("retrievedUrl", sString, "urlRetrievalStatus", sString))),
)

var promptFeedbackSchema = obj(
	"blockReason", nullish(sString),
	"safetyRatings", nullish(arr(safetyRatingSchema)),
)

func candidateSchema() schema {
	return obj(
		"content", nullish(contentSchema),
		"finishReason", nullish(sString),
		"finishMessage", nullish(sString),
		"safetyRatings", nullish(arr(safetyRatingSchema)),
		"groundingMetadata", nullish(groundingMetadataSchema),
		"urlContextMetadata", nullish(urlContextMetadataSchema),
	)
}

var responseSchema = obj(
	"candidates", arr(candidateSchema()),
	"usageMetadata", nullish(usageSchema),
	"promptFeedback", nullish(promptFeedbackSchema),
)

var chunkSchema = obj(
	"candidates", nullish(arr(candidateSchema())),
	"usageMetadata", nullish(usageSchema),
	"promptFeedback", nullish(promptFeedbackSchema),
)

var errSchemaMismatch = errors.New("value does not match the response schema")

func validate(s schema, v any) (*jsjson.Object, error) {
	out, ok := s.strip(v)
	if !ok {
		return nil, errSchemaMismatch
	}
	return out.(*jsjson.Object), nil
}

// Accessors over stripped values.

func getObj(o *jsjson.Object, k string) *jsjson.Object {
	v, _ := o.Get(k)
	r, _ := v.(*jsjson.Object)
	return r
}

func getStr(o *jsjson.Object, k string) (string, bool) {
	v, _ := o.Get(k)
	s, ok := v.(string)
	return s, ok
}

func getArr(o *jsjson.Object, k string) []any {
	v, _ := o.Get(k)
	a, _ := v.([]any)
	return a
}

func isTrue(o *jsjson.Object, k string) bool {
	v, _ := o.Get(k)
	b, _ := v.(bool)
	return b
}

// notNull reports k present with a non-null value (`o.k != null`).
func notNull(o *jsjson.Object, k string) bool {
	v, ok := o.Get(k)
	return ok && v != nil
}

// orNull returns o.k ?? null.
func orNull(o *jsjson.Object, k string) any {
	v, ok := o.Get(k)
	if !ok {
		return nil
	}
	return v
}

// optionalSchema is zod's .optional(): an absent key is valid, null is not.
type optionalSchema struct{ inner schema }

func (o optionalSchema) strip(v any) (any, bool) { return o.inner.strip(v) }
func (optionalSchema) acceptsMissing() bool      { return true }

func optional(s schema) schema { return optionalSchema{s} }

// recordSchema is z.record(z.string(), elem); key order is kept.
type recordSchema struct{ elem schema }

func (r recordSchema) strip(v any) (any, bool) {
	in, ok := v.(*jsjson.Object)
	if !ok || in == nil {
		return nil, false
	}
	out := jsjson.NewObject()
	for _, k := range in.Keys() {
		val, _ := in.Get(k)
		sv, ok := r.elem.strip(val)
		if !ok {
			return nil, false
		}
		out.Set(k, sv)
	}
	return out, true
}

func (recordSchema) acceptsMissing() bool { return false }

// enumSchema is z.enum([...]).
type enumSchema struct{ values []string }

func (e enumSchema) strip(v any) (any, bool) {
	s, ok := v.(string)
	if !ok {
		return nil, false
	}
	for _, x := range e.values {
		if x == s {
			return v, true
		}
	}
	return nil, false
}

func (enumSchema) acceptsMissing() bool { return false }

func enum(vs ...string) schema { return enumSchema{vs} }

var thresholdEnum = enum("HARM_BLOCK_THRESHOLD_UNSPECIFIED", "BLOCK_LOW_AND_ABOVE", "BLOCK_MEDIUM_AND_ABOVE", "BLOCK_ONLY_HIGH", "BLOCK_NONE", "OFF")

// languageModelOptionsSchema is googleLanguageModelOptions.
var languageModelOptionsSchema = obj(
	"responseModalities", optional(arr(enum("TEXT", "IMAGE"))),
	"thinkingConfig", optional(obj(
		"thinkingBudget", optional(sNumber),
		"includeThoughts", optional(sBool),
		"thinkingLevel", optional(enum("minimal", "low", "medium", "high")),
	)),
	"cachedContent", optional(sString),
	"structuredOutputs", optional(sBool),
	"safetySettings", optional(arr(obj(
		"category", enum("HARM_CATEGORY_UNSPECIFIED", "HARM_CATEGORY_HATE_SPEECH", "HARM_CATEGORY_DANGEROUS_CONTENT", "HARM_CATEGORY_HARASSMENT", "HARM_CATEGORY_SEXUALLY_EXPLICIT", "HARM_CATEGORY_CIVIC_INTEGRITY"),
		"threshold", thresholdEnum,
	))),
	"threshold", optional(thresholdEnum),
	"audioTimestamp", optional(sBool),
	"labels", optional(recordSchema{sString}),
	"mediaResolution", optional(enum("MEDIA_RESOLUTION_UNSPECIFIED", "MEDIA_RESOLUTION_LOW", "MEDIA_RESOLUTION_MEDIUM", "MEDIA_RESOLUTION_HIGH")),
	"imageConfig", optional(obj(
		"aspectRatio", optional(enum("1:1", "2:3", "3:2", "3:4", "4:3", "4:5", "5:4", "9:16", "16:9", "21:9", "1:8", "8:1", "1:4", "4:1")),
		"imageSize", optional(enum("1K", "2K", "4K", "512")),
		"personGeneration", optional(enum("PERSON_GENERATION_UNSPECIFIED", "ALLOW_ALL", "ALLOW_ADULT", "ALLOW_NONE")),
		"prominentPeople", optional(enum("PROMINENT_PEOPLE_UNSPECIFIED", "ALLOW_PROMINENT_PEOPLE", "BLOCK_PROMINENT_PEOPLE")),
		"imageOutputOptions", optional(obj(
			"mimeType", optional(enum("image/jpeg", "image/png")),
			"compressionQuality", optional(sNumber),
		)),
	)),
	"retrievalConfig", optional(obj(
		"latLng", optional(obj("latitude", sNumber, "longitude", sNumber)),
	)),
	"streamFunctionCallArguments", optional(sBool),
	"serviceTier", optional(enum("standard", "flex", "priority")),
	"sharedRequestType", optional(enum("priority", "flex", "standard")),
	"requestType", optional(enum("shared")),
)

var errorDataSchema = obj(
	"error", obj(
		"code", nullableNumber{},
		"message", sString,
		"status", sString,
	),
)

// nullableNumber is z.number().nullable() (key required).
type nullableNumber struct{}

func (nullableNumber) strip(v any) (any, bool) {
	if v == nil {
		return nil, true
	}
	_, ok := v.(float64)
	return v, ok
}

func (nullableNumber) acceptsMissing() bool { return false }
