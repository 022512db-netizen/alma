package telegrambridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/authbase"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// Media in private chats and in group messages aimed at the bot:
// TelegramBot.handleUpdate's voice, photo (and album), video, document and
// sticker branches (telegram-bot.ts), from the reply photo's download to
// onMessage. Node's handleUpdate runs up to them (the ledger, owner
// learning, the allow list, the group branch) and computes buildReplyContext
// and getForwardPrefix, then posts
//
//	{op:'group-history', call:'media', id, msg, isGroup, replyContext, fwdPrefix, token}
//
// directly (not through the ledger chain: a download must not hold up the
// ledger). Go downloads the files (getFile and the file itself through
// networkFetch's transport, NetForward, named as Node names them), builds
// the text, writes the chat log (chatlog.go), keeps the albums
// (mediaGroupBuffer, 800 ms after the album's last photo) and hands the
// message to the brain's handleMessage, as the `message` op does. Voice
// transcription stays Node's: the brain asks for it (the `transcribe`
// call) as for a voice message Node hands over.
//
// The answer is true when Go took the message. Before any effect Go
// checks the message's shape (each field Node reads is what Telegram
// sends: a string, an array of objects), and the downloads run before the
// answer; anything else, or a transport Go does not port, answers false
// and Node runs its own branch (fall back, never diverge).
//
// ALMA_NODE_TG_MEDIA=1 (Go's env) keeps the branches in Node; so does
// any earlier slice's switch (the sticker branch indexes the set, which is
// sentiment.go's, and the log is chatlog.go's).

// EnvNodeMedia keeps private and directed media in Node.
const EnvNodeMedia = "ALMA_NODE_TG_MEDIA"

const mediaGroupDebounce = 800 * time.Millisecond

func (s *Service) mediaInGo() bool {
	return s.sentimentInGo() && chatLogInGo() && !nodeKeeps(EnvNodeMedia)
}

// errMediaNode: Node runs the branch itself.
var errMediaNode = errors.New("media: Node's")

type album struct {
	chatID, userID int64
	username       string
	messageID      int64
	caption        string // msg.caption?.trim() (undefined: "")
	fwdPrefix      string
	replyContext   string
	replyPhotoPath string
	imagePaths     []string
	isGroup        bool
	topicID        int64
	timer          *time.Timer
}

type mediaState struct {
	mu     sync.Mutex
	albums map[string]*album
}

// stopMediaLocked drops the albums not flushed yet (b.mu held; the
// albums have their own lock).
func (b *Bot) stopMediaLocked() {
	b.media.mu.Lock()
	defer b.media.mu.Unlock()
	for _, a := range b.media.albums {
		a.timer.Stop()
	}
	b.media.albums = nil
}

// optStr is a field Node reads as a string: absent (ok, ""), a string, or
// not (bad).
func optStr(o any, key string) (string, bool) {
	v, present := getP(o, key)
	if !present {
		return "", true
	}
	s, ok := v.(string)
	return s, ok
}

// fileURL is getFileUrl: "" for no file_path (null in Node).
func (b *Bot) fileURL(ctx context.Context, token, fileID string) (string, error) {
	u := "https://api.telegram.org/bot" + token + "/getFile"
	res, err := providers.NetForward(ctx, b.s.cfg.DB, "POST", authbase.URL(u),
		[]providers.Header{{Name: "content-type", Value: "application/json"}}, jsonx.Marshal(obj("file_id", fileID)))
	if err != nil {
		return "", err
	}
	v, ok := res.JSON()
	if !ok || v == nil {
		return "", errors.New("getFile: not JSON or null") // Node's resp.json() / null.ok throws
	}
	if !jsTruthy(get(v, "ok")) {
		return "", nil
	}
	p := get(v, "result", "file_path")
	if !jsTruthy(p) {
		return "", nil
	}
	return "https://api.telegram.org/file/bot" + token + "/" + jsonx.ToString(p), nil
}

// fetchTo is networkFetch(fileUrl) → arrayBuffer → writeFile(path): the
// body whatever the status, as Node keeps it.
func (b *Bot) fetchTo(ctx context.Context, fileURL, path string) error {
	res, err := providers.NetForward(ctx, b.s.cfg.DB, "GET", authbase.URL(fileURL), nil, nil)
	if err != nil {
		return err
	}
	return os.WriteFile(path, res.Body, 0o666)
}

// grab is getFileUrl + the download to name(fileUrl): the path, "" when
// getFile gave no file. errMediaNode stops the job (Node redoes it).
func (b *Bot) grab(ctx context.Context, token, fileID string, name func(fileURL string) string) (string, error) {
	u, err := b.fileURL(ctx, token, fileID)
	if errors.Is(err, providers.ErrUnportedFetch) {
		return "", errMediaNode
	}
	if err != nil || u == "" {
		return "", err
	}
	p := name(u)
	err = b.fetchTo(ctx, u, p)
	if errors.Is(err, providers.ErrUnportedFetch) {
		return "", errMediaNode
	}
	if err != nil {
		return "", err
	}
	return p, nil
}

func photoExt(fileURL string) string {
	if strings.Contains(fileURL, ".png") {
		return ".png"
	}
	return ".jpg"
}

func msNow() string { return jsonx.FormatNumber(float64(time.Now().UnixMilli())) }

// largestPhotoID is photo[photo.length - 1].file_id when photo is a
// non-empty array whose last element has a string file_id; present is
// photo?.length > 0.
func largestPhotoID(o any) (id string, present, ok bool) {
	v, has := getP(o, "photo")
	if !has || v == nil {
		return "", false, true
	}
	a, isArr := v.([]any)
	if !isArr {
		return "", false, false
	}
	if len(a) == 0 {
		return "", false, true
	}
	id, isStr := get(a[len(a)-1], "file_id").(string)
	return id, true, isStr
}

// isImageName is /\.(jpg|jpeg|png|gif|webp|bmp)$/i (ASCII case folding:
// no u flag).
func isImageName(name string) bool {
	i := strings.LastIndexByte(name, '.')
	if i < 0 {
		return false
	}
	switch strings.ToLower(name[i+1:]) {
	case "jpg", "jpeg", "png", "gif", "webp", "bmp":
		return asciiOnly(name[i+1:])
	}
	return false
}

func asciiOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// replyPhoto is downloadReplyPhoto: always under chats/media; "" for no
// photo or a failed download, errMediaNode for an unported transport.
func (b *Bot) replyPhoto(ctx context.Context, token, home, id string, has bool) (string, error) {
	if !has {
		return "", nil
	}
	replyDir := filepath.Join(home, ".config", "alma", "chats", "media")
	_ = os.MkdirAll(replyDir, 0o755)
	p, err := b.grab(ctx, token, id, func(u string) string {
		return filepath.Join(replyDir, "alma-telegram-reply-photo-"+msNow()+photoExt(u))
	})
	if errors.Is(err, errMediaNode) {
		return "", err
	}
	if err != nil {
		b.logf("Failed to download reply photo: %v", err)
	}
	return p, nil
}

// takeMedia answers the media call: whether Go took the message.
func (b *Bot) takeMedia(body *jsonx.Object) bool {
	err := b.mediaJob(body)
	if errors.Is(err, errMediaNode) {
		b.logf("media handed back to Node")
		return false
	}
	if err == nil {
		b.logf("media taken in Go: message %s", jsonx.ToString(get(body.Val("msg"), "message_id")))
	}
	return err == nil
}

func (b *Bot) mediaJob(body *jsonx.Object) error {
	msg := body.Val("msg")
	token := str(body.Val("token"))
	isGroup, _ := body.Val("isGroup").(bool)
	replyContext, rcOK := optStrNull(body, "replyContext")
	fwdPrefix, fpOK := optStrNull(body, "fwdPrefix")
	from := get(msg, "from")
	userID, uOK := get(from, "id").(float64)
	chatID, cOK := get(msg, "chat", "id").(float64)
	if token == "" || !rcOK || !fpOK || !uOK || !cOK || userID != float64(int64(userID)) || chatID != float64(int64(chatID)) {
		return errMediaNode
	}
	username, ok1 := optStr(from, "username")
	firstName, ok2 := optStr(from, "first_name")
	caption, ok3 := optStr(msg, "caption")
	if !ok1 || !ok2 || !ok3 {
		return errMediaNode
	}
	messageID, mOK := numField(msg, "message_id")
	topicID, tOK := numField(msg, "message_thread_id")
	if !mOK || !tOK {
		return errMediaNode
	}
	replyPhoto, hasReplyPhoto, ok4 := largestPhotoID(get(msg, "reply_to_message"))
	photo, hasPhoto, ok5 := largestPhotoID(msg)
	if !ok4 || !ok5 {
		return errMediaNode
	}
	voiceID, voiceOK := voiceFileID(msg)
	if !voiceOK {
		return errMediaNode
	}
	vid := get(msg, "video")
	if !jsTruthy(vid) {
		vid = get(msg, "video_note")
	}
	var vidID, mime string
	if jsTruthy(vid) {
		var ok bool
		if vidID, ok = get(vid, "file_id").(string); !ok {
			return errMediaNode
		}
		if mime, ok = optStr(get(msg, "video"), "mime_type"); !ok {
			return errMediaNode
		}
	}
	doc := get(msg, "document")
	var docID, docName string
	if jsTruthy(doc) {
		var ok bool
		if docID, ok = get(doc, "file_id").(string); !ok {
			return errMediaNode
		}
		if docName, ok = optStr(doc, "file_name"); !ok {
			return errMediaNode
		}
	}
	st := get(msg, "sticker")
	var stID, stEmoji, stSet string
	if jsTruthy(st) {
		var ok, okE, okS bool
		stID, ok = get(st, "file_id").(string)
		stEmoji, okE = optStr(st, "emoji")
		stSet, okS = optStr(st, "set_name")
		if !ok || !okE || !okS {
			return errMediaNode
		}
	}
	mediaGroup, mgOK := optStr(msg, "media_group_id")
	if !mgOK {
		return errMediaNode
	}
	if voiceID == "" && !hasPhoto && vidID == "" && docID == "" && stID == "" {
		return errMediaNode // not a media message: Node's text branch
	}
	if vidID == "" && jsTruthy(vid) || docID == "" && jsTruthy(doc) {
		return errMediaNode
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return errMediaNode
	}
	kind := "chats"
	if isGroup {
		kind = "groups"
	}
	mediaDir := filepath.Join(home, ".config", "alma", kind, "media")
	_ = os.MkdirAll(mediaDir, 0o755)
	ctx, cancel := context.WithTimeout(b.ctx, 5*time.Minute)
	defer cancel()

	m := inboundMessage{chatID: int64(chatID), userID: int64(userID), username: username, messageID: messageID, topicID: topicID}
	sn := firstName
	if sn == "" {
		sn = username
	}
	if sn == "" {
		sn = jsonx.FormatNumber(userID)
	}
	trimmed := jsonx.TrimJS(caption)
	logLine := func(text string) {
		if isGroup {
			return
		}
		b.s.chatLog(obj("chatId", chatID, "from", sn, "text", text, "isBot", false, "timestamp", float64(nowMS()),
			"messageId", optF(messageID), "userId", userID, "username", nilIfEmpty(username)))
	}
	prefixed := func(t string) string {
		if fwdPrefix != "" {
			t = fwdPrefix + " " + t
		}
		if replyContext != "" {
			t = replyContext + " " + t
		}
		return t
	}

	replyPhotoPath, err := b.replyPhoto(ctx, token, home, replyPhoto, hasReplyPhoto)
	if err != nil {
		return err
	}
	var all []string
	if replyPhotoPath != "" {
		all = append(all, replyPhotoPath)
	}

	switch {
	case voiceID != "":
		logLine("[voice]")
		m.voiceFileID = voiceID
		if len(all) > 0 {
			m.text = or2(replyContext, "User sent a voice message replying to a photo")
			m.imagePaths = all
		} else {
			m.text = replyContext
		}
		b.deliver(m)

	case hasPhoto:
		path, err := b.grab(ctx, token, photo, func(u string) string {
			return mediaDir + "/alma-telegram-photo-" + msNow() + "-" + jsonx.FormatNumber(float64(messageID)) + photoExt(u)
		})
		if errors.Is(err, errMediaNode) {
			return err
		}
		if err != nil {
			b.logf("Failed to download photo: %v", err)
		}
		if mediaGroup != "" && path != "" {
			b.bufferAlbum(mediaGroup, m, trimmed, fwdPrefix, replyContext, replyPhotoPath, path, isGroup)
			return nil
		}
		if path != "" {
			all = append(all, path)
		}
		if all == nil {
			all = []string{}
		}
		if path != "" {
			logLine(jsonx.TrimJS("[photo: " + path + "] " + caption))
		}
		m.text = prefixed(or2(trimmed, "User sent a photo"))
		m.imagePaths = all
		b.deliver(m)

	case vidID != "":
		ext := "mp4"
		if parts := strings.Split(mime, "/"); len(parts) > 1 && parts[1] != "" {
			ext = parts[1]
		}
		path, err := b.grab(ctx, token, vidID, func(string) string {
			return mediaDir + "/alma-telegram-video-" + msNow() + "." + ext
		})
		if errors.Is(err, errMediaNode) {
			return err
		}
		if err != nil {
			b.logf("Failed to download video: %v", err)
		}
		if path == "" {
			b.captionOnly(m, trimmed)
			return nil
		}
		m.text = prefixed(or2(trimmed, "User sent a video")) + "\n\n[Video saved at: " + path + "]\n[System hint: To analyze this video, use `alma video analyze \"" + path + "\" \"your prompt here\"` — this uses Gemini native video understanding. Do NOT use ffmpeg frame extraction.]"
		logLine(jsonx.TrimJS("[video: " + path + "] " + caption))
		b.deliver(m)

	case docID != "":
		name := or2(docName, "file")
		path, err := b.grab(ctx, token, docID, func(string) string {
			return mediaDir + "/alma-telegram-" + msNow() + "-" + name
		})
		if errors.Is(err, errMediaNode) {
			return err
		}
		if err != nil {
			b.logf("Failed to download document: %v", err)
		}
		if path == "" {
			b.captionOnly(m, trimmed)
			return nil
		}
		logLine(jsonx.TrimJS("[file: " + path + "] " + trimmed))
		if isImageName(name) {
			t := or2(trimmed, "User sent an image file")
			if fwdPrefix != "" {
				t = fwdPrefix + " " + t
			}
			m.text, m.imagePaths = t, []string{path}
		} else {
			t := "[User sent a file: " + name + ", saved to: " + path + "]"
			if trimmed != "" {
				t = trimmed + "\n\n" + t
			}
			if fwdPrefix != "" {
				t = fwdPrefix + " " + t
			}
			m.text = t
		}
		b.deliver(m)

	default: // sticker
		ext := "webp"
		if jsTruthy(get(st, "is_video")) {
			ext = "webm"
		} else if jsTruthy(get(st, "is_animated")) {
			ext = "tgs"
		}
		path, err := b.grab(ctx, token, stID, func(string) string {
			return mediaDir + "/alma-telegram-sticker-" + msNow() + "." + ext
		})
		if errors.Is(err, errMediaNode) {
			return err
		}
		emoji, set := or2(stEmoji, "?"), or2(stSet, "unknown")
		info := "User sent a sticker: " + emoji + " (set: " + set + ", file_id: " + stID + ")"
		logText := "[sticker: " + emoji + "]"
		if path != "" {
			info = "User sent a sticker: " + emoji + " (set: " + set + ", file: " + path + ", file_id: " + stID + ")"
			logText = "[sticker: " + emoji + " file:" + path + "]"
		}
		if fwdPrefix != "" {
			info = fwdPrefix + " " + info
		}
		logLine(logText)
		if stSet != "" {
			go b.indexSticker(stSet)
		}
		m.text = info
		if path != "" && ext == "webp" {
			m.imagePaths = []string{path}
		}
		b.deliver(m)
	}
	return nil
}

// captionOnly is the video and document branches' end when nothing was
// saved: the bare trimmed caption, if any.
func (b *Bot) captionOnly(m inboundMessage, trimmed string) {
	if trimmed == "" {
		return
	}
	m.text = trimmed
	b.deliver(m)
}

// bufferAlbum is the photo branch's media_group buffer.
func (b *Bot) bufferAlbum(id string, m inboundMessage, caption, fwdPrefix, replyContext, replyPhotoPath, path string, isGroup bool) {
	b.media.mu.Lock()
	defer b.media.mu.Unlock()
	if b.media.albums == nil {
		b.media.albums = map[string]*album{}
	}
	a := b.media.albums[id]
	if a != nil {
		a.imagePaths = append(a.imagePaths, path)
		if caption != "" && a.caption == "" {
			a.caption = caption
		}
		a.timer.Stop()
	} else {
		a = &album{chatID: m.chatID, userID: m.userID, username: m.username, messageID: m.messageID, caption: caption,
			fwdPrefix: fwdPrefix, replyContext: replyContext, replyPhotoPath: replyPhotoPath, imagePaths: []string{path},
			isGroup: isGroup, topicID: m.topicID}
		b.media.albums[id] = a
	}
	a.timer = time.AfterFunc(mediaGroupDebounce, func() { b.flushAlbum(id, a) })
	b.logf("Buffered photo for media_group %s, count=%d", id, len(a.imagePaths))
}

// flushAlbum is flushMediaGroup.
func (b *Bot) flushAlbum(id string, a *album) {
	b.media.mu.Lock()
	if b.media.albums[id] != a {
		b.media.mu.Unlock()
		return
	}
	delete(b.media.albums, id)
	paths := append([]string(nil), a.imagePaths...)
	b.media.mu.Unlock()

	var all []string
	if a.replyPhotoPath != "" {
		all = append(all, a.replyPhotoPath)
	}
	all = append(all, paths...)
	n := jsonx.FormatNumber(float64(len(paths)))
	caption := or2(a.caption, "User sent "+n+" photos")
	if a.fwdPrefix != "" {
		caption = a.fwdPrefix + " " + caption
	}
	if a.replyContext != "" {
		caption = a.replyContext + " " + caption
	}
	if !a.isGroup {
		from := a.username
		if from == "" {
			from = jsonx.FormatNumber(float64(a.userID))
		}
		b.s.chatLog(obj("chatId", float64(a.chatID), "from", from, "text", jsonx.TrimJS("[album: "+n+" photos] "+a.caption),
			"isBot", false, "timestamp", float64(nowMS()), "messageId", optF(a.messageID), "userId", float64(a.userID), "username", nilIfEmpty(a.username)))
	}
	b.logf("Flushing media_group %s: %d images", id, len(all))
	b.deliver(inboundMessage{chatID: a.chatID, userID: a.userID, text: caption, username: a.username, messageID: a.messageID, imagePaths: all, topicID: a.topicID})
}

// deliver is onMessage: the `message` op's handler, on its own.
func (b *Bot) deliver(m inboundMessage) {
	if b.deliverHook != nil {
		b.deliverHook(m)
		return
	}
	go func() {
		defer func() {
			if p := recover(); p != nil {
				b.logf("message handler panic: %v", p)
			}
		}()
		b.handleMessage(m)
	}()
}

// voiceFileID is msg.voice?.file_id || msg.audio?.file_id; ok is false
// for a truthy one that is not a string.
func voiceFileID(msg any) (string, bool) {
	for _, k := range []string{"voice", "audio"} {
		v := get(msg, k, "file_id")
		if !jsTruthy(v) {
			continue
		}
		s, ok := v.(string)
		return s, ok
	}
	return "", true
}

// optStrNull is a string-or-null argument ("" for null or absent).
func optStrNull(o *jsonx.Object, key string) (string, bool) {
	v := o.Val(key)
	if v == nil {
		return "", true
	}
	s, ok := v.(string)
	return s, ok
}

// numField is an optional integer field (0 absent).
func numField(o any, key string) (int64, bool) {
	v, present := getP(o, key)
	if !present || v == nil {
		return 0, true
	}
	f, ok := v.(float64)
	if !ok || f != float64(int64(f)) {
		return 0, false
	}
	return int64(f), true
}

func or2(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// optF is opt as a JS number (0: undefined).
func optF(n int64) any {
	if n == 0 {
		return nil
	}
	return float64(n)
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
