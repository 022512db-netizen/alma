package herdr

// A title for the turn an agent just finished or stopped in (turn-title.ts):
// the latest turn of a transcript (the user's last ask and what the agent
// said back), the ask itself as a title, and a model's answer cleaned into
// one and checked against what was said.

import (
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/herdrtranscript"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/titlequotes"
)

const (
	// TurnTitleTimeoutMS is TURN_TITLE_TIMEOUT_MS: how long a notification
	// waits for its title before going out with the terminal's.
	TurnTitleTimeoutMS = 6_000
	turnUserChars      = 1_200
	turnReplyChars     = 800

	latestTurnFirstWant = 60
	latestTurnStepWant  = 256
	latestTurnMaxPages  = 16

	askTitleChars = 40
)

// LatestTurn is turn-title.ts LatestTurn: the user message that began the
// turn (the cache key), the text a model names it from, and what the user
// asked in it, as they wrote it.
type LatestTurn struct {
	ID    string
	Text  string
	Asked string
}

// JS is the turn as Node's object has it.
func (t *LatestTurn) JS() any {
	if t == nil {
		return nil
	}
	return obj("id", t.ID, "text", t.Text, "asked", t.Asked)
}

var almaLeadNote = regexp.MustCompile(`^Lead mode is (on|off) for this conversation`)

func jsWordChar(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// IsAlmaNote is isAlmaNote: a message Alma itself typed into a herdr chat
// for lead mode (lead/hook.ts's on/off note, lead/core.ts's reports).
func IsAlmaNote(text string) bool {
	t := jsonx.TrimJS(text)
	if strings.HasPrefix(t, "<lead-report>") {
		return true
	}
	m := almaLeadNote.FindStringIndex(t)
	// \b after "conversation".
	return m != nil && (m[1] == len(t) || !jsWordChar(t[m[1]]))
}

func hasText(it *herdrtranscript.Item) bool { return jsonx.TrimJS(it.Text) != "" }

func isAsk(it *herdrtranscript.Item) bool { return it.Kind == "user" && hasText(it) }

// clipUTF16 is clip: s cut to n UTF-16 units and marked. A cut inside a
// surrogate pair drops its half (Node keeps a lone one).
func clipUTF16(s string, n int) string {
	if len(utf16.Encode([]rune(s))) <= n {
		return s
	}
	head, _ := utf16Prefix(s, n)
	return head + "…"
}

func turnText(asked, reply string) string {
	text := "User: " + clipUTF16(asked, turnUserChars)
	if reply != "" {
		text += "\n\nAgent: " + clipUTF16(reply, turnReplyChars)
	}
	return text
}

// LatestTurnOf is latestTurn: the latest turn in items, without Alma's own
// notes and what the agent said back to them; nil for none.
func LatestTurnOf(all []*herdrtranscript.Item) *LatestTurn {
	var items []*herdrtranscript.Item
	skipping := false
	for _, it := range all {
		if isAsk(it) {
			skipping = IsAlmaNote(it.Text)
		}
		if !skipping {
			items = append(items, it)
		}
	}
	u := -1
	for i := len(items) - 1; i >= 0; i-- {
		if isAsk(items[i]) {
			u = i
			break
		}
	}
	if u < 0 {
		return nil
	}
	// Messages sent in a row (or absorbed mid-turn) are one ask.
	first := u
	for first > 0 && isAsk(items[first-1]) {
		first--
	}
	asks := []string{}
	for _, it := range items[first : u+1] {
		asks = append(asks, jsonx.TrimJS(it.Text))
	}
	asked := strings.Join(asks, "\n\n")
	reply := ""
	for i := len(items) - 1; i > u; i-- {
		if items[i].Kind == "assistant" && hasText(items[i]) {
			reply = jsonx.TrimJS(items[i].Text)
			break
		}
	}
	return &LatestTurn{ID: items[first].ID, Text: turnText(asked, reply), Asked: asked}
}

// TurnTailReader is TranscriptTailReader (herdrtranscript.Transcript).
type TurnTailReader interface {
	ReadBefore(end int64, want int) (*herdrtranscript.Page, error)
}

// ReadLatestTurn is readLatestTurn with its default page sizes.
func ReadLatestTurn(t TurnTailReader) (*LatestTurn, error) {
	return ReadLatestTurnPages(t, latestTurnFirstWant, latestTurnStepWant, latestTurnMaxPages)
}

// ReadLatestTurnPages is readLatestTurn: the latest turn that isn't an
// Alma note, read backwards from the end a page at a time until a real ask
// turns up (or the file or the page budget ends). An error is the read's
// (Node's throw).
func ReadLatestTurnPages(t TurnTailReader, firstWant, stepWant, maxPages int) (*LatestTurn, error) {
	end := int64(-1)
	tailReply := ""
	isPlainAsk := func(it *herdrtranscript.Item) bool { return isAsk(it) && !IsAlmaNote(it.Text) }
	for pageNo := 0; pageNo < maxPages; pageNo++ {
		want := stepWant
		if pageNo == 0 {
			want = firstWant
		}
		page, err := t.ReadBefore(end, want)
		if err != nil {
			return nil, err
		}
		items := page.Items
		u := -1
		for i := len(items) - 1; i >= 0; i-- {
			it := items[i]
			if isAsk(it) {
				if IsAlmaNote(it.Text) {
					// Replies after an Alma lead-mode note belong to that note.
					tailReply = ""
					continue
				}
				u = i
				break
			}
			if tailReply == "" && it.Kind == "assistant" && hasText(it) {
				tailReply = jsonx.TrimJS(it.Text)
			}
		}
		if u >= 0 {
			first := u
			for first > 0 && isPlainAsk(items[first-1]) {
				first--
			}
			type ask struct{ id, text string }
			var asks []ask
			for _, it := range items[first : u+1] {
				asks = append(asks, ask{it.ID, jsonx.TrimJS(it.Text)})
			}
			curStart := page.Start
			for extra := pageNo + 1; first == 0 && curStart > 0 && extra < maxPages; extra++ {
				prev, err := t.ReadBefore(curStart, stepWant)
				if err != nil {
					return nil, err
				}
				if prev.Start >= curStart {
					break
				}
				pi := prev.Items
				k := len(pi)
				for k > 0 && isPlainAsk(pi[k-1]) {
					k--
				}
				if k < len(pi) {
					var more []ask
					for _, it := range pi[k:] {
						more = append(more, ask{it.ID, jsonx.TrimJS(it.Text)})
					}
					asks = append(more, asks...)
				}
				first = k
				curStart = prev.Start
				if k > 0 || len(pi) == 0 {
					break
				}
			}
			texts := make([]string, len(asks))
			for i, a := range asks {
				texts[i] = a.text
			}
			asked := strings.Join(texts, "\n\n")
			return &LatestTurn{ID: asks[0].id, Text: turnText(asked, tailReply), Asked: asked}, nil
		}
		if page.Start == 0 || (end >= 0 && page.Start >= end) {
			break
		}
		end = page.Start
	}
	return nil, nil
}

var (
	askMarks     = regexp.MustCompile("[*_`#>]+")
	bareCommand  = regexp.MustCompile(`^/[^` + jsSpace + `]*$`)
	titleTag     = regexp.MustCompile(`</?[a-zA-Z][^>]*>`)
	titlePrefix  = regexp.MustCompile(`^(?:[tT][iI][tT][lL][eE]|标题)[` + jsSpace + `]*[:：][` + jsSpace + `]*`)
	titleEdges   = regexp.MustCompile(`^[*#` + jsSpace + `]+|[*` + jsSpace + `.。]+$`)
	titleStops   = regexp.MustCompile(`[.。]+$`)
	groundedCJK  = regexp.MustCompile(`[\p{Han}\p{Hiragana}\p{Katakana}\p{Hangul}]+`)
	groundedWord = regexp.MustCompile(`[a-z0-9]{4,}`)
)

// AskTitle is askTitle: the user's own words as a turn's title, for when no
// tool model names it: the ask's first line that isn't a bare slash
// command, on one line, clipped; "" for none.
func AskTitle(asked string) string {
	line := ""
	for _, l := range strings.Split(asked, "\n") {
		l = jsonx.TrimJS(jsSpaces.ReplaceAllString(askMarks.ReplaceAllString(l, " "), " "))
		if l != "" && !bareCommand.MatchString(l) {
			line = l
			break
		}
	}
	if line == "" {
		return ""
	}
	chars := []rune(line)
	if len(chars) > askTitleChars {
		return strings.TrimRightFunc(string(chars[:askTitleChars]), func(r rune) bool { return jsSpaces.MatchString(string(r)) }) + "…"
	}
	return line
}

// CleanTitle is cleanTitle: a model's answer as a one-line title, "" when
// nothing usable is left.
func CleanTitle(raw string) string {
	line := ""
	for _, l := range strings.Split(raw, "\n") {
		if l = jsonx.TrimJS(l); l != "" {
			line = l
			break
		}
	}
	t := titleTag.ReplaceAllString(line, " ")
	t = titlePrefix.ReplaceAllString(t, "")
	t = jsonx.TrimJS(titleEdges.ReplaceAllString(t, ""))
	// Quotes go only as a pair around the whole title: `"Open in" menu` keeps its term.
	u := jsonx.TrimJS(titleStops.ReplaceAllString(titlequotes.UnquoteTitle(t), ""))
	if u == "" || len(utf16.Encode([]rune(u))) > 80 {
		return ""
	}
	return u
}

// lowerJS is toLowerCase (İ is i and a combining dot, as in JS).
func lowerJS(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "İ", "i̇"))
}

// Grounded is grounded: title when it shares something with what was said
// (a pair of CJK characters, or the start of a Latin word) or has nothing
// to check, "" when a weak model made it up.
func Grounded(title, turn string) string {
	if title == "" {
		return ""
	}
	text := lowerJS(turn)
	var pairs []string
	for _, run := range groundedCJK.FindAllString(title, -1) {
		rs := []rune(run)
		for i := 1; i < len(rs); i++ {
			pairs = append(pairs, string(rs[i-1:i+1]))
		}
	}
	var words []string
	for _, w := range groundedWord.FindAllString(lowerJS(title), -1) {
		words = append(words, w[:4])
	}
	if len(pairs) == 0 && len(words) == 0 {
		return title
	}
	for _, p := range pairs {
		if strings.Contains(text, p) {
			return title
		}
	}
	for _, w := range words {
		if strings.Contains(text, w) {
			return title
		}
	}
	return ""
}
