package teamhost

// go-bridge(teamhost-submit): the writes of a member's accepted submission
// that Team Alma does not answer, in Go.
//
// After submitChecks, TeamCore.submit decides (decideTeamAlma), audits
// `channel.submit`, moves the inline images to the gallery cache and, when
// the verdict is "no answer", appends the row (appendTeamMessage:
// addMessage under the activePath's tail, then message_added). That branch
// is Go's now:
//
//   - the verdict: @alma / askTeamAlma / a topic, the organizer, silent mode
//     and the hourly rate counts over `alma.answer` audit rows;
//   - the images: inline-<sha256[:16]>.<ext> in gallery_cache (kept when it
//     exists), the part's url becoming http://localhost:<port>/api/gallery/cache/<name>;
//   - ONE transaction: the audit row and msgtree's insert (parent and depth
//     from the activePath, the chronology merge, updated_at, the path
//     append), refused while the thread is generating;
//   - Node then indexes the row and broadcasts message_added (team-host-rt
//     `submit-added`), answering once the fan-out reached Go's member
//     sockets, as its own submit op did.
//
// Everything else goes to Node's `submit` op as before, with nothing
// written here: a verdict that answers (Node's audit `alma.answer`, the
// steer or the Team Alma turn), a thread busy in Go or in Node, an image
// type outside AttachmentImageExtensions or base64 Go's strict decoder
// rejects, a time zone Intl would rename or reject (canonicalZones), a
// topic or text JS lower-cases differently, a cut that would split a
// surrogate pair, a missing thread, and ALMA_NODE_TEAMHOST_SUBMIT=1.
//
// Not reproduced: persistInlineDataUrlToCache's memo (two images that agree
// in length and their first and last 64 characters share the first one's
// file in Node); Go writes each image's own file (as rowimages.go does).

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/msgtree"
	"github.com/yetone/alma/server-go/internal/recovery"
	"github.com/yetone/alma/server-go/internal/team"
	"github.com/yetone/alma/server-go/internal/tzcanon"
)

// SubmitWritesEnv sends every accepted submission to Node's submit op.
const SubmitWritesEnv = "ALMA_NODE_TEAMHOST_SUBMIT"

const organizerID = "organizer" // service.ts ORGANIZER_ID

// submitWritesInGo: switched on and wired (the thread write gate, the
// gallery cache and the public port for its URLs).
func (rt *Runtime) submitWritesInGo() bool {
	return os.Getenv(SubmitWritesEnv) != "1" && rt.cfg.BeginWrite != nil && rt.cfg.DataDir != "" && rt.cfg.PublicPort > 0
}

// teamImageExt is AttachmentImageExtensions (server.ts).
var teamImageExt = map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/jpg": "jpg", "image/webp": "webp", "image/gif": "gif"}

// mentionPrefix is the class before @alma in /(^|[\s(（,，:：])@alma\b/i.
func mentionPrefix(r rune) bool {
	switch r {
	case '(', '（', ',', '，', ':', '：':
		return true
	}
	return jsonx.IsJSSpace(r)
}

func asciiWord(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// mentionsTeamAlma is service.ts mentionsTeamAlma. Without the u flag, /i
// folds only ASCII here ("alma" has no non-ASCII case partner).
func mentionsTeamAlma(text string) bool {
	for i := 0; i+5 <= len(text); i++ {
		if text[i] != '@' || !strings.EqualFold(text[i+1:i+5], "alma") {
			continue
		}
		if i > 0 {
			r, _ := utf8.DecodeLastRuneInString(text[:i])
			if !mentionPrefix(r) {
				continue
			}
		}
		if i+5 < len(text) && asciiWord(text[i+5]) {
			continue
		}
		return true
	}
	return false
}

// verdict is decideTeamAlma: answer, its reason; ok=false where Go would
// not decide the way Node does (JS lower-casing).
func (rt *Runtime) verdict(ctx context.Context, db *sql.DB, text string, ask bool, memberID, threadID string) (answer bool, reason string, ok bool, err error) {
	policy, err := rt.readPolicy(ctx)
	if err != nil {
		return false, "", false, err
	}
	mode, _ := policy.Val("mode").(string)
	switch {
	case ask:
		reason = "asked"
	case mentionsTeamAlma(text):
		reason = "mention"
	case mode == "topics":
		hay, ok := jsLower(text)
		if !ok {
			return false, "", false, nil
		}
		topics, _ := policy.Val("topics").([]any)
		for _, t := range topics {
			s, _ := t.(string)
			lt, ok := jsLower(s)
			if !ok {
				return false, "", false, nil
			}
			if s != "" && strings.Contains(hay, lt) {
				reason = "topic"
				break
			}
		}
	}
	if reason == "" {
		return false, "not_addressed", true, nil
	}
	if memberID == organizerID {
		return true, reason, true, nil
	}
	if mode == "silent" {
		return false, "silent", true, nil
	}
	rate, _ := jsonx.AsObject(policy.Val("rate"))
	since := time.Now().Add(-time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")
	if rate != nil {
		if limit, isNum := rate.Val("perMember").(float64); isNum {
			var n float64
			if err := db.QueryRowContext(ctx, `SELECT COUNT(*) AS n FROM team_audit WHERE action = 'alma.answer' AND ts > ? AND json_extract(detail, '$.memberId') = ?`,
				since, memberID).Scan(&n); err != nil {
				return false, "", false, err
			}
			if n >= limit {
				return false, "rate_member", true, nil
			}
		}
		if limit, isNum := rate.Val("perChannel").(float64); isNum {
			var n float64
			if err := db.QueryRowContext(ctx, `SELECT COUNT(*) AS n FROM team_audit
             WHERE action = 'alma.answer' AND ts > ? AND json_extract(detail, '$.threadId') = ? AND json_extract(detail, '$.memberId') != ?`,
				since, threadID, organizerID).Scan(&n); err != nil {
				return false, "", false, err
			}
			if n >= limit {
				return false, "rate_channel", true, nil
			}
		}
	}
	return true, reason, true, nil
}

// teamPart is one checked file of the body (checkFiles' output).
type teamPart struct {
	url, mediaType string
	filename       *string
}

// persistTeamImage is persistInlineDataUrlToCache for a checked data: URL;
// ok=false where Node's result may differ.
func (rt *Runtime) persistTeamImage(url, mediaType string) (string, bool) {
	ext, ok := teamImageExt[mediaType]
	if !ok {
		return "", false
	}
	const marker = ";base64,"
	i := strings.Index(url, marker)
	if i < 0 {
		return "", false
	}
	buf, err := base64.StdEncoding.Strict().DecodeString(url[i+len(marker):])
	if err != nil {
		return "", false
	}
	sum := sha256.Sum256(buf)
	name := "inline-" + hex.EncodeToString(sum[:])[:16] + "." + ext
	dir := filepath.Join(rt.cfg.DataDir, "gallery_cache")
	file := filepath.Join(dir, name)
	if _, err := os.Stat(file); err != nil {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", false
		}
		f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			_, werr := f.Write(buf)
			cerr := f.Close()
			if werr != nil || cerr != nil {
				_ = os.Remove(file)
				return "", false
			}
		} else if !errors.Is(err, os.ErrExist) {
			return "", false
		}
	}
	return "http://localhost:" + strconv.Itoa(rt.cfg.PublicPort) + "/api/gallery/cache/" + name, true
}

// submitWrite writes an accepted submission that Team Alma does not answer
// (see the file comment). done=false: nothing was written, Node's submit op
// takes it.
func (l *listener) submitWrite(w http.ResponseWriter, r *http.Request, id, memberID string, author *jsonx.Object, b *jsonx.Object) bool {
	rt := l.rt
	if !rt.submitWritesInGo() {
		return false
	}
	ctx := r.Context()
	db, err := rt.db()
	if err != nil {
		return false
	}
	text := ""
	switch t := b.Val("text").(type) {
	case nil:
	case string:
		text = jsonx.TrimJS(t)
	default:
		return false
	}
	answer, reason, ok, err := rt.verdict(ctx, db, text, b.Val("askTeamAlma") == true, memberID, id)
	if err != nil || !ok || answer {
		return false
	}
	// checkFiles' output (submitChecks accepted every part).
	var files []teamPart
	if arr, isArr := b.Val("files").([]any); isArr {
		for _, f := range arr {
			o, _ := jsonx.AsObject(f)
			u, _ := o.Val("url").(string)
			mt, _ := o.Val("mediaType").(string)
			lower, ok := jsLower(mt)
			if !ok {
				return false
			}
			p := teamPart{url: u, mediaType: lower}
			if fn, isStr := o.Val("filename").(string); isStr {
				cut, ok := team.JSSlice(fn, 120)
				if !ok {
					return false
				}
				p.filename = &cut
			}
			files = append(files, p)
		}
	}
	// messageOriginMetadata's sentAtTimeZone: validMessageTimeZone of
	// timeZone.slice(0, 100), 'unknown' without one.
	zone := "unknown"
	if tz, isStr := b.Val("timeZone").(string); isStr && tz != "" {
		if !tzcanon.Canonical(tz) {
			return false // Intl renames or rejects it: Node's
		}
		zone = tz
	}
	quote := ""
	if q, isStr := b.Val("quote").(string); isStr {
		quote = jsonx.TrimJS(q)
	}
	end, ok := rt.cfg.BeginWrite(id)
	if !ok {
		return false // a turn runs in Go: Node appends, as it always did
	}
	defer end()

	// The parts, the images in the gallery cache.
	parts := []any{}
	if text != "" {
		p := jsonx.NewObject()
		p.Set("type", "text")
		p.Set("text", text)
		parts = append(parts, p)
	}
	for _, f := range files {
		url, ok := rt.persistTeamImage(f.url, f.mediaType)
		if !ok {
			return false
		}
		p := jsonx.NewObject()
		p.Set("type", "file")
		p.Set("mediaType", f.mediaType)
		p.Set("url", url)
		if f.filename != nil {
			p.Set("filename", *f.filename)
		}
		parts = append(parts, p)
	}
	uiID := dbrow.NewID()
	msg := jsonx.NewObject()
	msg.Set("id", uiID)
	msg.Set("role", "user")
	msg.Set("parts", parts)
	meta := jsonx.NewObject()
	meta.Set("source", "team")
	meta.Set("teamAuthor", author)
	meta.Set("submittedAt", nowISO())
	if reply := b.Val("replyToSlotId"); truthy(reply) {
		meta.Set("replyToSlotId", reply)
	}
	if quote != "" {
		meta.Set("quote", quote)
	}
	meta.Set("sentAtTimeZone", zone)
	// isUserParticipation: a team post, unless it carries a cron job's or
	// startup recovery's envelope.
	userPart := !recovery.EnvelopeText(text)
	detail := jsonx.NewObject()
	detail.Set("threadId", id)
	detail.Set("chars", float64(utf16Len(text)))
	detail.Set("files", float64(len(files)))
	detail.Set("ask", false)
	detail.Set("reason", reason)

	rowID := id + "--" + uiID
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.ExecContext(ctx, `INSERT INTO team_audit (ts, actor, action, detail) VALUES (?, ?, ?, ?)`,
		nowISO(), memberID, "channel.submit", jsonx.MarshalString(detail)); err != nil {
		return false
	}
	err = msgtree.InsertTx(ctx, tx, msgtree.Request{
		ThreadID:           id,
		Row:                msgtree.Row{ID: rowID, Message: jsonx.MarshalString(msg), Metadata: jsonx.MarshalString(meta), SlotID: rowID},
		AppendToActivePath: true,
		ParentFromPath:     true,
		RequireIdle:        true,
		UserParticipation:  userPart,
		Role:               "user",
	})
	if err != nil {
		log.Printf("[team-host] submit %s: Go deferred the write to Node (%v)", id, err)
		return false
	}
	if err := tx.Commit(); err != nil {
		return false
	}
	log.Printf("[team-host] submit %s: Go wrote row %s (%s)", id, rowID, reason)
	in := jsonx.NewObject()
	in.Set("op", "submit-added")
	in.Set("threadId", id)
	in.Set("messageId", rowID)
	in.Set("userPart", userPart) // G283: Go's own index reads it; Node ignores it
	if _, err := rt.call(context.WithoutCancel(ctx), in); err != nil {
		log.Printf("[team-host] submit %s: Node's index and broadcast of %s did not answer: %v", id, rowID, err)
	}
	if rt.cfg.OnMemberSubmit != nil && text != "" {
		authorName, _ := author.Val("name").(string)
		if authorName == "" {
			authorName = memberID
		}
		go rt.cfg.OnMemberSubmit(context.WithoutCancel(ctx), id, authorName, text)
	}
	out := jsonx.NewObject()
	out.Set("asked", false)
	out.Set("steered", false)
	out.Set("reason", reason)
	sendJSON(w, r, 200, out)
	return true
}
