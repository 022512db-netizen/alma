package turns

// G416: a Task call with a handoff packet is validated in Go. Go left the
// whole input to Node whenever "handoff" was there (its preprocess and its
// nested harness), so a Go turn delegating with a handoff woke Node only to
// parse it ("go turn validate Task", 8 users in three days). taskSchema.ts's
// handoff is z.preprocess(coerceJson, z.object({...}).optional()), with
// coerceJson's string arrays inside and harness.enabled as the
// superRefine's other way out; Go now has all of it.

import (
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// taskHandoffFields is taskSchema.ts's handoff object, keys in its order.
var taskHandoffFields = []nvField{
	nvOpt(nvField{name: "goal", kind: nvString, minLen: 1}),
	nvOpt(nvField{name: "context", kind: nvStrArray, coerce: true, minLen: 1}),
	nvOpt(nvField{name: "constraints", kind: nvStrArray, coerce: true, minLen: 1}),
	nvOpt(nvField{name: "deliverable", kind: nvString, minLen: 1}),
	nvOpt(nvField{name: "acceptanceCriteria", kind: nvStrArray, coerce: true, minLen: 1}),
	nvOpt(nvField{name: "artifactRefs", kind: nvStrArray, coerce: true, minLen: 1}),
	nvOpt(nvField{name: "writeBack", kind: nvString, enum: []string{"summary", "artifact", "decision", "patch"}}),
	nvOpt(nvField{name: "harness", kind: nvObj, item: []nvField{
		nvOpt(nvField{name: "enabled", kind: nvPlainBool}),
		nvOpt(nvField{name: "maxIterationsPerSprint", kind: nvInt, positive: true, atLeast1: true, max: 20}),
		nvOpt(nvField{name: "resume", kind: nvPlainBool}),
	}}),
}

// coerceJSON is taskSchema.ts's coerceJson: a string that is a JSON object
// or array once trimmed is parsed; anything else is left as it is.
func coerceJSON(v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	t := jsTrim(s)
	if !strings.HasPrefix(t, "{") && !strings.HasPrefix(t, "[") {
		return v
	}
	p, err := jsjson.DecodeString(t)
	if err != nil {
		return v
	}
	return p
}

// taskHarnessEnabled is the superRefine's value.handoff?.harness?.enabled
// === true (on the raw input too: handoff's preprocess runs first).
func taskHarnessEnabled(o *jsjson.Object) bool {
	h, _ := o.Get("handoff")
	ho, ok := coerceJSON(h).(*jsjson.Object)
	if !ok || ho == nil {
		return false
	}
	hv, _ := ho.Get("harness")
	harness, ok := hv.(*jsjson.Object)
	if !ok || harness == nil {
		return false
	}
	e, _ := harness.Get("enabled")
	return e == true
}
