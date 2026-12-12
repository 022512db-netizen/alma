// Package speechcfg reads which cloud speech provider the settings pick
// (electron/speech/index.ts sttProviderFrom): whisper.provider names one of
// deepgram, soniox, dashscope, doubao, mimo, assemblyai, gladia or
// openai-compatible and speechProviders.<id>.apiKey is set (openai-compatible:
// its baseUrl; the key is optional there). The providers themselves run in Node; a Go bot that would transcribe
// a voice note on its own hands the note to Node instead.
package speechcfg

import (
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Providers are the cloud speech-input provider ids (index.ts
// STT_PROVIDER_IDS); Murf only reads aloud, so it is not one.
var Providers = []string{"deepgram", "soniox", "dashscope", "doubao", "mimo", "assemblyai", "gladia", "openai-compatible"}

// CloudSTT is the speech-input provider picked and keyed in settings, or "".
func CloudSTT(settings *jsonx.Object) string {
	if settings == nil {
		return ""
	}
	whisper, _ := settings.Val("whisper").(*jsonx.Object)
	if whisper == nil {
		return ""
	}
	id, _ := whisper.Val("provider").(string)
	known := false
	for _, p := range Providers {
		if p == id {
			known = true
			break
		}
	}
	if !known {
		return ""
	}
	all, _ := settings.Val("speechProviders").(*jsonx.Object)
	if all == nil {
		return ""
	}
	cfg, _ := all.Val(id).(*jsonx.Object)
	if cfg == nil {
		return ""
	}
	field := "apiKey"
	if id == "openai-compatible" {
		field = "baseUrl"
	}
	if v, _ := cfg.Val(field).(string); strings.TrimSpace(v) == "" {
		return ""
	}
	return id
}
