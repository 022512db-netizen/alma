package hermes

import "github.com/yetone/alma/server-go/ai/jsjson"

// Tool is the slice of an AI SDK function tool the Hermes parser reads: its
// name and its decoded JSON input schema (jsjson representation; boolean
// schemas allowed). InputSchema is jsjson.Undefined when the tool has none.
type Tool struct {
	Name        string
	InputSchema any
}

// findTool is `tools.find((t) => t.name === name)`.
func findTool(tools []Tool, name string) (Tool, bool) {
	for _, t := range tools {
		if t.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

// toolInputSchema is `tools.find((t) => t.name === name)?.inputSchema`.
func toolInputSchema(tools []Tool, name string) any {
	if t, ok := findTool(tools, name); ok {
		return t.InputSchema
	}
	return jsjson.Undefined
}
