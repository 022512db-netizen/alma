package tts

import (
	"context"
	"encoding/base64"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/speechtext"
)

// G196: the cloud voice picked in Settings → Read Aloud speaks in Go
// (synthesizeSpeechWav's first step, electron/speech). Node keeps the
// on-device voice: a cloud failure goes to it as cloudFailed, and Node
// logs it and either rethrows it or reads on device, as before.

// ttsMaxChars is textToSpeech's maxChars.
const ttsMaxChars = 4000

// capText is textToSpeech's cut: past 4000 UTF-16 units, the first 4000
// and "...". ok false: the cut splits a surrogate pair, which only Node
// keeps as it is.
func capText(text string) (string, bool) {
	u := utf16.Encode([]rune(text))
	if len(u) <= ttsMaxChars {
		return text, true
	}
	if c := u[ttsMaxChars-1]; c >= 0xD800 && c < 0xDC00 {
		return "", false
	}
	return string(utf16.Decode(u[:ttsMaxChars])) + "...", true
}

// cloudStep is what the cloud voice did with text (already cut).
type cloudStep struct {
	// wav is the voice's audio; nil when it is not Go's or failed.
	wav []byte
	// failed is the voice's error message (Node takes over with it).
	failed string
	// node: the whole call is Node's (no cloud voice in Go).
	node bool
}

// speakCloud runs the cloud voice over text cleaned of markdown; about is
// the message text is part of ("" none), cleaned too, for a derived style.
func (s *Service) speakCloud(ctx context.Context, text, about string) cloudStep {
	if s.Cloud == nil {
		return cloudStep{node: true}
	}
	clean := speechtext.StripMarkdown(text)
	if clean == "" {
		return cloudStep{node: true}
	}
	if about != "" {
		about = speechtext.StripMarkdown(about)
	}
	wav, ok, err := s.Cloud(ctx, clean, about)
	switch {
	case !ok:
		return cloudStep{node: true}
	case err != nil:
		return cloudStep{failed: err.Error()}
	}
	return cloudStep{wav: wav}
}

// withFailure is args with cloudFailed, for Node's fallback.
func withFailure(args *jsonx.Object, failed string) *jsonx.Object {
	if failed == "" {
		return args
	}
	out := args.Clone()
	out.Set("cloudFailed", failed)
	return out
}

// Generate is the bots' textToSpeech: the WAV, or nil when there is no
// voice or it failed (an error only when Node could not be asked).
func (s *Service) Generate(ctx context.Context, text string) ([]byte, error) {
	args := jsonx.NewObject()
	args.Set("text", text)
	if s.getenv("ALMA_TEST_AUTH_BASE") == "" {
		if cut, ok := capText(text); ok {
			step := s.speakCloud(ctx, cut, "")
			if step.wav != nil {
				return step.wav, nil
			}
			if step.failed != "" && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			// G344: the on-device engine, in Go.
			if wav, ok := s.speakLocal(ctx, cut, step); ok {
				return wav, nil
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			args = withFailure(args, step.failed)
		}
	}
	o, err := s.Node(ctx, "generate", args)
	if err != nil {
		return nil, err
	}
	audio, _ := o.Val("audio").(string) // null or {error}: no voice
	return base64.StdEncoding.DecodeString(audio)
}
