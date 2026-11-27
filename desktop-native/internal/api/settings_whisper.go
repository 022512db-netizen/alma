package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
)

// WhisperDownload is one model's progress in GET /api/whisper/models.
type WhisperDownload struct {
	Progress float64 `json:"progress"`
	Speed    float64 `json:"speed"`
	ETA      float64 `json:"eta"`
}

// WhisperModels is GET /api/whisper/models.
type WhisperModels struct {
	DownloadedModels  []string                   `json:"downloadedModels"`
	DownloadingModels map[string]WhisperDownload `json:"downloadingModels"`
	// FailedModels is each model's last failed download (a newer server).
	FailedModels map[string]string `json:"failedModels"`
}

// WhisperModels lists the downloaded and downloading Whisper models.
func (c *Client) WhisperModels(ctx context.Context) (*WhisperModels, error) {
	var out WhisperModels
	if err := c.do(ctx, "GET", "/api/whisper/models", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// WhisperDownloadModel starts downloading a model; its error is the
// response's message ("Download failed" without one).
func (c *Client) WhisperDownloadModel(ctx context.Context, id string) error {
	err := c.do(ctx, "POST", "/api/whisper/models/"+url.PathEscape(id)+"/download", nil, nil)
	var e *Error
	if errors.As(err, &e) {
		var m struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal([]byte(e.Message), &m)
		if m.Message == "" {
			m.Message = "Download failed"
		}
		return errors.New(m.Message)
	}
	return err
}

// WhisperDeleteModel deletes a downloaded model.
func (c *Client) WhisperDeleteModel(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/api/whisper/models/"+url.PathEscape(id), nil, nil)
}
