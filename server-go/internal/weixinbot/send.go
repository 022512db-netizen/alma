package weixinbot

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ReadFile is fs.promises.readFile with Node's error text.
func ReadFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		return data, nil
	}
	switch {
	case errors.Is(err, syscall.EISDIR):
		return nil, errors.New("EISDIR: illegal operation on a directory, read")
	case errors.Is(err, fs.ErrNotExist):
		return nil, errors.New("ENOENT: no such file or directory, open '" + path + "'")
	case errors.Is(err, fs.ErrPermission):
		return nil, errors.New("EACCES: permission denied, open '" + path + "'")
	case errors.Is(err, syscall.ENOTDIR):
		return nil, errors.New("ENOTDIR: not a directory, open '" + path + "'")
	}
	return nil, errors.New("UNKNOWN: unknown error, open '" + path + "'")
}

// ── downloads ──

// downloadCdnMedia is downloadCdnMedia: the media's bytes, decrypted; nil
// on any failure.
func (b *Bot) downloadCdnMedia(m *jsonx.Object, hexAesKey string) []byte {
	if !downloadable(m) {
		return nil
	}
	u := strVal(m, "full_url")
	if u == "" {
		u = cdnBaseURL + "/download?encrypted_query_param=" + encodeURIComponent(jsonx.ToString(m.Val("encrypt_query_param")))
	}
	keyB64 := ""
	if hexAesKey != "" {
		raw, _ := hex.DecodeString(hexPrefix(hexAesKey))
		keyB64 = base64.StdEncoding.EncodeToString(raw)
	} else if k := m.Val("aes_key"); jsonx.Truthy(k) {
		keyB64 = jsonx.ToString(k)
	}
	b.logf("[WeixinBot] CDN downloading: %s", prefix(u, 120))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		b.logf("[WeixinBot] CDN error: fetch failed")
		return nil
	}
	res, err := b.client().Do(req)
	if err != nil {
		b.logf("[WeixinBot] CDN error: fetch failed")
		return nil
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	if res.StatusCode < 200 || res.StatusCode > 299 {
		b.logf("[WeixinBot] CDN download failed: %d %s", res.StatusCode, prefix(toWellFormed(data), 200))
		return nil
	}
	if keyB64 == "" {
		return data
	}
	key, err := parseAesKey(keyB64)
	if err != nil {
		b.logf("[WeixinBot] CDN error: %v", err)
		return nil
	}
	out, err := decryptAesEcb(data, key)
	if err != nil {
		b.logf("[WeixinBot] CDN error: %v", err)
		return nil
	}
	return out
}

// hexPrefix is what Buffer.from(s, 'hex') reads: the leading whole hex
// pairs.
func hexPrefix(s string) string {
	n := 0
	for n+1 < len(s) && isHex(s[n]) && isHex(s[n+1]) {
		n += 2
	}
	return s[:n]
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// encodeURIComponent is JS's encodeURIComponent.
func encodeURIComponent(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.IndexByte("-_.!~*'()", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// downloadItem is downloadMediaItem.
func (b *Bot) downloadItem(it *jsonx.Object) *Media {
	switch itemType(it) {
	case itemImage:
		img := sub(it, "image_item")
		if d := b.downloadCdnMedia(sub(img, "media"), strVal(img, "aeskey")); d != nil {
			return &Media{Type: "image", Data: d, MimeType: "image/jpeg"}
		}
	case itemVideo:
		if d := b.downloadCdnMedia(sub(sub(it, "video_item"), "media"), ""); d != nil {
			return &Media{Type: "video", Data: d, MimeType: "video/mp4"}
		}
	case itemFile:
		f := sub(it, "file_item")
		if d := b.downloadCdnMedia(sub(f, "media"), ""); d != nil {
			name := strVal(f, "file_name")
			return &Media{Type: "file", Data: d, MimeType: mimeFromFilename(name), FileName: name}
		}
	case itemVoice:
		if d := b.downloadCdnMedia(sub(sub(it, "voice_item"), "media"), ""); d != nil {
			return &Media{Type: "audio", Data: d, MimeType: "audio/silk"}
		}
	}
	return nil
}

// ── sends ──

// SendReply is sendReply: text (its error returned), then the voice and
// each media file (their errors logged).
func (b *Bot) SendReply(ctx context.Context, user string, r Reply) error {
	if r.Text != "" {
		if err := b.SendText(ctx, user, r.Text); err != nil {
			return err
		}
	}
	if r.Voice != nil {
		if err := b.SendVoice(ctx, user, r.Voice); err != nil {
			b.logf("[WeixinBot] sendVoiceMessage failed: %v", err)
		}
	}
	for _, p := range r.MediaFiles {
		if err := b.SendMedia(ctx, user, p, nil); err != nil {
			b.logf("[WeixinBot] sendMediaMessage failed: %s %v", p, err)
		}
	}
	return nil
}

func textItem(text string) *jsonx.Object {
	return obj("type", itemText, "text_item", obj("text", text))
}

// SendText is sendTextMessage: Markdown stripped; dropped without a login.
func (b *Bot) SendText(ctx context.Context, user, text string) error {
	if b.credentials() == nil {
		return nil
	}
	plain := markdownToPlainText(text)
	b.logf("[WeixinBot] Sending text to %s : %s", user, prefix(plain, 100))
	return b.sendItem(ctx, user, b.contextToken(user), textItem(plain))
}

// SendMedia is sendMediaMessage(user, path, caption): the file through the
// CDN, after its caption (any value; a truthy one is sent as text).
func (b *Bot) SendMedia(ctx context.Context, user, path string, caption any) error {
	if b.credentials() == nil {
		return nil
	}
	tok := b.contextToken(user)
	mime := mimeFromFilename(path)
	name := filepath.Base(path)
	mediaType := 3
	if strings.HasPrefix(mime, "image/") {
		mediaType = 1
	} else if strings.HasPrefix(mime, "video/") {
		mediaType = 2
	}
	b.logf("[WeixinBot] Uploading media: %s type: %d mime: %s", name, mediaType, mime)
	err := func() error {
		up, err := b.uploadToCdn(ctx, path, user, mediaType)
		if err != nil {
			return err
		}
		if jsonx.Truthy(caption) {
			if plain := markdownToPlainText(jsonx.ToString(caption)); jsonx.TrimJS(plain) != "" {
				if err := b.sendItem(ctx, user, tok, textItem(plain)); err != nil {
					return err
				}
			}
		}
		cdn := obj("encrypt_query_param", up.downloadParam, "aes_key", base64.StdEncoding.EncodeToString([]byte(up.aeskey)), "encrypt_type", 1)
		var item *jsonx.Object
		switch mediaType {
		case 1:
			item = obj("type", itemImage, "image_item", obj("media", cdn, "mid_size", up.cipherSize))
		case 2:
			item = obj("type", itemVideo, "video_item", obj("media", cdn, "video_size", up.cipherSize))
		default:
			item = obj("type", itemFile, "file_item", obj("media", cdn, "file_name", name, "len", strconv.Itoa(up.rawSize)))
		}
		if err := b.sendItem(ctx, user, tok, item); err != nil {
			return err
		}
		b.logf("[WeixinBot] Media sent: %s", name)
		return nil
	}()
	if err != nil {
		b.logf("[WeixinBot] sendMediaMessage failed: %v", err)
	}
	return err
}

// FFmpeg is the ffmpeg SendVoice converts with (tests point it elsewhere).
var FFmpeg = "ffmpeg"

// SendVoice is sendVoiceMessage: the audio as an MP3 file (iLink drops
// outbound VOICE items), or as-is (.ogg) without ffmpeg.
func (b *Bot) SendVoice(ctx context.Context, user string, audio []byte) error {
	if b.credentials() == nil {
		return nil
	}
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	in := filepath.Join(os.TempDir(), "alma-voice-in-"+ts)
	mp3 := filepath.Join(os.TempDir(), "alma-voice-"+ts+".mp3")
	if err := os.WriteFile(in, audio, 0o644); err != nil {
		return err
	}
	defer os.Remove(in)
	defer os.Remove(mp3)
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	err := exec.CommandContext(cctx, FFmpeg, "-i", in, "-c:a", "libmp3lame", "-b:a", "128k", "-y", mp3).Run()
	cancel()
	if err == nil {
		if err = b.SendMedia(ctx, user, mp3, nil); err == nil {
			b.logf("[WeixinBot] Voice MP3 sent to %s", user)
			return nil
		}
	}
	ogg := filepath.Join(os.TempDir(), "alma-voice-"+ts+".ogg")
	if err := os.WriteFile(ogg, audio, 0o644); err != nil {
		return err
	}
	defer os.Remove(ogg)
	if err := b.SendMedia(ctx, user, ogg, nil); err != nil {
		return err
	}
	b.logf("[WeixinBot] Voice file sent to %s", user)
	return nil
}

// sendItem is sendMessageItem: one item; what we sent is remembered under
// the client id and the ids the server answers with.
func (b *Bot) sendItem(ctx context.Context, user, contextToken string, item *jsonx.Object) error {
	c := b.credentials()
	if c == nil {
		return nil
	}
	clientID := randomUUID()
	msg := obj(
		"to_user_id", user,
		"from_user_id", "",
		"client_id", clientID,
		"message_type", 2,
		"message_state", 2,
		"context_token", contextToken,
		"item_list", []any{item},
	)
	resp, err := b.apiPost(ctx, c.baseURL, "/ilink/bot/sendmessage", obj("msg", msg, "base_info", baseInfo()), c.botToken)
	if err != nil {
		return err
	}
	if e := weixinSendError(resp); e != "" {
		suffix := ""
		if contextToken == "" {
			suffix = "(no context token)"
		}
		b.logf("[WeixinBot] %s to %s %s", e, user, suffix)
		if staleContextToken(resp) {
			if contextToken != "" {
				// The user's last message's token has expired (a routine's
				// push long after it): WeChat takes a send without one, so
				// drop it and send once more (Discord: 南京最清纯).
				b.forgetContextToken(user, contextToken)
				b.logf("[WeixinBot] Context token for %s expired; sending again without it", user)
				return b.sendItem(ctx, user, "", item)
			}
			e += " — " + expiredHint
		}
		return errors.New(e)
	}
	if itemType(item) == itemText {
		if sent := strVal(sub(item, "text_item"), "text"); sent != "" {
			r, _ := jsonx.AsObject(resp)
			if r == nil {
				r = jsonx.NewObject()
			}
			ids := append([]string{clientID}, idsOf(r)...)
			ids = append(ids, idsOf(sub(r, "msg"))...)
			b.recent.remember(ids, sent)
		}
	}
	return nil
}

type uploaded struct {
	downloadParam string
	aeskey        string // hex
	rawSize       int
	cipherSize    int
}

// uploadToCdn is uploadToCdn: getuploadurl, then the encrypted bytes
// POSTed to the CDN (3 attempts).
func (b *Bot) uploadToCdn(ctx context.Context, path, user string, mediaType int) (*uploaded, error) {
	c := b.credentials()
	if c == nil {
		return nil, errors.New("No credentials")
	}
	plain, err := ReadFile(path)
	if err != nil {
		return nil, err
	}
	sum := md5.Sum(plain)
	cipherSize := (len(plain) + 1 + 15) / 16 * 16
	var fk, key [16]byte
	_, _ = rand.Read(fk[:])
	_, _ = rand.Read(key[:])
	filekey := hex.EncodeToString(fk[:])
	b.logf("[WeixinBot] CDN upload: rawsize= %d cipherSize= %d", len(plain), cipherSize)
	v, err := b.apiPost(ctx, c.baseURL, "/ilink/bot/getuploadurl", obj(
		"filekey", filekey,
		"media_type", mediaType,
		"to_user_id", user,
		"rawsize", len(plain),
		"rawfilemd5", hex.EncodeToString(sum[:]),
		"filesize", cipherSize,
		"no_need_thumb", true,
		"aeskey", hex.EncodeToString(key[:]),
		"base_info", baseInfo(),
	), c.botToken)
	if err != nil {
		return nil, err
	}
	resp, ok := jsonx.AsObject(v)
	if !ok {
		return nil, errors.New("Cannot read properties of null (reading 'upload_full_url')")
	}
	full := ""
	if s, ok := resp.Val("upload_full_url").(string); ok {
		full = jsonx.TrimJS(s)
	}
	param := resp.Val("upload_param")
	if full == "" && !jsonx.Truthy(param) {
		return nil, errors.New("getUploadUrl returned no upload URL")
	}
	ct := encryptAesEcb(plain, key[:])
	cdnURL := full
	if cdnURL == "" {
		cdnURL = cdnBaseURL + "/upload?encrypted_query_param=" + encodeURIComponent(jsonx.ToString(param)) + "&filekey=" + encodeURIComponent(filekey)
	}
	b.logf("[WeixinBot] CDN uploading to: %s", prefix(cdnURL, 120))
	for attempt := 1; attempt <= 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, cdnURL, bytes.NewReader(ct))
		if err != nil {
			return nil, errFetch
		}
		req.Header.Set("Content-Type", "application/octet-stream")
		res, err := b.client().Do(req)
		if err != nil {
			return nil, errFetch
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode >= 400 && res.StatusCode < 500 {
			msg := res.Header.Get("x-error-message")
			if msg == "" {
				msg = toWellFormed(body)
			}
			return nil, fmt.Errorf("CDN upload client error %d: %s", res.StatusCode, msg)
		}
		if res.StatusCode == 200 {
			p := res.Header.Get("x-encrypted-param")
			if p == "" {
				return nil, errors.New("CDN response missing x-encrypted-param header")
			}
			return &uploaded{downloadParam: p, aeskey: hex.EncodeToString(key[:]), rawSize: len(plain), cipherSize: cipherSize}, nil
		}
		b.logf("[WeixinBot] CDN upload attempt %d failed: %d", attempt, res.StatusCode)
	}
	return nil, errors.New("CDN upload failed after 3 attempts")
}

// randomUUID is crypto.randomUUID().
func randomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}
