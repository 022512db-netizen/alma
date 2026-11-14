package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// go-bridge(b33): what the hooks, bun and herdr rpc routes keep in Node
// (electron/go-b33-bridge.ts; server-go/PLAN.md "B33 design").

// Answer is a client answer Node built: its status and the exact text
// res.json would have sent.
type Answer struct {
	Status int
	Body   string
}

func (c *Client) answer(ctx context.Context, path string, body any) (*Answer, bool, error) {
	v, err := c.callWith(ctx, turnHTTP, path, body)
	if err != nil {
		return nil, false, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, false, fmt.Errorf("nodebridge: %s: bad answer", path)
	}
	if f, ok := o.Val("found").(bool); ok && !f {
		return nil, false, nil
	}
	st, ok1 := o.Val("status").(float64)
	b, ok2 := o.Val("body").(string)
	if !ok1 || !ok2 || st < 100 || st > 999 || st != float64(int(st)) {
		return nil, false, fmt.Errorf("nodebridge: %s: bad answer", path)
	}
	return &Answer{Status: int(st), Body: b}, true, nil
}

// Hooks runs a hooksManager op: "get" (GET /api/hooks), "path", "apply"
// (PUT /api/hooks once Go wrote hooks.json; config is the parsed body's
// config) or "reload".
func (c *Client) Hooks(ctx context.Context, op string, config any) (*Answer, error) {
	switch op {
	case "get", "path", "apply", "reload":
	default:
		return nil, fmt.Errorf("nodebridge: unknown hooks op %q", op)
	}
	b := jsonx.NewObject()
	b.Set("op", op)
	if op == "apply" {
		b.Set("config", config)
	}
	a, _, err := c.answer(ctx, "/__alma_go/hooks", b)
	if a == nil && err == nil {
		err = fmt.Errorf("nodebridge: hooks: bad answer")
	}
	return a, err
}

// BunPath is resolveBunPath(): the bun binary, or "" when there is none.
func (c *Client) BunPath(ctx context.Context) (string, error) {
	v, err := c.call(ctx, "/__alma_go/bun/path", jsonx.NewObject())
	if err != nil {
		return "", err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return "", fmt.Errorf("nodebridge: bun/path: bad answer")
	}
	switch p := o.Val("path").(type) {
	case nil:
		return "", nil
	case string:
		return p, nil
	}
	return "", fmt.Errorf("nodebridge: bun/path: bad answer")
}

// HerdrRPC is POST /api/herdr/rpc's call after its method checks. found is
// false when Node has no herdr service. It has no deadline of its own: the
// hub call may wait minutes, and ctx (the client's request) cancels it.
func (c *Client) HerdrRPC(ctx context.Context, method string, params any, hasParams bool) (a *Answer, found bool, err error) {
	b := jsonx.NewObject()
	b.Set("method", method)
	if hasParams {
		b.Set("params", params)
	}
	return c.answer(ctx, "/__alma_go/herdr/rpc", b)
}

// HerdrPaneCwd is herdr's cwdOf(pane) (B62): the pane's folder in the hub's
// snapshot, "" when the pane has none. found is false when Node has no
// herdr service.
func (c *Client) HerdrPaneCwd(ctx context.Context, pane string) (cwd string, found bool, err error) {
	b := jsonx.NewObject()
	b.Set("pane", pane)
	v, err := c.call(ctx, "/__alma_go/herdr/pane-cwd", b)
	if err != nil {
		return "", false, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return "", false, fmt.Errorf("nodebridge: herdr/pane-cwd: bad answer")
	}
	if f, ok := o.Val("found").(bool); ok && !f {
		return "", false, nil
	}
	switch p := o.Val("cwd").(type) {
	case nil:
		return "", true, nil
	case string:
		return p, true, nil
	}
	return "", false, fmt.Errorf("nodebridge: herdr/pane-cwd: bad answer")
}

// HerdrMutes hands Node's herdr service the mute list Go just wrote (B77),
// so its alerts (mutes.has) see the change. Before the herdr routes are
// registered Node has no service; its HerdrMutes reads the file then.
func (c *Client) HerdrMutes(ctx context.Context, workspaces, tabs []string) error {
	b := jsonx.NewObject()
	b.Set("workspaces", stringsToAny(workspaces))
	b.Set("tabs", stringsToAny(tabs))
	_, err := c.call(ctx, "/__alma_go/herdr/mutes", b)
	return err
}

func stringsToAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

// Handoff runs a handoff op in Node (B78): "questions" and "approvals" list
// what is pending; "answer-question" and "answer-approval" answer requestID
// with response (checked by Go). The answer is the status and exact body
// Node's Response.json sends.
func (c *Client) Handoff(ctx context.Context, op, requestID string, response *jsonx.Object) (*Answer, error) {
	b := jsonx.NewObject()
	b.Set("op", op)
	if response != nil {
		b.Set("requestId", requestID)
		b.Set("response", response)
	}
	a, found, err := c.answer(ctx, "/__alma_go/handoff", b)
	if err == nil && !found {
		err = fmt.Errorf("nodebridge: handoff: not found")
	}
	return a, err
}

// Todos runs one op on Node's per-thread todo map (/__alma_go/todos, B79):
// "get" answers threadID's list; "set" stores todos and broadcasts
// todo_update (electron/go-b79-bridge.ts).
func (c *Client) Todos(ctx context.Context, op string, threadID any, todos []any) ([]any, error) {
	b := jsonx.NewObject()
	b.Set("op", op)
	b.Set("threadId", threadID)
	switch op {
	case "get":
	case "set":
		b.Set("todos", todos)
	default:
		return nil, fmt.Errorf("nodebridge: unknown todos op %q", op)
	}
	v, err := c.call(ctx, "/__alma_go/todos", b)
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: todos: bad answer")
	}
	list, ok := o.Val("todos").([]any)
	if !ok {
		return nil, fmt.Errorf("nodebridge: todos: bad answer")
	}
	return list, nil
}
