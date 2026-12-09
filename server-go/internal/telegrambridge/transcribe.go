package telegrambridge

import (
	"bytes"
	"context"
	"errors"
	"mime/multipart"
	"net/textproto"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/authbase"
	"github.com/yetone/alma/server-go/internal/cloudstt"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/speechcfg"
)

// G43: MessageBridge.transcribeVoice (the brain's `transcribe` call) for
// Go's own bot. alma-server has no window, so Node's local whisper never
// answers there (transcribeVoiceLocal needs a renderer to decode the OGG:
// null, then the cloud); Go goes straight to the cloud:
// getFileUrl → a bare fetch of the file (not ok: null) → the settings'
// whisper.enabled === false: null → OpenAI's whisper-1 (verbose_json) with
// getOpenAIApiKey's key, through a bare fetch → {text, language} with the
// language normalized to its ISO 639-1 code. Every failure is null, as
// Node's try/catch makes it. A transport Go does not port: Node's call.

// transcribe answers the brain's `transcribe` call.
func (b *Bot) transcribe(fileID string) (any, error) {
	if b.own == nil || nodeChannel() || b.s.cfg.Settings == nil {
		return b.call("transcribe", obj("fileId", fileID))
	}
	if b.s.cfg.STT == nil && b.cloudSTT() {
		// The cloud speech provider picked in Settings → Speech Input runs in Node.
		return b.call("transcribe", obj("fileId", fileID))
	}
	r, err := b.goTranscribe(fileID)
	if errors.Is(err, providers.ErrUnportedFetch) {
		return b.call("transcribe", obj("fileId", fileID))
	}
	if err != nil {
		b.logf("transcribeVoice error: %v", err)
		return nil, nil
	}
	if r == nil {
		return nil, nil
	}
	return r, nil
}

// cloudSTT reports whether the settings pick a keyed cloud speech provider
// (speechcfg.CloudSTT), which only Node's transcribeVoice speaks to.
func (b *Bot) cloudSTT() bool {
	ctx, cancel := b.opCtx()
	defer cancel()
	st, err := b.s.cfg.Settings(ctx)
	return err == nil && speechcfg.CloudSTT(st) != ""
}

// goTranscribe is transcribeVoice: nil (no error) where Node answers null.
func (b *Bot) goTranscribe(fileID string) (*jsonx.Object, error) {
	ctx, cancel := context.WithTimeout(b.ctx, 5*time.Minute)
	defer cancel()
	u, err := b.fileURL(ctx, b.own.token, fileID)
	if err != nil || u == "" {
		if err == nil {
			b.logf("Failed to get file URL")
		}
		return nil, err
	}
	res, err := providers.BareFetch(ctx, b.s.cfg.DB, "GET", authbase.URL(u), nil, nil)
	if err != nil {
		return nil, err
	}
	if res.Status < 200 || res.Status > 299 {
		return nil, nil
	}
	audio := res.Body

	st, err := b.s.cfg.Settings(ctx)
	if err != nil {
		return nil, err
	}
	if get(st, "whisper", "enabled") == false {
		return nil, nil
	}
	// The cloud speech provider picked in Settings → Speech Input comes
	// first; one this port does not run hands the whole call to Node.
	if b.s.cfg.STT != nil && speechcfg.CloudSTT(st) != "" {
		out, err := b.s.cfg.STT.Transcribe(ctx, audio, "audio/ogg", "voice.ogg")
		switch {
		case errors.Is(err, cloudstt.ErrDefer):
			return nil, providers.ErrUnportedFetch
		case err != nil:
			b.logf("Speech provider failed, falling back: %v", err)
		case out != nil && out.Text != "":
			return out.JSON(), nil
		}
	}
	key := b.openAIKey(ctx)
	if key == "" {
		return nil, nil
	}
	return b.cloudWhisper(ctx, audio, key)
}

// openAIKey is getOpenAIApiKey: of the enabled providers (newest first)
// of type openai with a key that is not "dummy", the first with no base
// URL, else the first ("" for none).
func (b *Bot) openAIKey(ctx context.Context) string {
	db, err := b.db()
	if err != nil {
		return ""
	}
	rows, err := providers.AllRows(ctx, db)
	if err != nil {
		return ""
	}
	first := ""
	for _, p := range rows {
		key, _ := p.Val("apiKey").(string)
		if p.Val("enabled") != true || p.Val("type") != "openai" || key == "" || key == "dummy" {
			continue
		}
		if !jsTruthy(p.Val("baseURL")) {
			return key
		}
		if first == "" {
			first = key
		}
	}
	return first
}

// cloudWhisper is transcribeVoiceCloud: the OGG as voice.ogg to whisper-1
// (groupWhisperURL), verbose_json.
func (b *Bot) cloudWhisper(ctx context.Context, audio []byte, key string) (*jsonx.Object, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="voice.ogg"`)
	h.Set("Content-Type", "audio/ogg")
	part, err := w.CreatePart(h)
	if err != nil {
		return nil, err
	}
	_, _ = part.Write(audio)
	_ = w.WriteField("model", "whisper-1")
	_ = w.WriteField("response_format", "verbose_json")
	_ = w.Close()
	res, err := providers.BareFetch(ctx, b.s.cfg.DB, "POST", groupWhisperURL,
		[]providers.Header{{Name: "Authorization", Value: "Bearer " + key}, {Name: "Content-Type", Value: w.FormDataContentType()}}, buf.Bytes())
	if err != nil {
		return nil, err
	}
	if res.Status < 200 || res.Status > 299 {
		b.logf("Whisper API error: %d %s", res.Status, res.Body)
		return nil, nil
	}
	v, err := jsonx.Parse(res.Body)
	if err != nil {
		return nil, err
	}
	text := get(v, "text")
	if !jsTruthy(text) {
		return nil, nil
	}
	var lang any
	if l := get(v, "language"); jsTruthy(l) {
		s, isStr := l.(string)
		if !isStr {
			return nil, errors.New("language is not a string") // .toLowerCase throws
		}
		lang = normalizeWhisperLanguage(s)
	}
	return obj("text", text, "language", lang), nil
}

// normalizeWhisperLanguage maps Whisper's language name ("chinese") to
// its ISO 639-1 code; a known code stays, anything else is lower-cased.
func normalizeWhisperLanguage(s string) string {
	lower := jsonx.TrimJS(strings.ToLower(s))
	if len(lower) <= 3 && languageNames[lower] != "" {
		return lower
	}
	if c := whisperLanguages[lower]; c != "" {
		return c
	}
	return lower
}

// languageName is getLanguageName: the code's name, else the code.
func languageName(code string) string {
	if n := languageNames[strings.ToLower(code)]; n != "" {
		return n
	}
	return code
}

// languageNames is LANGUAGE_NAMES.
var languageNames = map[string]string{
	"af": "Afrikaans", "ar": "Arabic", "bg": "Bulgarian", "bn": "Bengali", "ca": "Catalan",
	"cs": "Czech", "da": "Danish", "de": "German", "el": "Greek", "en": "English",
	"es": "Spanish", "et": "Estonian", "fi": "Finnish", "fr": "French", "gu": "Gujarati",
	"he": "Hebrew", "hi": "Hindi", "hr": "Croatian", "hu": "Hungarian", "id": "Indonesian",
	"it": "Italian", "ja": "Japanese", "kn": "Kannada", "ko": "Korean", "lt": "Lithuanian",
	"lv": "Latvian", "mk": "Macedonian", "ml": "Malayalam", "mr": "Marathi", "ms": "Malay",
	"nl": "Dutch", "no": "Norwegian", "pl": "Polish", "pt": "Portuguese", "ro": "Romanian",
	"ru": "Russian", "sk": "Slovak", "sl": "Slovenian", "sr": "Serbian", "sv": "Swedish",
	"sw": "Swahili", "ta": "Tamil", "te": "Telugu", "th": "Thai", "tr": "Turkish",
	"uk": "Ukrainian", "ur": "Urdu", "vi": "Vietnamese", "zh": "Chinese",
}

// whisperLanguages is WHISPER_LANGUAGE_MAP.
var whisperLanguages = map[string]string{
	"afrikaans": "af", "arabic": "ar", "armenian": "hy", "azerbaijani": "az", "belarusian": "be",
	"bosnian": "bs", "bulgarian": "bg", "catalan": "ca", "chinese": "zh", "croatian": "hr",
	"czech": "cs", "danish": "da", "dutch": "nl", "english": "en", "estonian": "et",
	"finnish": "fi", "french": "fr", "galician": "gl", "german": "de", "greek": "el",
	"hebrew": "he", "hindi": "hi", "hungarian": "hu", "icelandic": "is", "indonesian": "id",
	"italian": "it", "japanese": "ja", "kannada": "kn", "kazakh": "kk", "korean": "ko",
	"latvian": "lv", "lithuanian": "lt", "macedonian": "mk", "malay": "ms", "marathi": "mr",
	"maori": "mi", "nepali": "ne", "norwegian": "no", "persian": "fa", "polish": "pl",
	"portuguese": "pt", "romanian": "ro", "russian": "ru", "serbian": "sr", "slovak": "sk",
	"slovenian": "sl", "spanish": "es", "swahili": "sw", "swedish": "sv", "tagalog": "tl",
	"tamil": "ta", "thai": "th", "turkish": "tr", "ukrainian": "uk", "urdu": "ur",
	"vietnamese": "vi", "welsh": "cy",
}
