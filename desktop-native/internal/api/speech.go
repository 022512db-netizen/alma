package api

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
)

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

// SpeechTranscript is what POST /api/speech/transcribe answers: the text
// and the language it was heard in ("" when the provider does not say).
type SpeechTranscript struct {
	Text     string `json:"text"`
	Language string `json:"language"`
}

// SpeechTranscribe sends a WAV recording to the cloud speech provider picked
// in Settings → Speech Input (whisper.provider). language is a code, "auto"
// or "" (the settings' whisper.language).
func (c *Client) SpeechTranscribe(ctx context.Context, wav []byte, language string) (*SpeechTranscript, error) {
	path := "/api/speech/transcribe"
	if language != "" {
		path += "?language=" + url.QueryEscape(language)
	}
	var out SpeechTranscript
	if err := c.do(ctx, http.MethodPost, path, rawBody{bytes.NewReader(wav)}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SpeechTest is Settings → Speech Input's Test connection: half a second of
// silence through provider with config (its keys as typed). ok, or the
// provider's error.
func (c *Client) SpeechTest(ctx context.Context, provider string, config map[string]any) (ok bool, msg string, err error) {
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	err = c.do(ctx, http.MethodPost, "/api/speech/test", map[string]any{"provider": provider, "config": config}, &out)
	return out.OK, out.Error, err
}
