package api

import "context"

// SpeechStatus is the part of GET /api/whisper/models speech input reads:
// the downloaded models and the folder they are in (ggml-<id>.bin).
type SpeechStatus struct {
	DownloadedModels []string `json:"downloadedModels"`
	ModelsDir        string   `json:"modelsDir"`
}

// SpeechStatus fetches the downloaded Whisper models and their folder.
func (c *Client) SpeechStatus(ctx context.Context) (*SpeechStatus, error) {
	var out SpeechStatus
	if err := c.do(ctx, "GET", "/api/whisper/models", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
