package api

// The artifact panel's routes: Bun script runs (bunApiClient) and the
// presentation preview (workspaceApiClient.getPresentationPreview).

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	"github.com/coder/websocket"
)

// ApBunResult is BunExecutionResult.
type ApBunResult struct {
	Success  bool    `json:"success"`
	Stdout   string  `json:"stdout"`
	Stderr   string  `json:"stderr"`
	ExitCode int     `json:"exitCode"`
	Duration float64 `json:"duration"`
	Error    string  `json:"error,omitempty"`
}

// ApBunSession is BunExecutionSession.
type ApBunSession struct {
	ID     string       `json:"id"`
	Status string       `json:"status"`
	Result *ApBunResult `json:"result,omitempty"`
}

// ApBunExecute starts a run: POST /api/bun/execute.
func (c *Client) ApBunExecute(ctx context.Context, code, language string) (string, error) {
	var out struct {
		ExecutionID string `json:"executionId"`
	}
	err := c.do(ctx, http.MethodPost, "/api/bun/execute", map[string]any{
		"code": code, "language": language, "timeout": 30000, "allowNetwork": true,
	}, &out)
	return out.ExecutionID, err
}

// ApBunExecution is GET /api/bun/executions/:id.
func (c *Client) ApBunExecution(ctx context.Context, id string) (*ApBunSession, error) {
	var out ApBunSession
	if err := c.do(ctx, http.MethodGet, "/api/bun/executions/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ApBunCancel is DELETE /api/bun/executions/:id.
func (c *Client) ApBunCancel(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/bun/executions/"+url.PathEscape(id), nil, nil)
}

// ApBunStream follows /ws/bun/:id: onOut gets stdout/stderr chunks, and it
// returns the exit result. Without the socket it polls the execution, as
// executeWithOutput falls back to.
func (c *Client) ApBunStream(ctx context.Context, id string, onOut func(kind, data string)) (*ApBunResult, error) {
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	conn, _, err := websocket.Dial(dctx, c.WSURL("/ws/bun/"+url.PathEscape(id)), nil)
	cancel()
	if err == nil {
		conn.SetReadLimit(64 << 20)
		defer conn.CloseNow()
		for {
			_, b, rerr := conn.Read(ctx)
			if rerr != nil {
				break
			}
			var msg struct {
				Type string `json:"type"`
				Data string `json:"data"`
			}
			if json.Unmarshal(b, &msg) != nil {
				continue
			}
			switch msg.Type {
			case "stdout", "stderr":
				onOut(msg.Type, msg.Data)
			case "exit":
				var r ApBunResult
				if json.Unmarshal([]byte(msg.Data), &r) == nil {
					conn.Close(websocket.StatusNormalClosure, "")
					return &r, nil
				}
				s, err := c.ApBunExecution(ctx, id)
				if err != nil {
					return nil, err
				}
				return s.Result, nil
			}
		}
	}
	for i := 0; i < 600; i++ {
		s, err := c.ApBunExecution(ctx, id)
		if err != nil {
			return nil, err
		}
		if s.Status != "pending" && s.Status != "running" {
			if s.Result == nil {
				s.Result = &ApBunResult{Error: s.Status}
			}
			return s.Result, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return nil, &Error{Status: 408, Message: "Execution polling timeout"}
}

// ApPresentationPreview is POST /api/presentations/preview: the slides
// rendered as images, as absolute paths on the server.
type ApPresentationPreview struct {
	ImagePaths []string `json:"imagePaths"`
	SlideCount int      `json:"slideCount"`
	Width      float64  `json:"width"`
	Height     float64  `json:"height"`
	CacheHit   bool     `json:"cacheHit"`
}

func (c *Client) ApPresentationPreview(ctx context.Context, workspaceID, filePath string, external bool) (*ApPresentationPreview, error) {
	var out ApPresentationPreview
	body := map[string]any{"filePath": filePath, "isExternal": external}
	if workspaceID != "" {
		body["workspaceId"] = workspaceID
	}
	// The slides render in a worker: 160s, as workspaceApiClient waits.
	hc := *c.HTTP
	hc.Timeout = 160 * time.Second
	slow := &Client{Base: c.Base, HTTP: &hc}
	if err := slow.do(ctx, http.MethodPost, "/api/presentations/preview", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
