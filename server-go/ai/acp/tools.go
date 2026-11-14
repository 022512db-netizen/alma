package acp

import (
	"sync"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// AgentDynamicToolName is ACP_PROVIDER_AGENT_DYNAMIC_TOOL_NAME: the one
// provider tool every agent-side tool call is reported under. Its tool-call
// input is JSON {toolCallId, toolName, args}.
const AgentDynamicToolName = "acp.acp_provider_agent_dynamic_tool"

// ExecuteFunc is a host tool's execute.
type ExecuteFunc = func(input any, opts ai.ToolExecutionOptions) (any, error)

var (
	registryMu sync.RWMutex
	registry   = map[string]ExecuteFunc{}
)

// AcpTools is acpTools(): it remembers each tool's execute by name (a nil
// execute is remembered too, which makes the tool a client tool) and returns
// the set plus the agent dynamic tool.
func AcpTools(tools *ai.ToolSet) *ai.ToolSet {
	out := &ai.ToolSet{Tools: map[string]*ai.Tool{}}
	if tools != nil {
		registryMu.Lock()
		for _, name := range tools.Names() {
			t := tools.Get(name)
			var exec ExecuteFunc
			if t != nil {
				exec = t.Execute
			}
			registry[name] = exec
			out.Add(name, t)
		}
		registryMu.Unlock()
	}
	out.Add(AgentDynamicToolName, DynamicTool())
	return out
}

// DynamicTool is the agent dynamic tool (a provider tool with no input).
func DynamicTool() *ai.Tool {
	return &ai.Tool{
		Type:        "provider",
		ID:          AgentDynamicToolName,
		Args:        jsjson.NewObject(),
		InputSchema: ai.JSONSchema(jsjson.NewObject()),
	}
}

// DynamicToolSet is getACPDynamicTool(): {[AgentDynamicToolName]: tool}.
func DynamicToolSet() *ai.ToolSet {
	return ai.NewToolSet(AgentDynamicToolName, DynamicTool())
}

// GetExecuteByName is getExecuteByName.
func GetExecuteByName(name string) ExecuteFunc {
	registryMu.RLock()
	defer registryMu.RUnlock()
	return registry[name]
}

// HasRegisteredExecute is hasRegisteredExecute.
func HasRegisteredExecute(name string) bool {
	registryMu.RLock()
	defer registryMu.RUnlock()
	_, ok := registry[name]
	return ok
}

// Tool is a host tool the tool proxy exposes to the agent. A nil Execute is
// a client tool: calling it ends the stream (finish "tool-calls").
type Tool struct {
	Name        string
	Description string
	InputSchema any
	Execute     ExecuteFunc
}

// ExtractACPTools is extractACPTools(options.tools) for a call's prepared
// tools: the function tools registered through AcpTools that have a schema.
func ExtractACPTools(tools []provider.Tool) []Tool {
	var out []Tool
	for _, t := range tools {
		if t.Type != "function" || t.InputSchema == nil || !HasRegisteredExecute(t.Name) {
			continue
		}
		desc := ""
		if t.Description != nil {
			desc = *t.Description
		}
		out = append(out, Tool{Name: t.Name, Description: desc, InputSchema: t.InputSchema, Execute: GetExecuteByName(t.Name)})
	}
	return out
}

// ExtractACPToolsFromSet is extractACPTools(tools, false) for a tool set
// (initSession): schemas are converted to JSON schema.
func ExtractACPToolsFromSet(tools *ai.ToolSet) []Tool {
	var out []Tool
	if tools == nil {
		return out
	}
	for _, name := range tools.Names() {
		t := tools.Get(name)
		if t == nil || (t.Type != "" && t.Type != "function") || t.InputSchema == nil || !HasRegisteredExecute(name) {
			continue
		}
		out = append(out, Tool{Name: name, Description: t.Description, InputSchema: t.InputSchema.JSONSchemaValue(), Execute: GetExecuteByName(name)})
	}
	return out
}
