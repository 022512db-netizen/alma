package ai

import (
	"context"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

var _ = jsjson.Undefined

// ToolExecutionOptions is passed to Execute and the input callbacks.
type ToolExecutionOptions struct {
	ToolCallID string
	Messages   []ModelMessage
	// Ctx is the abort signal of the call.
	Ctx     context.Context
	Context any
}

// ToModelOutputOptions is passed to Tool.ToModelOutput.
type ToModelOutputOptions struct {
	ToolCallID string
	Input      any
	Output     any
}

// Tool is the ai Tool union: Type "" / "function", "dynamic" or "provider".
type Tool struct {
	Type            string
	Title           string
	Description     string
	ProviderOptions provider.ProviderOptions
	Metadata        *jsjson.Object
	InputSchema     *Schema
	Strict          *bool
	InputExamples   []provider.ToolExample

	// provider tools
	ID                 string
	Args               *jsjson.Object
	IsProviderExecuted bool

	// Execute runs the tool; a nil Execute leaves the call to the client.
	Execute          func(input any, opts ToolExecutionOptions) (any, error)
	OnInputStart     func(opts ToolExecutionOptions)
	OnInputDelta     func(delta string, opts ToolExecutionOptions)
	OnInputAvailable func(input any, opts ToolExecutionOptions)
	ToModelOutput    func(opts ToModelOutputOptions) (provider.ToolResultOutput, error)
}

// IsDynamic reports type 'dynamic'.
func (t *Tool) IsDynamic() bool { return t != nil && t.Type == "dynamic" }

// ToolSet maps tool names to tools. Order holds the declaration order
// (JS object key order); names missing from Order follow sorted.
type ToolSet struct {
	Order []string
	Tools map[string]*Tool
}

// NewToolSet builds a tool set from alternating name, *Tool arguments.
func NewToolSet(kv ...any) *ToolSet {
	ts := &ToolSet{Tools: map[string]*Tool{}}
	for i := 0; i+1 < len(kv); i += 2 {
		ts.Add(kv[i].(string), kv[i+1].(*Tool))
	}
	return ts
}

// Add appends a tool.
func (ts *ToolSet) Add(name string, t *Tool) {
	if ts.Tools == nil {
		ts.Tools = map[string]*Tool{}
	}
	if _, ok := ts.Tools[name]; !ok {
		ts.Order = append(ts.Order, name)
	}
	ts.Tools[name] = t
}

// Get returns the named tool (nil if absent or ts is nil).
func (ts *ToolSet) Get(name string) *Tool {
	if ts == nil {
		return nil
	}
	return ts.Tools[name]
}

// Len returns the number of tools.
func (ts *ToolSet) Len() int {
	if ts == nil {
		return 0
	}
	return len(ts.Tools)
}

// Names returns the tool names in declaration order.
func (ts *ToolSet) Names() []string {
	if ts == nil {
		return nil
	}
	out := make([]string, 0, len(ts.Tools))
	seen := map[string]bool{}
	for _, n := range ts.Order {
		if _, ok := ts.Tools[n]; ok && !seen[n] {
			out = append(out, n)
			seen[n] = true
		}
	}
	var rest []string
	for n := range ts.Tools {
		if !seen[n] {
			rest = append(rest, n)
		}
	}
	sortStrings(rest)
	return append(out, rest...)
}

// filterActiveTools mirrors filterActiveTools.
func filterActiveTools(tools *ToolSet, active []string) *ToolSet {
	if tools == nil || active == nil {
		return tools
	}
	allowed := map[string]bool{}
	for _, n := range active {
		allowed[n] = true
	}
	out := &ToolSet{Tools: map[string]*Tool{}}
	for _, n := range tools.Names() {
		if allowed[n] {
			out.Add(n, tools.Tools[n])
		}
	}
	return out
}

// prepareTools mirrors prepareToolsAndToolChoice's tool half.
func prepareTools(tools *ToolSet, toolOrder []string) []provider.Tool {
	if tools.Len() == 0 {
		return nil
	}
	var names []string
	if toolOrder != nil {
		seen := map[string]bool{}
		for _, n := range toolOrder {
			if _, ok := tools.Tools[n]; ok && !seen[n] {
				names = append(names, n)
				seen[n] = true
			}
		}
		var rest []string
		for n := range tools.Tools {
			if !seen[n] {
				rest = append(rest, n)
			}
		}
		sortStrings(rest)
		names = append(names, rest...)
	} else {
		names = tools.Names()
	}
	out := make([]provider.Tool, 0, len(names))
	for _, name := range names {
		t := tools.Tools[name]
		if t.Type == "provider" {
			out = append(out, provider.Tool{Type: "provider", Name: name, ID: t.ID, Args: t.Args})
			continue
		}
		pt := provider.Tool{Type: "function", Name: name, InputSchema: t.InputSchema.JSONSchemaValue(),
			InputExamples: t.InputExamples, ProviderOptions: t.ProviderOptions, Strict: t.Strict}
		if t.Description != "" {
			pt.Description = provider.Str(t.Description)
		}
		out = append(out, pt)
	}
	return out
}

// ToolChoice is the ai tool choice: "auto" | "none" | "required" or a
// specific tool name (Type "tool").
type ToolChoice = provider.ToolChoice

func prepareToolChoice(tc *ToolChoice) *provider.ToolChoice {
	if tc == nil {
		return &provider.ToolChoice{Type: "auto"}
	}
	c := *tc
	return &c
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
