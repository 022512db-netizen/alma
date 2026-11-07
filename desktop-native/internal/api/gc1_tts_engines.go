package api

import (
	"context"
	"encoding/base64"
)

// The Read Aloud voice engines (origin ttsSpeechApiClient.ts, 887d6ad0 +
// bcb55889): CosyVoice on Apple Silicon, sherpa-onnx everywhere.

// TTSEngineInstall is EngineInstallState: an engine being installed.
type TTSEngineInstall struct {
	Phase      string  `json:"phase"` // "runtime" | "download"
	Downloaded float64 `json:"downloaded"`
	Total      float64 `json:"total"`
}

// TTSEngineInfo is SpeechEngineInfo.
type TTSEngineInfo struct {
	ID          string            `json:"id"`
	Installable bool              `json:"installable"`
	Installed   bool              `json:"installed"`
	Installing  *TTSEngineInstall `json:"installing"`
	ApproxBytes float64           `json:"approxBytes"`
	Running     bool              `json:"running"`
}

// TTSEngines is GET /api/tts/speech/engines (SpeechEnginesStatus).
type TTSEngines struct {
	// Supported: Apple Silicon, the MLX engines can run here.
	Supported bool `json:"supported"`
	// Engine is the one the settings ask for (default applied).
	Engine string `json:"engine"`
	// Override is set when ALMA_TTS_ENGINE pins the engine.
	Override *string         `json:"override"`
	Active   string          `json:"active"`
	Engines  []TTSEngineInfo `json:"engines"`
}

func (c *Client) TTSEngines(ctx context.Context) (TTSEngines, error) {
	var s TTSEngines
	err := c.do(ctx, "GET", "/api/tts/speech/engines", nil, &s)
	return s, err
}

// TTSInstallEngine starts installing an engine in the background; progress
// comes as engine-* events.
func (c *Client) TTSInstallEngine(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/api/tts/speech/engines/"+id+"/install", map[string]any{}, nil)
}

func (c *Client) TTSCancelEngineInstall(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/api/tts/speech/engines/"+id+"/cancel", map[string]any{}, nil)
}

func (c *Client) TTSRemoveEngine(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/api/tts/speech/engines/"+id+"/remove", map[string]any{}, nil)
}

// TTSUploadReferenceVoice stores a CosyVoice reference clip and returns
// the path for tts.cosyvoice.refAudioPath.
func (c *Client) TTSUploadReferenceVoice(ctx context.Context, name string, data []byte) (string, error) {
	var out struct {
		Path string `json:"path"`
	}
	err := c.do(ctx, "POST", "/api/tts/speech/reference-voice", map[string]string{"name": name, "data": base64.StdEncoding.EncodeToString(data)}, &out)
	return out.Path, err
}
