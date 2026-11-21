package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// MemoryReady reports memoryService.isReady() (POST /__alma_go/memory-status,
// go-bridge(memories) in electron/server.ts): the memory service keeps its
// initialization error and rebuild state in Node's memory, and the memory
// reads the Go server serves answer only while it is ready.
func (c *Client) MemoryReady(ctx context.Context) (bool, error) {
	v, err := c.call(ctx, "/__alma_go/memory-status", jsonx.NewObject())
	if err != nil {
		return false, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return false, fmt.Errorf("nodebridge: memory-status: bad answer")
	}
	ready, ok := o.Val("ready").(bool)
	if !ok {
		return false, fmt.Errorf("nodebridge: memory-status: bad answer")
	}
	return ready, nil
}

// MemoryEmbedding is Node's answer to /__alma_go/memory-embedding.
type MemoryEmbedding struct {
	NoProvider bool // getEmbeddingProvider() returned null
	Unusual    bool // the vector is not an array of finite numbers
	// JSON is JSON.stringify(vector), the text Node's SQL would insert;
	// Dims is its length.
	JSON string
	Dims int
	// Failed: generateEmbedding threw. Details is `e?.message || 'Unknown
	// error'` (any JSON value), Text `e instanceof Error ? e.message :
	// String(e)`, Restore `${e?.message ?? String(e)}`.
	Failed  bool
	Details any
	Text    string
	Restore string
}

// MemoryEmbed runs getEmbeddingProvider and generateEmbedding(*text) in
// Node (go-bridge(memories) B9). A nil text only probes for a provider.
// It has no deadline of its own (an embedding call may retry for a while);
// the request's context bounds it.
func (c *Client) MemoryEmbed(ctx context.Context, text *string) (*MemoryEmbedding, error) {
	body := jsonx.NewObject()
	if text != nil {
		body.Set("text", *text)
	}
	v, err := c.callWith(ctx, turnHTTP, "/__alma_go/memory-embedding", body)
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: memory-embedding: bad answer")
	}
	out := &MemoryEmbedding{}
	switch {
	case o.Val("provider") == false:
		out.NoProvider = true
	case o.Val("provider") == true && text == nil:
	case o.Val("unusual") == true:
		out.Unusual = true
	case o.Has("embedding"):
		s, ok1 := o.Val("embedding").(string)
		n, ok2 := o.Val("dims").(float64)
		if !ok1 || !ok2 || text == nil {
			return nil, fmt.Errorf("nodebridge: memory-embedding: bad answer")
		}
		out.JSON, out.Dims = s, int(n)
	case o.Has("error"):
		e, _ := jsonx.AsObject(o.Val("error"))
		if e == nil {
			return nil, fmt.Errorf("nodebridge: memory-embedding: bad answer")
		}
		t, ok1 := e.Val("text").(string)
		r, ok2 := e.Val("restore").(string)
		if !ok1 || !ok2 || !e.Has("details") {
			return nil, fmt.Errorf("nodebridge: memory-embedding: bad answer")
		}
		out.Failed, out.Details, out.Text, out.Restore = true, e.Val("details"), t, r
	default:
		return nil, fmt.Errorf("nodebridge: memory-embedding: bad answer")
	}
	return out, nil
}

// MemoryStatus is memoryService.getStatus()'s Node-side facts: whether
// initialize() ran and its error (null: none).
type MemoryStatus struct {
	Initialized bool
	Error       *string
}

// MemoryState reads /__alma_go/memory-status's initialized and error.
func (c *Client) MemoryState(ctx context.Context) (*MemoryStatus, error) {
	v, err := c.call(ctx, "/__alma_go/memory-status", jsonx.NewObject())
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: memory-status: bad answer")
	}
	init, ok := o.Val("initialized").(bool)
	if !ok {
		return nil, fmt.Errorf("nodebridge: memory-status: bad answer")
	}
	out := &MemoryStatus{Initialized: init}
	switch e := o.Val("error").(type) {
	case nil:
	case string:
		out.Error = &e
	default:
		return nil, fmt.Errorf("nodebridge: memory-status: bad answer")
	}
	return out, nil
}

// MemoryRebuildProgress hands one step of the Go server's embedding rebuild
// to Node (B70): the memory service's state, and the /ws/memory broadcast.
func (c *Client) MemoryRebuildProgress(ctx context.Context, progress *jsonx.Object) error {
	return c.MemoryRebuildState(ctx, progress, true)
}

// MemoryRebuildState hands Node the rebuild progress for its state; with
// broadcast false Node does not send it on /ws/memory (Go does, G9).
func (c *Client) MemoryRebuildState(ctx context.Context, progress *jsonx.Object, broadcast bool) error {
	body := jsonx.NewObject()
	body.Set("progress", progress)
	if !broadcast {
		body.Set("broadcast", false)
	}
	_, err := c.call(ctx, "/__alma_go/memory-rebuild-progress", body)
	return err
}

// MemorySleepMergeResult is Node's answer to a Layer 3 merge of the memory
// sleep cycle (B76) it ran: generateText for a plugin provider, or for a
// tool model only Node's plugin providers decide.
type MemorySleepMergeResult struct {
	NoModel bool // no tool model or provider: the merge is skipped
	Failed  bool // generateText threw; Err is its message
	Err     string
	Text    string
	In, Out *int
}

// MemorySleepMerge runs one Layer 3 merge in Node (POST
// /__alma_go/memory-sleep-node {op: 'merge'}); providerID "" lets Node
// resolve getMemoryToolModel itself.
func (c *Client) MemorySleepMerge(ctx context.Context, providerID, modelID, prompt string) (*MemorySleepMergeResult, error) {
	body := jsonx.NewObject()
	body.Set("op", "merge")
	if providerID != "" {
		body.Set("providerId", providerID)
		body.Set("modelId", modelID)
	}
	body.Set("prompt", prompt)
	v, err := c.callWith(ctx, turnHTTP, "/__alma_go/memory-sleep-node", body)
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: memory-sleep-node: bad answer")
	}
	if o.Val("model") == false {
		return &MemorySleepMergeResult{NoModel: true}, nil
	}
	if e, ok := o.Val("error").(string); ok {
		return &MemorySleepMergeResult{Failed: true, Err: e}, nil
	}
	text, ok := o.Val("text").(string)
	if !ok {
		return nil, fmt.Errorf("nodebridge: memory-sleep-node: bad answer")
	}
	out := &MemorySleepMergeResult{Text: text}
	tokens := func(k string) *int {
		if f, ok := o.Val(k).(float64); ok {
			n := int(f)
			return &n
		}
		return nil
	}
	out.In, out.Out = tokens("inputTokens"), tokens("outputTokens")
	return out, nil
}

// MemorySleepEvent broadcasts one memory-sleep-* progress event on Node's
// /ws/memory (POST /__alma_go/memory-sleep-node {op: 'event'}).
func (c *Client) MemorySleepEvent(ctx context.Context, typ string, data *jsonx.Object) error {
	body := jsonx.NewObject()
	body.Set("op", "event")
	body.Set("type", typ)
	body.Set("data", data)
	_, err := c.call(ctx, "/__alma_go/memory-sleep-node", body)
	return err
}
