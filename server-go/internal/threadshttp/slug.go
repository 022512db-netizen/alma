package threadshttp

// Turn begin S1 (PLAN.md "Turn begin in Go"): the session-workspace slug
// of a thread's first turn (server.ts generateSlugFromUserMessage) is asked
// of the tool model here. Node's prepareTurn POSTs {text} (the trimmed
// hint) to SlugPath and gets {"slug": string|null} — null is Node's null
// (no tool model, a bad answer, a failed or timed-out call: Node slugifies
// locally) — or {"fallback": reason} before anything was sent, and then
// runs its own generateSlugFromUserMessage: the tool model is a plugin
// provider or one toolgen does not build, the text has a lone surrogate,
// the settings could not be read.
//
// Divergence: Node races generateText against 8 s and leaves the losing
// request running (its usage row lands later); Go cancels it.
//
// Kill switch ALMA_NODE_GEN_SLUG=1 (or the lifecycle endgame's
// ALMA_NODE_GEN_OWNER=1, ALMA_NODE_GEN_REGISTRY=1): Go does not hand Node
// SlugEnv, and Node generates the slug itself.

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/embeddings"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/toolgen"
	"github.com/yetone/alma/server-go/internal/toolmodel"
)

const (
	// GroupSlug is turn begin S1's route-group name (go-proxy leaves it in
	// Node).
	GroupSlug = "turn-slug"
	// SlugPath is where Node's prepareTurn asks for a session-workspace slug.
	SlugPath = "/__alma_go/turn/slug"
	// SlugEnv tells the Node child Go generates slugs.
	SlugEnv = "ALMA_GO_SLUG_URL"
)

// SlugEnabled: turn begin S1 is on.
func SlugEnabled() bool {
	return os.Getenv("ALMA_NODE_GEN_SLUG") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// slugTimeout is Node's race against generateText (a var for tests).
var slugTimeout = 8 * time.Second

const slugInstructions = `You name folders. Given a user's chat message, produce a short, descriptive folder name that captures its topic or task.

Rules:
1. Use only lowercase letters (a-z), numbers (0-9), and hyphens (-)
2. No spaces, underscores, or special characters
3. 2-5 words, 3-40 characters, kebab-case
4. If the message is not in English (Chinese, Japanese, etc.), translate the meaning to English first
5. Capture the core topic/intent; ignore conversational filler and greetings
6. It is a folder name, not a sentence — no trailing punctuation

Examples:
- "你会思考吗？" → "can-you-think"
- "帮我写一个 Python 爬虫抓取豆瓣电影" → "douban-movie-scraper"
- "Can you fix the login bug?" → "fix-login-bug"
- "解释一下量子纠缠" → "quantum-entanglement-explainer"
- "写一封辞职信" → "resignation-letter"

Output ONLY the folder name, nothing else.`

// slugLower is String.prototype.toLowerCase as far as sanitizeBranchName can
// tell: only the runes that lower-case to ASCII matter, and U+0130 is the
// one whose JS lower case is two code points (i + U+0307).
func slugLower(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == 'İ' {
			b.WriteString("i̇")
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// sanitizeBranchName is server.ts sanitizeBranchName.
func sanitizeBranchName(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range slugLower(name) {
		if r < utf8.RuneSelf && (r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
			continue
		}
		// .replace(/[^a-z0-9]+/g, '-').replace(/-+/g, '-')
		if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 50 { // ASCII only: UTF-16 units are bytes
		out = out[:50]
	}
	return strings.TrimRight(out, "-")
}

// slugFromAnswer is generateSlugFromUserMessage's reading of the model's
// text: trim, one quote off each end, sanitize; under 2 characters is null.
func slugFromAnswer(text string) (string, bool) {
	t := jsonx.TrimJS(text)
	if strings.HasPrefix(t, `"`) || strings.HasPrefix(t, `'`) {
		t = t[1:]
	}
	if strings.HasSuffix(t, `"`) || strings.HasSuffix(t, `'`) {
		t = t[:len(t)-1]
	}
	s := sanitizeBranchName(t)
	return s, len(s) >= 2
}

var errSlugNode = errors.New("threadshttp: slug is Node's")

// generateSlug is generateSlugFromUserMessage: "" = Node's null;
// errSlugNode = nothing was sent, Node runs its own.
func (s *Service) generateSlug(ctx context.Context, text string) (string, error) {
	db, err := s.db()
	if err != nil || s.Slugs == nil {
		return "", errSlugNode
	}
	res, err := toolmodel.Resolve(db, false)
	if err != nil {
		return "", errSlugNode
	}
	var model string
	switch m := res.Val("model").(type) {
	case string:
		model = m
	case nil:
	default:
		return "", errSlugNode
	}
	if model == "" {
		log.Printf("[SlugGen] No tool model available")
		return "", nil
	}
	pid, mid, ok := embeddings.ParseModelString(model)
	if !ok {
		log.Printf("[SlugGen] Invalid tool model format")
		return "", nil
	}
	lm, err := s.Slugs.Model(ctx, pid, mid, toolgen.Usage{})
	if err != nil {
		return "", errSlugNode
	}
	if lm == nil {
		log.Printf("[SlugGen] Tool model provider not available")
		return "", nil
	}
	tctx, cancel := context.WithTimeout(ctx, slugTimeout)
	defer cancel()
	answer, ok, err := s.Slugs.Text(tctx, pid, mid, slugInstructions, text, toolgen.Usage{MinReasoning: true})
	if err != nil {
		if errors.Is(err, toolgen.ErrNode) {
			return "", errSlugNode
		}
		if tctx.Err() != nil {
			err = errors.New("slug generation timed out")
		}
		log.Printf("[SlugGen] Failed to generate slug: %v", err)
		return "", nil
	}
	if !ok {
		log.Printf("[SlugGen] Tool model provider not available")
		return "", nil
	}
	slug, ok := slugFromAnswer(answer)
	if !ok {
		log.Printf("[SlugGen] Generated slug was invalid or too short")
		return "", nil
	}
	log.Printf("[SlugGen] Generated session-workspace slug: %q from user message (in Go)", slug)
	return slug, nil
}

// ServeSlug answers Node's generateSlugFromUserMessage.
func (s *Service) ServeSlug(w http.ResponseWriter, r *http.Request) {
	o := jsonx.NewObject()
	raw, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil {
		o.Set("fallback", "read")
		httpx.JSON(w, r, 200, o)
		return
	}
	v, err := jsonx.Parse(raw)
	in, ok := jsonx.AsObject(v)
	var text string
	isStr := false
	if err == nil && ok {
		text, isStr = in.Val("text").(string)
	}
	switch {
	case loneSurrogate.Match(raw):
		o.Set("fallback", "surrogate")
	case !isStr:
		o.Set("fallback", "body")
	default:
		// The turn's chat (currentLlmSession in prepareTurn) is the call's x-session-id.
		sid, _ := in.Val("sessionId").(string)
		slug, err := s.generateSlug(toolgen.WithSession(r.Context(), sid), text)
		switch {
		case err != nil:
			o.Set("fallback", "unported")
		case slug == "":
			o.Set("slug", nil)
		default:
			o.Set("slug", slug)
		}
		if err == nil {
			log.Printf("[SlugGen] answered in Go")
		}
	}
	httpx.JSON(w, r, 200, o)
}

// ErrSlugNode is SessionSlug's "nothing was sent, Node names it".
var ErrSlugNode = errSlugNode

// SessionSlug is generateSlugFromUserMessage for a turn Go prepares
// without Node (ctx carries the turn's session): "" is Node's null (the
// caller names the folder chat-<id>); ErrSlugNode when the tool model is
// one only Node can call.
func (s *Service) SessionSlug(ctx context.Context, text string) (string, error) {
	return s.generateSlug(ctx, text)
}
