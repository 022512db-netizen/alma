package api

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

// Prompt Apps (src/types/prompt-app.ts, src/services/promptAppsApiClient.ts):
// the manager, editor, execution history and runner window.

// QwPaPlaceholder is PlaceholderConfig.
type QwPaPlaceholder struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Type         string   `json:"type"` // text textarea select number checkbox date image file
	Label        string   `json:"label"`
	Required     bool     `json:"required"`
	DefaultValue any      `json:"defaultValue,omitempty"`
	Placeholder  string   `json:"placeholder,omitempty"`
	Options      []string `json:"options,omitempty"`
	Accept       string   `json:"accept,omitempty"`
	Multiple     bool     `json:"multiple,omitempty"`
	Min          *float64 `json:"min,omitempty"`
	Max          *float64 `json:"max,omitempty"`
}

// QwPaApp is PromptApp.
type QwPaApp struct {
	ID                 string            `json:"id"`
	Name               string            `json:"name"`
	Description        *string           `json:"description,omitempty"`
	Icon               *string           `json:"icon,omitempty"`
	PromptTemplate     string            `json:"promptTemplate"`
	Placeholders       []QwPaPlaceholder `json:"placeholders"`
	Model              *string           `json:"model,omitempty"`
	Tools              json.RawMessage   `json:"tools,omitempty"` // "__auto__" or a list of tool keys
	ReasoningEffort    *string           `json:"reasoningEffort,omitempty"`
	ExpectsImageResult bool              `json:"expectsImageResult,omitempty"`
	IsIncognito        bool              `json:"isIncognito,omitempty"`
	Enabled            bool              `json:"enabled"`
	Shortcut           *string           `json:"shortcut,omitempty"`
	WindowWidth        *int              `json:"windowWidth,omitempty"`
	WindowHeight       *int              `json:"windowHeight,omitempty"`
	FontSize           *int              `json:"fontSize,omitempty"`
	SortOrder          float64           `json:"sortOrder"`
	CreatedAt          string            `json:"createdAt"`
	UpdatedAt          string            `json:"updatedAt"`
}

// QwPaExecution is PromptAppExecution.
type QwPaExecution struct {
	ID              string         `json:"id"`
	PromptAppID     string         `json:"promptAppId"`
	ThreadID        *string        `json:"threadId,omitempty"`
	InputValues     map[string]any `json:"inputValues"`
	GeneratedPrompt string         `json:"generatedPrompt"`
	AttachmentCount int            `json:"attachmentCount"`
	CreatedAt       string         `json:"createdAt"`
}

// QwPaExecuteResult is POST /api/prompt-apps/:id/execute's answer.
type QwPaExecuteResult struct {
	Execution       QwPaExecution `json:"execution"`
	Thread          Thread        `json:"thread"`
	GeneratedPrompt string        `json:"generatedPrompt"`
}

func qwPaPath(id string) string { return "/api/prompt-apps/" + url.PathEscape(id) }

// QwPaList is GET /api/prompt-apps.
func (c *Client) QwPaList(ctx context.Context) ([]QwPaApp, error) {
	var out []QwPaApp
	return out, c.do(ctx, "GET", "/api/prompt-apps", nil, &out)
}

// QwPaGet is GET /api/prompt-apps/:id.
func (c *Client) QwPaGet(ctx context.Context, id string) (*QwPaApp, error) {
	var out QwPaApp
	if err := c.do(ctx, "GET", qwPaPath(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// QwPaCreate is POST /api/prompt-apps.
func (c *Client) QwPaCreate(ctx context.Context, body map[string]any) (*QwPaApp, error) {
	var out QwPaApp
	if err := c.do(ctx, "POST", "/api/prompt-apps", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// QwPaUpdate is PUT /api/prompt-apps/:id with a partial body.
func (c *Client) QwPaUpdate(ctx context.Context, id string, body map[string]any) (*QwPaApp, error) {
	var out QwPaApp
	if err := c.do(ctx, "PUT", qwPaPath(id), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// QwPaDelete is DELETE /api/prompt-apps/:id.
func (c *Client) QwPaDelete(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", qwPaPath(id), nil, nil)
}

// QwPaReorder is PUT /api/prompt-apps/reorder.
func (c *Client) QwPaReorder(ctx context.Context, ids []string) error {
	return c.do(ctx, "PUT", "/api/prompt-apps/reorder", map[string]any{"orderedIds": ids}, nil)
}

// QwPaSaveWindowSize is updatePromptAppWindowSize: PUT with the runner
// window's size.
func (c *Client) QwPaSaveWindowSize(ctx context.Context, id string, w, h int) error {
	return c.do(ctx, "PUT", qwPaPath(id), map[string]any{"windowWidth": w, "windowHeight": h}, nil)
}

// QwPaExecutions is GET /api/prompt-apps/:id/executions.
func (c *Client) QwPaExecutions(ctx context.Context, id string, limit int) ([]QwPaExecution, error) {
	p := qwPaPath(id) + "/executions"
	if limit > 0 {
		p += "?limit=" + strconv.Itoa(limit)
	}
	var out []QwPaExecution
	return out, c.do(ctx, "GET", p, nil, &out)
}

// QwPaExecute is POST /api/prompt-apps/:id/execute: it records the
// execution and creates the thread.
func (c *Client) QwPaExecute(ctx context.Context, id string, values map[string]any, attachments int) (*QwPaExecuteResult, error) {
	var out QwPaExecuteResult
	body := map[string]any{"inputValues": values, "attachmentCount": attachments}
	if err := c.do(ctx, "POST", qwPaPath(id)+"/execute", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// QwPaDeleteExecution is DELETE /api/prompt-app-executions/:id.
func (c *Client) QwPaDeleteExecution(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/api/prompt-app-executions/"+url.PathEscape(id), nil, nil)
}
