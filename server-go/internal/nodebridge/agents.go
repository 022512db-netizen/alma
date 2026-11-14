package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// go-bridge(b35): taskManager's subagent records (electron/go-b35-bridge.ts).

// AgentTasks is op "list": JSON.stringify of every record without its
// in-memory messages.
func (c *Client) AgentTasks(ctx context.Context) (string, error) {
	b := jsonx.NewObject()
	b.Set("op", "list")
	text, found, err := c.agentTasks(ctx, b)
	if err == nil && !found {
		err = fmt.Errorf("nodebridge: agents tasks: bad answer")
	}
	return text, err
}

// AgentTask is op "get": JSON.stringify of getTask(id), found false when
// there is no such task.
func (c *Client) AgentTask(ctx context.Context, id string) (text string, found bool, err error) {
	b := jsonx.NewObject()
	b.Set("op", "get")
	b.Set("id", id)
	return c.agentTasks(ctx, b)
}

func (c *Client) agentTasks(ctx context.Context, body *jsonx.Object) (string, bool, error) {
	v, err := c.call(ctx, "/__alma_go/agents/tasks", body)
	if err != nil {
		return "", false, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return "", false, fmt.Errorf("nodebridge: agents tasks: bad answer")
	}
	found, ok := o.Val("found").(bool)
	if !ok {
		return "", false, fmt.Errorf("nodebridge: agents tasks: bad answer")
	}
	if !found {
		return "", false, nil
	}
	text, ok := o.Val("text").(string)
	if !ok {
		return "", false, fmt.Errorf("nodebridge: agents tasks: bad answer")
	}
	return text, true, nil
}
