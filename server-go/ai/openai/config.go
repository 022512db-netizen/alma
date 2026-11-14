// Package openai ports @ai-sdk/openai 4.0.15: the Chat Completions model
// (chat*.go) and the Responses model (responses*.go).
package openai

import (
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// Config is OpenAIConfig, shared by the chat and responses models (and by
// the azure package).
type Config struct {
	// Provider is the provider id, e.g. "openai.chat", "azure.responses".
	Provider string
	// URL builds the request URL for path ("/chat/completions", "/responses").
	URL func(modelID, path string) string
	// Headers returns the request headers (may be nil).
	Headers func() map[string]string
	Fetch   providerutils.FetchFunc
	// GenerateID defaults to providerutils.GenerateID.
	GenerateID providerutils.IDGenerator
	// FileIDPrefixes (soft-deprecated in TS) marks string file data that is
	// a file id in the Responses API.
	FileIDPrefixes []string
}
