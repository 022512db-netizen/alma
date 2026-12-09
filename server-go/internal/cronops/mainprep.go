package cronops

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/personal"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

// ── main-prepare: cronService.ts prepareMainSession ──

// mainPrepare is goCronOp 'main-prepare': a main-session run's prompt (the
// routine, its instructions and the conversation so far, written to a
// snapshot file) and model; {found:false} when the conversation is gone.
func (o *Ops) mainPrepare(ctx context.Context, b *jsonx.Object) (*jsonx.Object, error) {
	db := o.DB()
	if db == nil || o.DataDir == "" {
		return nil, deferWhy("input Go does not read as Node: 1")
	}
	threadID, ok := b.Val("threadId").(string)
	if !ok {
		return nil, deferWhy("input Go does not read as Node: 2") // String(b.threadId) of anything else
	}
	job, ok := jsonx.AsObject(b.Val("job"))
	if !ok {
		return nil, deferWhy("input Go does not read as Node: 3")
	}
	payload, ok := jsonx.AsObject(job.Val("payload"))
	if !ok {
		return nil, deferWhy("input Go does not read as Node: 4") // job.payload.x throws in Node
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, deferWhy("input Go does not read as Node: 5")
	}
	th, err := threadshttp.ReadThreadLive(tx, threadID)
	tx.Rollback()
	if err != nil {
		return nil, deferWhy("reading the thread writes in Node: its lazy activePath repair")
	}
	if th == nil {
		return obj("found", false), nil
	}

	name := job.Val("name")
	raw, ok := firstTruthyString(payload.Val("systemEvent"), payload.Val("agentTurn"))
	if !ok {
		return nil, deferWhy("input Go does not read as Node: 7")
	}
	if raw == "" {
		n, ok := name.(string)
		if !ok {
			return nil, deferWhy("input Go does not read as Node: 8")
		}
		raw = "[CronJob: " + n + "]"
	}
	nameStr, ok := name.(string)
	if !ok {
		return nil, deferWhy("input Go does not read as Node: 9") // `${job.name}` of anything else
	}
	var instructions string
	if dt := payload.Val("deliverTo"); jsonx.Truthy(dt) {
		target, ok := dt.(string)
		if !ok {
			return nil, deferWhy("input Go does not read as Node: 10")
		}
		platform, ok := deliveryPlatform(payload)
		if !ok {
			return nil, deferWhy("input Go does not read as Node: 11") // getDeliveryPlatform throws
		}
		instructions = `[System: This is your scheduled routine "` + nameStr + `". Your ENTIRE response will be sent directly to ` + platform + ` target ` + target + `. Output ONLY the final content — no meta-commentary. If there is NOTHING to report, output EXACTLY "(no output)" and nothing else.]`
	} else {
		instructions = `[System: This is your scheduled routine "` + nameStr + `", running quietly in the background; the user never sees this thread. Do what it asks, silently. Your final reply is posted into your conversation with the user as a message from you, so write exactly that message, in the conversation's language and voice — no meta-commentary, no mention of routines, cron or this thread. If there is nothing worth telling the user right now, reply EXACTLY "(no output)" and nothing else.]`
	}

	messages, _ := th.Val("messages").([]any)
	body, ok := ConversationTranscript(messages)
	if !ok {
		return nil, deferWhy("the conversation may hold a secret to mask") // a credential to mask: Node's masks carry its own secret refs
	}
	lines := []string{raw, "", instructions}
	if body != "" {
		file, err := WriteConversationFile(filepath.Join(o.DataDir, "conversation-snapshots"), threadID, body, time.Now())
		if err != nil {
			// Node then pastes recentConversation in; its write is Node's.
			return nil, deferWhy("the snapshot file could not be written")
		}
		lines = append(lines, "", personal.ConversationFileNote(file, "The conversation so far"))
	}
	// An empty transcript leaves recentConversation empty too: every
	// user/assistant text it keeps is one the transcript keeps.

	var settings *jsonx.Object
	if o.Settings != nil {
		if settings, err = o.Settings(ctx); err != nil {
			return nil, deferWhy("settings unreadable")
		}
	}
	// payload.model || thread.model || settings.chat?.defaultModel, then
	// `?? null`: the last of them as it is when none is truthy.
	var defModel any
	if settings != nil {
		if chat, ok := jsonx.AsObject(settings.Val("chat")); ok {
			defModel = chat.Val("defaultModel")
		}
	}
	model := orJS(payload.Val("model"), th.Val("model"), defModel)
	var ws any
	if w := th.Val("workspaceId"); jsonx.Truthy(w) {
		ws = w
	}
	return obj("found", true, "messageText", strings.Join(lines, "\n"), "model", model, "workspaceId", ws), nil
}

// firstTruthyString is a || b for two payload fields that must be strings
// when truthy; "" when neither is.
func firstTruthyString(vs ...any) (string, bool) {
	for _, v := range vs {
		if !jsonx.Truthy(v) {
			continue
		}
		s, ok := v.(string)
		return s, ok
	}
	return "", true
}

// orJS is a || b || c: the first truthy value, else the last.
func orJS(vs ...any) any {
	for _, v := range vs {
		if jsonx.Truthy(v) {
			return v
		}
	}
	return vs[len(vs)-1]
}

// deliveryPlatform is cronService.ts getDeliveryPlatform; ok=false where
// it throws.
func deliveryPlatform(payload *jsonx.Object) (string, bool) {
	p, has := payload.Get("deliveryPlatform")
	if !has || p == "telegram" {
		return "telegram", true
	}
	if p == "discord" || p == "weixin" {
		return p.(string), true
	}
	return "", false
}

// ── conversationFile.ts ──

const transcriptMax = 400
const snapshotKeep = 7 * 24 * time.Hour

var cronPromptRe = regexp.MustCompile(`^\[System Event - CronJob `)

// ConversationTranscript is conversationTranscript(messages): the user and
// assistant text, oldest first, the last 400 kept. ok=false when a text may
// hold something redactSecrets would mask (Go does not issue Node's secret
// references), so the caller leaves the snapshot to Node.
func ConversationTranscript(messages []any) (string, bool) {
	var blocks []string
	for _, v := range messages {
		m, ok := jsonx.AsObject(v)
		if !ok {
			return "", false // m.message of null throws
		}
		msg, _ := jsonx.AsObject(m.Val("message"))
		if msg == nil {
			continue // m.message?.role is undefined
		}
		role := msg.Val("role")
		if role != "user" && role != "assistant" {
			continue
		}
		text := textOf(msg.Val("parts"))
		if MayHoldSecret(text) {
			return "", false
		}
		if text == "" || cronPromptRe.MatchString(text) {
			continue
		}
		at := ""
		if c := m.Val("createdAt"); jsonx.Truthy(c) {
			s, ok := c.(string)
			if !ok {
				return "", false
			}
			at = " · " + s
		}
		blocks = append(blocks, "## "+role.(string)+at+"\n\n"+text)
	}
	if len(blocks) > transcriptMax {
		blocks = blocks[len(blocks)-transcriptMax:]
	}
	return strings.Join(blocks, "\n\n"), true
}

// textOf is conversationFile.ts textOf: the text parts, trimmed, the empty
// ones dropped, joined by a blank line.
func textOf(parts any) string {
	arr, ok := parts.([]any)
	if !ok {
		return ""
	}
	var out []string
	for _, p := range arr {
		po, ok := jsonx.AsObject(p)
		if !ok || po.Val("type") != "text" {
			continue
		}
		s, ok := po.Val("text").(string)
		if !ok {
			continue
		}
		if s = jsonx.TrimJS(s); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n\n")
}

// WriteConversationFile is writeConversationFile for a non-empty body:
// <dir>/<threadId>-<now>.md, sweeping files older than a week first.
func WriteConversationFile(dir, threadID, body string, now time.Time) (string, error) {
	return WriteConversationFileAs(dir, threadID, "", body, now)
}

// WriteConversationFileAs is WriteConversationFile with its name argument:
// <dir>/<name>.md, or <threadId>-<now>.md for "".
func WriteConversationFileAs(dir, threadID, name, body string, now time.Time) (string, error) {
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return "", err
	}
	nowMS := now.UnixMilli()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		st, err := os.Stat(p) // statSync follows a link
		if err != nil {
			continue
		}
		if float64(nowMS)-float64(st.ModTime().UnixNano())/1e6 <= float64(snapshotKeep.Milliseconds()) {
			continue
		}
		// rmSync(p, {force: true}) unlinks a file or a link and throws on a
		// directory (caught: the sweep goes on).
		if lst, err := os.Lstat(p); err != nil || lst.IsDir() {
			continue
		}
		_ = os.Remove(p)
	}
	if name == "" {
		name = fmt.Sprintf("%s-%d", threadID, nowMS)
	}
	file := filepath.Join(dir, snapshotName(name)+".md")
	content := "# Conversation " + threadID + "\n\nOldest first; the latest message is at the end.\n\n" + body + "\n"
	if err := os.WriteFile(file, []byte(content), 0o666); err != nil {
		return "", err
	}
	return file, nil
}

// snapshotName is name.replace(/[^\w.-]/g, '_'), one '_' per UTF-16 unit.
func snapshotName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '.', r == '-':
			b.WriteRune(r)
		case r > 0xFFFF:
			b.WriteString("__")
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// ── secretRedaction.ts: whether redactSecrets could change a text ──

// jsWS is JavaScript's \s.
const jsWS = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

var secretShapes = []*regexp.Regexp{
	// CREDENTIAL_PATTERNS (ASCII, case-sensitive: the same as Node's).
	regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}`),
	regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{16,}`),
	regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`),
	regexp.MustCompile(`\bsk-proj-[A-Za-z0-9_-]{20,}`),
	regexp.MustCompile(`\bsk-[A-Za-z0-9]{32,}`),
	regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}`),
	regexp.MustCompile(`\bAIza[A-Za-z0-9_-]{30,}`),
	regexp.MustCompile(`\bBSA[A-Za-z0-9_-]{20,}`),
	regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{16,}`),
	regexp.MustCompile(`\bnpm_[A-Za-z0-9]{30,}`),
	regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\bey[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`),
	// KEYED_SECRET_RE and BEARER_RE, loosened to what any match needs (a
	// key name, then : or =): a superset, whatever the value looks like.
	regexp.MustCompile(`(?i)(api[_-]?key|apikey|token|secret|passwd|password)["']?[` + jsWS + `]*[:=]`),
	regexp.MustCompile(`(?i)authorization[` + jsWS + `]*[:=]`),
}

// MayHoldSecret reports whether redactSecrets(text) could differ from
// text. It may say yes where Node masks nothing, never the reverse.
func MayHoldSecret(text string) bool {
	for _, re := range secretShapes {
		if re.MatchString(text) {
			return true
		}
	}
	return false
}
