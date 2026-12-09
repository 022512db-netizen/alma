package cloudstt

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// ErrDefer: the transcription is Node's (a provider or an input this port
// does not run); nothing was sent to the provider yet.
var ErrDefer = errDefer

// Transcribe is transcribeCloud for the bots' voice notes: nil without a
// speech provider picked and keyed, the language from whisper.language.
func (s *Service) Transcribe(ctx context.Context, audio []byte, mimeType, fileName string) (*Result, error) {
	settings, err := readSettings(s.db())
	if err != nil {
		return nil, ErrDefer
	}
	id, cfg := sttProviderFrom(settings)
	if cfg == nil {
		return nil, nil
	}
	return s.run(ctx, id, cfg, &Request{Audio: audio, MimeType: mimeType, FileName: fileName, Language: requestLanguage(settings, nil)})
}

// TranscribeFile is transcribeCloudFile: the file's type from its
// extension. A file Go cannot read is Node's (its error is).
func (s *Service) TranscribeFile(ctx context.Context, path string) (*Result, error) {
	audio, err := os.ReadFile(path)
	if err != nil {
		return nil, ErrDefer
	}
	name := filepath.Base(path)
	return s.Transcribe(ctx, audio, audioMimeType(name), name)
}

// audioMimeType is index.ts audioMimeType.
func audioMimeType(name string) string {
	ext := strings.ToLower(name)
	if i := strings.LastIndexByte(ext, '.'); i >= 0 {
		ext = ext[i+1:]
	}
	switch ext {
	case "wav":
		return "audio/wav"
	case "mp3":
		return "audio/mpeg"
	case "m4a", "mp4", "aac":
		return "audio/mp4"
	case "webm":
		return "audio/webm"
	case "flac":
		return "audio/flac"
	case "amr":
		return "audio/amr"
	}
	return "audio/ogg"
}
