package api

import (
	"context"
	"net/http"
)

// ImageModel is one entry of GET /api/image/models.
type ImageModel struct {
	Value    string `json:"value"`
	Label    string `json:"label"`
	Provider string `json:"provider"`
}

// ImageModels is GET /api/image/models: the image-capable models of the
// configured providers and the one Auto picks.
type ImageModels struct {
	Models    []ImageModel `json:"models"`
	Best      *string      `json:"best"`
	HasGoogle bool         `json:"hasGoogle"`
	Error     string       `json:"error"`
}

// ImageGenModels lists the image generation models (apiClient.getImageModels).
func (c *Client) ImageGenModels(ctx context.Context) (*ImageModels, error) {
	var out ImageModels
	if err := c.do(ctx, http.MethodGet, "/api/image/models", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
