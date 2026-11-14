package openai

import (
	"github.com/yetone/alma/server-go/ai/jsjson"
)

// A small stand-in for the zod schemas in openai-responses-api.ts. Parsing
// a JS-like value (from jsjson.Decode) yields the value zod would return:
// objects keep only the declared keys (in shape order), loose objects keep
// every key, and a union returns its first matching variant.

type zKind int

const (
	zString zKind = iota
	zNumber
	zBool
	zAny
	zObject
	zArray
	zLiteral
	zUnion
	zRecord
)

type zSchema struct {
	kind     zKind
	fields   []zField
	elem     *zSchema
	lits     []string
	variants []*zSchema
	loose    bool
	nullable bool
	optional bool
}

type zField struct {
	name string
	s    *zSchema
}

func zStr() *zSchema                 { return &zSchema{kind: zString} }
func zNum() *zSchema                 { return &zSchema{kind: zNumber} }
func zBoolean() *zSchema             { return &zSchema{kind: zBool} }
func zAnything() *zSchema            { return &zSchema{kind: zAny} }
func zLit(v ...string) *zSchema      { return &zSchema{kind: zLiteral, lits: v} }
func zArr(e *zSchema) *zSchema       { return &zSchema{kind: zArray, elem: e} }
func zOr(v ...*zSchema) *zSchema     { return &zSchema{kind: zUnion, variants: v} }
func zF(n string, s *zSchema) zField { return zField{name: n, s: s} }
func zRec(v *zSchema) *zSchema       { return &zSchema{kind: zRecord, elem: v} }

func zObj(fields ...zField) *zSchema { return &zSchema{kind: zObject, fields: fields} }

func (s *zSchema) nullish() *zSchema {
	c := *s
	c.nullable, c.optional = true, true
	return &c
}

func (s *zSchema) opt() *zSchema {
	c := *s
	c.optional = true
	return &c
}

func (s *zSchema) null() *zSchema {
	c := *s
	c.nullable = true
	return &c
}

func (s *zSchema) looseObj() *zSchema {
	c := *s
	c.loose = true
	return &c
}

// zParse validates v (present=false for a missing key) and returns zod's
// output. An absent optional value comes back as jsjson.Undefined.
func zParse(s *zSchema, v any, present bool) (any, bool) {
	if !present || jsjson.IsUndefined(v) {
		if s.optional || s.kind == zAny {
			return jsjson.Undefined, true
		}
		return nil, false
	}
	if v == nil {
		if s.nullable || s.kind == zAny {
			return nil, true
		}
		return nil, false
	}
	switch s.kind {
	case zAny:
		return v, true
	case zString:
		_, ok := v.(string)
		return v, ok
	case zNumber:
		_, ok := v.(float64)
		return v, ok
	case zBool:
		_, ok := v.(bool)
		return v, ok
	case zLiteral:
		str, ok := v.(string)
		if !ok {
			return nil, false
		}
		for _, l := range s.lits {
			if l == str {
				return v, true
			}
		}
		return nil, false
	case zArray:
		arr, ok := v.([]any)
		if !ok {
			return nil, false
		}
		out := make([]any, 0, len(arr))
		for _, e := range arr {
			pv, ok := zParse(s.elem, e, true)
			if !ok {
				return nil, false
			}
			if jsjson.IsUndefined(pv) {
				pv = nil
			}
			out = append(out, pv)
		}
		return out, true
	case zObject:
		o, ok := v.(*jsjson.Object)
		if !ok {
			return nil, false
		}
		out := jsjson.NewObject()
		declared := map[string]bool{}
		for _, f := range s.fields {
			declared[f.name] = true
			fv, has := o.Get(f.name)
			pv, ok := zParse(f.s, fv, has)
			if !ok {
				return nil, false
			}
			if has && !jsjson.IsUndefined(pv) {
				out.Set(f.name, pv)
			}
		}
		if s.loose {
			for _, k := range o.Keys() {
				if !declared[k] {
					fv, _ := o.Get(k)
					out.Set(k, fv)
				}
			}
		}
		return out, true
	case zRecord:
		o, ok := v.(*jsjson.Object)
		if !ok {
			return nil, false
		}
		out := jsjson.NewObject()
		for _, k := range o.Keys() {
			fv, _ := o.Get(k)
			pv, ok := zParse(s.elem, fv, true)
			if !ok {
				return nil, false
			}
			if !jsjson.IsUndefined(pv) {
				out.Set(k, pv)
			}
		}
		return out, true
	case zUnion:
		for _, vs := range s.variants {
			if pv, ok := zParse(vs, v, true); ok {
				return pv, true
			}
		}
		return nil, false
	}
	return nil, false
}

// Accessors on parsed objects.

func oGet(o *jsjson.Object, k string) any {
	if o == nil {
		return nil
	}
	v, _ := o.Get(k)
	return v
}

// oVal returns o[k], or Undefined when o is nil or the key is absent (a JS
// property read that keeps null).
func oVal(o *jsjson.Object, k string) any {
	if o == nil {
		return jsjson.Undefined
	}
	v, ok := o.Get(k)
	if !ok {
		return jsjson.Undefined
	}
	return v
}

// truthy is JS truthiness for decoded values.
func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case float64:
		return t != 0 && t == t
	case string:
		return t != ""
	}
	return !jsjson.IsUndefined(v)
}

func oStr(o *jsjson.Object, k string) string {
	s, _ := oGet(o, k).(string)
	return s
}

func oObj(o *jsjson.Object, k string) *jsjson.Object {
	v, _ := oGet(o, k).(*jsjson.Object)
	return v
}

func oNum(o *jsjson.Object, k string) (float64, bool) {
	f, ok := oGet(o, k).(float64)
	return f, ok
}

// oNullish reports whether o[k] is null or missing.
func oNullish(o *jsjson.Object, k string) bool {
	v, ok := o.Get(k)
	return !ok || v == nil || jsjson.IsUndefined(v)
}

// Schemas (openai-responses-api.ts).

var (
	zUsage = zObj(
		zF("input_tokens", zNum()),
		zF("input_tokens_details", zObj(
			zF("cached_tokens", zNum().nullish()),
			zF("cache_write_tokens", zNum().nullish()),
			zF("orchestration_input_tokens", zNum().nullish()),
			zF("orchestration_input_cached_tokens", zNum().nullish()),
		).nullish()),
		zF("output_tokens", zNum()),
		zF("output_tokens_details", zObj(
			zF("reasoning_tokens", zNum().nullish()),
			zF("orchestration_output_tokens", zNum().nullish()),
		).nullish()),
	)

	zAnnotation = zOr(
		zObj(zF("type", zLit("url_citation")), zF("start_index", zNum()), zF("end_index", zNum()), zF("url", zStr()), zF("title", zStr())),
		zObj(zF("type", zLit("file_citation")), zF("file_id", zStr()), zF("filename", zStr()), zF("index", zNum())),
		zObj(zF("type", zLit("container_file_citation")), zF("container_id", zStr()), zF("file_id", zStr()), zF("filename", zStr()), zF("start_index", zNum()), zF("end_index", zNum())),
		zObj(zF("type", zLit("file_path")), zF("file_id", zStr()), zF("index", zNum())),
	)

	zLogprobs = zArr(zObj(
		zF("token", zStr()),
		zF("logprob", zNum()),
		zF("top_logprobs", zArr(zObj(zF("token", zStr()), zF("logprob", zNum())))),
	))

	zIncomplete   = zObj(zF("reason", zStr())).nullish()
	zReasoningCtx = zObj(zF("context", zStr().nullish())).nullish()
	zPhase        = zLit("commentary", "final_answer").nullish()

	zMcpError = zOr(zStr(), zObj(
		zF("type", zStr().opt()),
		zF("code", zOr(zNum(), zStr()).opt()),
		zF("message", zStr().opt()),
	).looseObj())

	zComputerAction = zOr(
		zObj(zF("type", zLit("click")), zF("button", zLit("left", "right", "wheel", "back", "forward")), zF("x", zNum()), zF("y", zNum()), zF("keys", zArr(zStr()).nullish())),
		zObj(zF("type", zLit("double_click")), zF("x", zNum()), zF("y", zNum()), zF("keys", zArr(zStr()).nullish())),
		zObj(zF("type", zLit("drag")), zF("path", zArr(zObj(zF("x", zNum()), zF("y", zNum())))), zF("keys", zArr(zStr()).nullish())),
		zObj(zF("type", zLit("keypress")), zF("keys", zArr(zStr()))),
		zObj(zF("type", zLit("move")), zF("x", zNum()), zF("y", zNum()), zF("keys", zArr(zStr()).nullish())),
		zObj(zF("type", zLit("screenshot"))),
		zObj(zF("type", zLit("scroll")), zF("x", zNum()), zF("y", zNum()), zF("scroll_x", zNum()), zF("scroll_y", zNum()), zF("keys", zArr(zStr()).nullish())),
		zObj(zF("type", zLit("type")), zF("text", zStr())),
		zObj(zF("type", zLit("wait"))),
	)

	zComputerCall = zObj(
		zF("type", zLit("computer_call")),
		zF("id", zStr()),
		zF("call_id", zStr().nullish()),
		zF("status", zLit("in_progress", "completed", "incomplete")),
		zF("action", zComputerAction.nullish()),
		zF("actions", zArr(zComputerAction).nullish()),
		zF("pending_safety_checks", zArr(zObj(zF("id", zStr()), zF("code", zStr().nullish()), zF("message", zStr().nullish()))).nullish()),
	)

	zCodeOutputs = zArr(zOr(
		zObj(zF("type", zLit("logs")), zF("logs", zStr())),
		zObj(zF("type", zLit("image")), zF("url", zStr())),
	)).null()

	zPatchOperation = zOr(
		zObj(zF("type", zLit("create_file")), zF("path", zStr()), zF("diff", zStr())),
		zObj(zF("type", zLit("delete_file")), zF("path", zStr())),
		zObj(zF("type", zLit("update_file")), zF("path", zStr()), zF("diff", zStr())),
	)

	zApplyPatchCall = zObj(zF("type", zLit("apply_patch_call")), zF("id", zStr()), zF("call_id", zStr()),
		zF("status", zLit("in_progress", "completed")), zF("operation", zPatchOperation))

	zCustomToolCallAdded = zObj(zF("type", zLit("custom_tool_call")), zF("id", zStr()), zF("call_id", zStr()), zF("name", zStr()), zF("input", zStr()))

	zShellStatus = zLit("in_progress", "completed", "incomplete")

	zShellCall = zObj(zF("type", zLit("shell_call")), zF("id", zStr()), zF("call_id", zStr()), zF("status", zShellStatus),
		zF("action", zObj(zF("commands", zArr(zStr())))))

	zShellCallOutput = zObj(zF("type", zLit("shell_call_output")), zF("id", zStr()), zF("call_id", zStr()), zF("status", zShellStatus),
		zF("output", zArr(zObj(
			zF("stdout", zStr()),
			zF("stderr", zStr()),
			zF("outcome", zOr(
				zObj(zF("type", zLit("timeout"))),
				zObj(zF("type", zLit("exit")), zF("exit_code", zNum())),
			)),
		))))

	zToolSearchCall = zObj(zF("type", zLit("tool_search_call")), zF("id", zStr()), zF("execution", zLit("server", "client")),
		zF("call_id", zStr().null()), zF("status", zShellStatus), zF("arguments", zAnything()))

	// jsonValueSchema: every decoded JSON value is one.
	zToolSearchOutput = zObj(zF("type", zLit("tool_search_output")), zF("id", zStr()), zF("execution", zLit("server", "client")),
		zF("call_id", zStr().null()), zF("status", zShellStatus), zF("tools", zArr(zRec(zAnything()))))

	zWebSearchAction = zOr(
		zObj(zF("type", zLit("search")), zF("query", zStr().nullish()), zF("queries", zArr(zStr()).nullish()),
			zF("sources", zArr(zOr(
				zObj(zF("type", zLit("url")), zF("url", zStr())),
				zObj(zF("type", zLit("api")), zF("name", zStr())),
			)).nullish())),
		zObj(zF("type", zLit("open_page")), zF("url", zStr().nullish())),
		zObj(zF("type", zLit("find_in_page")), zF("url", zStr().nullish()), zF("pattern", zStr().nullish())),
	).nullish()

	zWebSearchCallDone = zObj(zF("type", zLit("web_search_call")), zF("id", zStr()), zF("status", zStr()), zF("action", zWebSearchAction))

	zFileSearchCallDone = zObj(zF("type", zLit("file_search_call")), zF("id", zStr()), zF("queries", zArr(zStr())),
		zF("results", zArr(zObj(
			zF("attributes", zRec(zOr(zStr(), zNum(), zBoolean()))),
			zF("file_id", zStr()),
			zF("filename", zStr()),
			zF("score", zNum()),
			zF("text", zStr()),
		)).nullish()))

	zCodeInterpreterCallDone = zObj(zF("type", zLit("code_interpreter_call")), zF("id", zStr()), zF("code", zStr().null()),
		zF("container_id", zStr()), zF("outputs", zCodeOutputs))

	zImageGenerationCallDone = zObj(zF("type", zLit("image_generation_call")), zF("id", zStr()), zF("result", zStr()))

	zLocalShellCall = zObj(zF("type", zLit("local_shell_call")), zF("id", zStr()), zF("call_id", zStr()),
		zF("action", zObj(
			zF("type", zLit("exec")),
			zF("command", zArr(zStr())),
			zF("timeout_ms", zNum().opt()),
			zF("user", zStr().opt()),
			zF("working_directory", zStr().opt()),
			zF("env", zRec(zStr()).opt()),
		)))

	zMcpCall = zObj(zF("type", zLit("mcp_call")), zF("id", zStr()), zF("status", zStr()), zF("arguments", zStr()), zF("name", zStr()),
		zF("server_label", zStr()), zF("output", zStr().nullish()), zF("error", zMcpError.nullish()),
		zF("approval_request_id", zStr().nullish()))

	zMcpListTools = zObj(zF("type", zLit("mcp_list_tools")), zF("id", zStr()), zF("server_label", zStr()),
		zF("tools", zArr(zObj(
			zF("name", zStr()),
			zF("description", zStr().opt()),
			zF("input_schema", zAnything()),
			zF("annotations", zRec(zAnything()).opt()),
		))),
		zF("error", zMcpError.opt()))

	zMcpApprovalRequest = zObj(zF("type", zLit("mcp_approval_request")), zF("id", zStr()), zF("server_label", zStr()), zF("name", zStr()),
		zF("arguments", zStr()), zF("approval_request_id", zStr().opt()))

	zStreamItemAdded = zOr(
		zObj(zF("type", zLit("message")), zF("id", zStr()), zF("phase", zPhase)),
		zObj(zF("type", zLit("reasoning")), zF("id", zStr()), zF("encrypted_content", zStr().nullish())),
		zObj(zF("type", zLit("function_call")), zF("id", zStr()), zF("call_id", zStr()), zF("name", zStr()), zF("arguments", zStr()), zF("namespace", zStr().nullish())),
		zObj(zF("type", zLit("web_search_call")), zF("id", zStr()), zF("status", zStr())),
		zComputerCall,
		zObj(zF("type", zLit("file_search_call")), zF("id", zStr())),
		zObj(zF("type", zLit("image_generation_call")), zF("id", zStr())),
		zObj(zF("type", zLit("code_interpreter_call")), zF("id", zStr()), zF("container_id", zStr()), zF("code", zStr().null()),
			zF("outputs", zCodeOutputs), zF("status", zStr())),
		zObj(zF("type", zLit("mcp_call")), zF("id", zStr()), zF("status", zStr()), zF("approval_request_id", zStr().nullish())),
		zObj(zF("type", zLit("mcp_list_tools")), zF("id", zStr())),
		zObj(zF("type", zLit("mcp_approval_request")), zF("id", zStr())),
		zApplyPatchCall,
		zCustomToolCallAdded,
		zShellCall,
		zObj(zF("type", zLit("compaction")), zF("id", zStr()), zF("encrypted_content", zStr().nullish())),
		zShellCallOutput,
		zToolSearchCall,
		zToolSearchOutput,
	)

	zStreamItemDone = zOr(
		zObj(zF("type", zLit("message")), zF("id", zStr()), zF("phase", zPhase)),
		zObj(zF("type", zLit("reasoning")), zF("id", zStr()), zF("encrypted_content", zStr().nullish())),
		zObj(zF("type", zLit("function_call")), zF("id", zStr()), zF("call_id", zStr()), zF("name", zStr()), zF("arguments", zStr()), zF("status", zLit("completed")), zF("namespace", zStr().nullish())),
		zObj(zF("type", zLit("custom_tool_call")), zF("id", zStr()), zF("call_id", zStr()), zF("name", zStr()), zF("input", zStr()), zF("status", zLit("completed"))),
		zCodeInterpreterCallDone,
		zImageGenerationCallDone,
		zWebSearchCallDone,
		zFileSearchCallDone,
		zLocalShellCall,
		zComputerCall,
		zMcpCall,
		zMcpListTools,
		zMcpApprovalRequest,
		zApplyPatchCall,
		zShellCall,
		zObj(zF("type", zLit("compaction")), zF("id", zStr()), zF("encrypted_content", zStr())),
		zShellCallOutput,
		zToolSearchCall,
		zToolSearchOutput,
	)

	zChunk = zOr(
		zObj(zF("type", zLit("response.output_text.delta")), zF("item_id", zStr()), zF("delta", zStr()), zF("logprobs", zLogprobs.nullish())),
		zObj(zF("type", zLit("response.completed", "response.incomplete")), zF("response", zObj(
			zF("incomplete_details", zIncomplete),
			zF("usage", zUsage),
			zF("reasoning", zReasoningCtx),
			zF("service_tier", zStr().nullish()),
		))),
		zObj(zF("type", zLit("response.failed")), zF("sequence_number", zNum()), zF("response", zObj(
			zF("error", zObj(zF("code", zStr().nullish()), zF("message", zStr())).nullish()),
			zF("incomplete_details", zIncomplete),
			zF("usage", zUsage.nullish()),
			zF("reasoning", zReasoningCtx),
			zF("service_tier", zStr().nullish()),
		))),
		zObj(zF("type", zLit("response.created")), zF("response", zObj(
			zF("id", zStr()), zF("created_at", zNum()), zF("model", zStr()), zF("service_tier", zStr().nullish()),
		))),
		zObj(zF("type", zLit("response.output_item.added")), zF("output_index", zNum()), zF("item", zStreamItemAdded)),
		zObj(zF("type", zLit("response.output_item.done")), zF("output_index", zNum()), zF("item", zStreamItemDone)),
		zObj(zF("type", zLit("response.function_call_arguments.delta")), zF("item_id", zStr()), zF("output_index", zNum()), zF("delta", zStr())),
		zObj(zF("type", zLit("response.custom_tool_call_input.delta")), zF("item_id", zStr()), zF("output_index", zNum()), zF("delta", zStr())),
		zObj(zF("type", zLit("response.image_generation_call.partial_image")), zF("item_id", zStr()), zF("output_index", zNum()), zF("partial_image_b64", zStr())),
		zObj(zF("type", zLit("response.code_interpreter_call_code.delta")), zF("item_id", zStr()), zF("output_index", zNum()), zF("delta", zStr())),
		zObj(zF("type", zLit("response.code_interpreter_call_code.done")), zF("item_id", zStr()), zF("output_index", zNum()), zF("code", zStr())),
		zObj(zF("type", zLit("response.output_text.annotation.added")), zF("annotation", zAnnotation)),
		zObj(zF("type", zLit("response.reasoning_summary_part.added")), zF("item_id", zStr()), zF("summary_index", zNum())),
		zObj(zF("type", zLit("response.reasoning_summary_text.delta")), zF("item_id", zStr()), zF("summary_index", zNum()), zF("delta", zStr())),
		zObj(zF("type", zLit("response.reasoning_summary_part.done")), zF("item_id", zStr()), zF("summary_index", zNum())),
		zObj(zF("type", zLit("response.apply_patch_call_operation_diff.delta")), zF("item_id", zStr()), zF("output_index", zNum()), zF("delta", zStr()), zF("obfuscation", zStr().nullish())),
		zObj(zF("type", zLit("response.apply_patch_call_operation_diff.done")), zF("item_id", zStr()), zF("output_index", zNum()), zF("diff", zStr())),
		zObj(zF("type", zLit("error")), zF("sequence_number", zNum()), zF("error", zObj(
			zF("type", zStr()), zF("code", zStr()), zF("message", zStr()), zF("param", zStr().nullish()),
		))),
		zObj(zF("type", zLit("error")), zF("sequence_number", zNum()), zF("code", zStr().nullish()), zF("message", zStr()), zF("param", zStr().nullish())),
	)

	zChunkFallback = zObj(zF("type", zStr())).looseObj()

	zResponse = zObj(
		zF("id", zStr().opt()),
		zF("created_at", zNum().opt()),
		zF("error", zObj(zF("message", zStr()), zF("type", zStr()), zF("param", zStr().nullish()), zF("code", zStr())).nullish()),
		zF("model", zStr().opt()),
		zF("output", zArr(zOr(
			zObj(zF("type", zLit("message")), zF("role", zLit("assistant")), zF("id", zStr()), zF("phase", zPhase),
				zF("content", zArr(zObj(
					zF("type", zLit("output_text")),
					zF("text", zStr()),
					zF("logprobs", zLogprobs.nullish()),
					zF("annotations", zArr(zAnnotation)),
				)))),
			zWebSearchCallDone,
			zFileSearchCallDone,
			zCodeInterpreterCallDone,
			zImageGenerationCallDone,
			zLocalShellCall,
			zObj(zF("type", zLit("function_call")), zF("call_id", zStr()), zF("name", zStr()), zF("arguments", zStr()), zF("id", zStr()), zF("namespace", zStr().nullish())),
			zObj(zF("type", zLit("custom_tool_call")), zF("call_id", zStr()), zF("name", zStr()), zF("input", zStr()), zF("id", zStr())),
			zComputerCall,
			zObj(zF("type", zLit("reasoning")), zF("id", zStr()), zF("encrypted_content", zStr().nullish()),
				zF("summary", zArr(zObj(zF("type", zLit("summary_text")), zF("text", zStr()))))),
			zMcpCall,
			zMcpListTools,
			zMcpApprovalRequest,
			zApplyPatchCall,
			zShellCall,
			zObj(zF("type", zLit("compaction")), zF("id", zStr()), zF("encrypted_content", zStr())),
			zShellCallOutput,
			zToolSearchCall,
			zToolSearchOutput,
		)).opt()),
		zF("service_tier", zStr().nullish()),
		zF("reasoning", zReasoningCtx),
		zF("incomplete_details", zIncomplete),
		zF("usage", zUsage.opt()),
	)

	zErrorData = zObj(zF("error", zObj(
		zF("message", zStr()),
		zF("type", zStr().nullish()),
		zF("param", zAnything().nullish()),
		zF("code", zOr(zStr(), zNum()).nullish()),
	)))
)

// parseChunk mirrors safe-parsing openaiResponsesChunkSchema: a chunk that
// matches no variant but has a string type becomes {type:'unknown_chunk'}.
func parseChunk(raw any) (*jsjson.Object, bool) {
	if v, ok := zParse(zChunk, raw, true); ok {
		return v.(*jsjson.Object), true
	}
	if v, ok := zParse(zChunkFallback, raw, true); ok {
		return jsjson.Obj("type", "unknown_chunk", "message", oStr(v.(*jsjson.Object), "type")), true
	}
	return nil, false
}
