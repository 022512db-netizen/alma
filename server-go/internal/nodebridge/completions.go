package nodebridge

// go-bridge(completions) B23: POST /api/chat/completions in Go
// (PLAN.md "B23 design"). Node classifies the request and runs
// chatCompletions' message pipeline (electron/go-completions-bridge.ts):
//
//	POST /__alma_go/completions/prepare        <the request body> -> CompletionsPrepareResponse
//	POST /__alma_go/completions/persist-image  {base64, mediaType} -> {url?}

import (
	"context"
	"encoding/json"
)

// CompletionsPrepareResponse is prepareChatCompletion's answer. Kind "node"
// keeps the request in Node (Reason says why).
type CompletionsPrepareResponse struct {
	Kind          string          `json:"kind"`
	Reason        string          `json:"reason,omitempty"`
	Stream        bool            `json:"stream"`
	ProviderID    string          `json:"providerId"`
	ModelID       string          `json:"modelId"`
	Provider      *TurnProvider   `json:"provider"`
	ModelMessages json.RawMessage `json:"modelMessages"`
}

// CompletionsPrepare sends the request body to Node's prepare.
func (c *Client) CompletionsPrepare(ctx context.Context, body json.RawMessage) (*CompletionsPrepareResponse, error) {
	var out CompletionsPrepareResponse
	if err := c.callJSON(ctx, "/__alma_go/completions/prepare", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CompletionsPersistImage is withHostedProviderTools' persistImage for a
// Go-served completion: Node writes the gallery cache file and answers its URL.
func (c *Client) CompletionsPersistImage(ctx context.Context, base64, mediaType string) (string, error) {
	var out struct {
		URL string `json:"url"`
	}
	req := map[string]string{"base64": base64, "mediaType": mediaType}
	if err := c.callJSON(ctx, "/__alma_go/completions/persist-image", req, &out); err != nil {
		return "", err
	}
	return out.URL, nil
}
