package api

import (
	"context"
	"net/url"
)

// Prompt is a /prompts:name snippet (shared/types/prompt.ts).
type Prompt struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Content   string `json:"content"`
	SortOrder int    `json:"sortOrder"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// Prompts is GET /api/prompts.
func (c *Client) Prompts(ctx context.Context) ([]Prompt, error) {
	var out []Prompt
	err := c.do(ctx, "GET", "/api/prompts", nil, &out)
	return out, err
}

// CreatePrompt is POST /api/prompts {name, content}.
func (c *Client) CreatePrompt(ctx context.Context, name, content string) (*Prompt, error) {
	var out Prompt
	err := c.do(ctx, "POST", "/api/prompts", map[string]any{"name": name, "content": content}, &out)
	return &out, err
}

// UpdatePrompt is PUT /api/prompts/:id {name, content}.
func (c *Client) UpdatePrompt(ctx context.Context, id, name, content string) (*Prompt, error) {
	var out Prompt
	err := c.do(ctx, "PUT", "/api/prompts/"+url.PathEscape(id), map[string]any{"name": name, "content": content}, &out)
	return &out, err
}

// DeletePrompt is DELETE /api/prompts/:id.
func (c *Client) DeletePrompt(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/api/prompts/"+url.PathEscape(id), nil, nil)
}

// ReorderPrompts is PUT /api/prompts/reorder {orderedIds}.
func (c *Client) ReorderPrompts(ctx context.Context, ids []string) error {
	return c.do(ctx, "PUT", "/api/prompts/reorder", map[string]any{"orderedIds": ids}, nil)
}
