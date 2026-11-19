package telegrambridge

// Slice 5c: the media in group messages (telegram-bot.ts handleUpdate's
// group branch and emitDetected's directed branch).
//
//	{op:'group-history', call:'group-media', id, msg, token}
//	  → {info, audioPath} | null
//
// info is groupMediaInfo, the text handleUpdate appends to the group
// history line; audioPath is the voice/audio file Node's
// transcribeGroupVoice reads (the transcription stays in Node). null hands
// the message back to Node's own downloads.
//
//	{op:'group-history', call:'detected-media', id, msg, senderName, replyContext, token}
//	  → true | false
//
// emitDetected's photo, video and document branches: Go downloads the reply
// photo and the file and hands the turn to handleMessage. false (a voice
// message, a text message, a shape Go does not read the same way) keeps the
// branch in Node.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// EnvNodeGroupMedia keeps the group media in Node.
const EnvNodeGroupMedia = "ALMA_NODE_TG_GROUPMEDIA"

func (s *Service) groupMediaInGo() bool {
	return s.mediaInGo() && !nodeKeeps(EnvNodeGroupMedia)
}

// groupMedia answers group-media: nil hands the message back to Node.
func (b *Bot) groupMedia(body *jsonx.Object) any {
	info, audio, err := b.groupMediaJob(body)
	if err != nil {
		b.logf("group media handed back to Node")
		return nil
	}
	b.logf("group media taken in Go: message %s", jsonx.ToString(get(body.Val("msg"), "message_id")))
	return obj("info", info, "audioPath", nilIfEmpty(audio))
}

// safeName is a file name path.join keeps as one segment in mediaDir.
func safeName(s string) bool {
	return !strings.ContainsAny(s, `/\`) && s != "." && s != ".." && !strings.ContainsRune(s, 0)
}

func (b *Bot) groupMediaJob(body *jsonx.Object) (string, string, error) {
	msg := body.Val("msg")
	token := str(body.Val("token"))
	chatID, cOK := get(msg, "chat", "id").(float64)
	if token == "" || !cOK || chatID != float64(int64(chatID)) {
		return "", "", errMediaNode
	}
	photo, hasPhoto, ok := largestPhotoID(msg)
	if !ok {
		return "", "", errMediaNode
	}
	doc := get(msg, "document")
	var docID, docName string
	if jsTruthy(doc) {
		var ok1, ok2 bool
		docID, ok1 = get(doc, "file_id").(string)
		docName, ok2 = optStr(doc, "file_name")
		if !ok1 || !ok2 || docName != "" && !safeName(docName) {
			return "", "", errMediaNode
		}
	}
	vid := get(msg, "video")
	if !jsTruthy(vid) {
		vid = get(msg, "video_note")
	}
	var vidID, mime string
	if jsTruthy(vid) {
		var ok1, ok2 bool
		vidID, ok1 = get(vid, "file_id").(string)
		mime, ok2 = optStr(get(msg, "video"), "mime_type")
		if !ok1 || !ok2 {
			return "", "", errMediaNode
		}
	}
	voiceID, vOK := voiceFileID(msg)
	if !vOK || voiceID == "" && (jsTruthy(get(msg, "voice")) || jsTruthy(get(msg, "audio"))) {
		return "", "", errMediaNode
	}
	st := get(msg, "sticker")
	var stID, stEmoji, stSet string
	if jsTruthy(st) {
		var ok1, ok2, ok3 bool
		stID, ok1 = get(st, "file_id").(string)
		stEmoji, ok2 = optStr(st, "emoji")
		stSet, ok3 = optStr(st, "set_name")
		if !ok1 || !ok2 || !ok3 {
			return "", "", errMediaNode
		}
	}
	if hasPhoto && photo == "" || jsTruthy(doc) && docID == "" || jsTruthy(vid) && vidID == "" {
		return "", "", errMediaNode
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", errMediaNode
	}
	mediaDir := filepath.Join(home, ".config", "alma", "groups", "media")
	_ = os.MkdirAll(mediaDir, 0o755)
	ctx, cancel := context.WithTimeout(b.ctx, 5*time.Minute)
	defer cancel()
	chat := jsonx.FormatNumber(chatID)
	// grab, with a download error ignored as Node's catch does.
	fetch := func(id string, name func() string) (string, error) {
		p, err := b.grab(ctx, token, id, func(string) string { return filepath.Join(mediaDir, name()) })
		if errors.Is(err, errMediaNode) {
			return "", err
		}
		return p, nil
	}

	var info, audioPath string
	if hasPhoto {
		p, err := fetch(photo, func() string { return chat + "_photo_" + msNow() + ".jpg" })
		if err != nil {
			return "", "", err
		}
		if p != "" {
			info = " [image: " + p + "]"
		}
	}
	if docID != "" {
		p, err := fetch(docID, func() string { return chat + "_doc_" + msNow() + "_" + or2(docName, "file_"+msNow()) })
		if err != nil {
			return "", "", err
		}
		if p != "" {
			info += " [file: " + p + "]"
		}
	}
	if vidID != "" {
		ext := "mp4"
		if parts := strings.Split(mime, "/"); len(parts) > 1 && parts[1] != "" {
			ext = parts[1]
		}
		if !safeName(ext) {
			return "", "", errMediaNode
		}
		p, err := fetch(vidID, func() string { return chat + "_video_" + msNow() + "." + ext })
		if err != nil {
			return "", "", err
		}
		if p != "" {
			info += " [video: " + p + "] [System hint: Use `alma video analyze \"" + p + "\"` for native video understanding, NOT ffmpeg]"
		}
	}
	if voiceID != "" {
		ext := "mp3"
		if jsTruthy(get(msg, "voice")) {
			ext = "ogg"
		}
		p, err := fetch(voiceID, func() string { return chat + "_audio_" + msNow() + "." + ext })
		if err != nil {
			return "", "", err
		}
		if p != "" {
			info += " [audio: " + p + "]"
			audioPath = p
		}
	}
	if jsTruthy(st) {
		ext := "webp"
		if jsTruthy(get(st, "is_video")) {
			ext = "webm"
		} else if jsTruthy(get(st, "is_animated")) {
			ext = "tgs"
		}
		p, err := fetch(stID, func() string { return chat + "_sticker_" + msNow() + "." + ext })
		if err != nil {
			return "", "", err
		}
		tag := " [sticker: " + or2(stEmoji, "?") + " set:" + or2(stSet, "unknown")
		if p != "" {
			tag += " file:" + p
		}
		info += tag + "]"
		if stSet != "" {
			go b.indexSticker(stSet)
		}
	}
	return info, audioPath, nil
}

// takeDetectedMedia answers detected-media: whether Go took the turn.
func (b *Bot) takeDetectedMedia(body *jsonx.Object) bool {
	err := b.detectedMediaJob(body)
	if err != nil {
		if !errors.Is(err, errNotMedia) {
			b.logf("detected media handed back to Node")
		}
		return false
	}
	b.logf("detected media taken in Go: message %s", jsonx.ToString(get(body.Val("msg"), "message_id")))
	return true
}

var errNotMedia = errors.New("not a photo, video or document")

func (b *Bot) detectedMediaJob(body *jsonx.Object) error {
	msg := body.Val("msg")
	token := str(body.Val("token"))
	senderName, snOK := body.Val("senderName").(string)
	replyContext, rcOK := optStrNull(body, "replyContext")
	from := get(msg, "from")
	userID, uOK := get(from, "id").(float64)
	chatID, cOK := get(msg, "chat", "id").(float64)
	if token == "" || !snOK || !rcOK || !uOK || !cOK || userID != float64(int64(userID)) || chatID != float64(int64(chatID)) {
		return errMediaNode
	}
	voiceID, vOK := voiceFileID(msg)
	if !vOK {
		return errMediaNode
	}
	if voiceID != "" {
		return errNotMedia
	}
	photo, hasPhoto, ok := largestPhotoID(msg)
	if !ok || hasPhoto && photo == "" {
		return errMediaNode
	}
	vid := get(msg, "video")
	if !jsTruthy(vid) {
		vid = get(msg, "video_note")
	}
	doc := get(msg, "document")
	if !hasPhoto && !jsTruthy(vid) && !jsTruthy(doc) {
		return errNotMedia
	}
	username, ok1 := optStr(from, "username")
	caption, ok2 := optStr(msg, "caption")
	text, ok3 := optStr(msg, "text")
	messageID, mOK := numField(msg, "message_id")
	topicID, tOK := numField(msg, "message_thread_id")
	if !ok1 || !ok2 || !ok3 || !mOK || !tOK {
		return errMediaNode
	}
	_, hasMID := getP(msg, "message_id")
	if !hasMID {
		return errMediaNode // `[msg:undefined]`
	}
	replyPhoto, hasReplyPhoto, ok4 := largestPhotoID(get(msg, "reply_to_message"))
	if !ok4 || hasReplyPhoto && replyPhoto == "" {
		return errMediaNode
	}
	var vidID, mime, docID, docName string
	switch {
	case hasPhoto:
	case jsTruthy(vid):
		var ok1, ok2 bool
		vidID, ok1 = get(vid, "file_id").(string)
		mime, ok2 = optStr(get(msg, "video"), "mime_type")
		if !ok1 || !ok2 || vidID == "" {
			return errMediaNode
		}
	default:
		var ok1, ok2 bool
		docID, ok1 = get(doc, "file_id").(string)
		docName, ok2 = optStr(doc, "file_name")
		if !ok1 || !ok2 || docID == "" {
			return errMediaNode
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return errMediaNode
	}
	kind := "chats"
	if chatID < 0 {
		kind = "groups"
	}
	mediaDir := filepath.Join(home, ".config", "alma", kind, "media")
	_ = os.MkdirAll(mediaDir, 0o755)
	ctx, cancel := context.WithTimeout(b.ctx, 5*time.Minute)
	defer cancel()

	senderTag := ""
	if username != "" {
		senderTag = " (@" + username + ")"
	}
	senderPrefix := "[From: " + senderName + senderTag + " [id:" + jsonx.FormatNumber(userID) + "] [msg:" + jsonx.FormatNumber(float64(messageID)) + "]]"
	m := inboundMessage{chatID: int64(chatID), userID: int64(userID), username: username, messageID: messageID, topicID: topicID}
	trimmed := jsonx.TrimJS(caption)
	orText := or2(text, caption)

	replyPhotoPath, err := b.replyPhoto(ctx, token, home, replyPhoto, hasReplyPhoto)
	if err != nil {
		return err
	}

	switch {
	case hasPhoto:
		p, err := b.grab(ctx, token, photo, func(u string) string {
			return mediaDir + "/alma-telegram-photo-" + msNow() + photoExt(u)
		})
		if errors.Is(err, errMediaNode) {
			return err
		}
		if err != nil {
			b.logf("Failed to download group photo: %v", err)
		}
		if p == "" {
			m.text = senderPrefix + " " + or2(orText, "[sent a photo but download failed]")
			break
		}
		c := or2(trimmed, "User sent a photo")
		if replyContext != "" {
			c = replyContext + " " + c
		}
		m.text = senderPrefix + " " + c
		if replyPhotoPath != "" {
			m.imagePaths = []string{replyPhotoPath, p}
		} else {
			m.imagePaths = []string{p}
		}

	case vidID != "":
		ext := "mp4"
		if parts := strings.Split(mime, "/"); len(parts) > 1 && parts[1] != "" {
			ext = parts[1]
		}
		p, err := b.grab(ctx, token, vidID, func(string) string {
			return mediaDir + "/alma-telegram-video-" + msNow() + "." + ext
		})
		if errors.Is(err, errMediaNode) {
			return err
		}
		if err != nil {
			b.logf("Failed to download group video: %v", err)
			m.text = senderPrefix + " " + or2(orText, "[sent a video but download failed]")
			break
		}
		if p == "" {
			return nil // Node sends nothing
		}
		m.text = senderPrefix + " " + or2(trimmed, "User sent a video") + "\n\n[Video saved at: " + p + "]"

	default:
		name := or2(docName, "file")
		p, err := b.grab(ctx, token, docID, func(string) string {
			return mediaDir + "/alma-telegram-doc-" + msNow() + "-" + name
		})
		if errors.Is(err, errMediaNode) {
			return err
		}
		if err != nil {
			b.logf("Failed to download group document: %v", err)
			return nil
		}
		if p == "" {
			return nil
		}
		m.text = senderPrefix + " " + or2(trimmed, "User sent a file: "+name) + "\n\n[File saved at: `" + p + "`]"
		if isImageName(p) {
			m.imagePaths = []string{p}
		}
	}
	b.deliver(m)
	return nil
}
