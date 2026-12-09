package cronops

// G168: repeatedReply (electron/personal/replyTarget.ts) in Go, with the
// two rules it leans on: shared/lib/duplicateReply.ts isNearDuplicateReply
// and shared/lib/noOutputReply.ts isNoOutputSentinel. ok=false wherever Go
// could read a row or a text differently from V8: Node answers then.

import (
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// DuplicateReplyWindow is DUPLICATE_REPLY_WINDOW_MS.
const DuplicateReplyWindow = 10 * time.Minute

const (
	noOutputWords = `(?:no output|nothing to report|无输出|無輸出|没有输出|沒有輸出|无内容|出力なし)`
	noOutputLead  = `[` + jsWS + `"'` + "`" + `*_“”「」『』]*`
	noOutputTrail = `[` + jsWS + `"'` + "`" + `*_“”「」『』。.]*`
)

var (
	noOutputBare    = regexp.MustCompile(`(?i)^` + noOutputLead + noOutputWords + noOutputTrail + `$`)
	noOutputTail    = regexp.MustCompile(`(?i)[(（][` + jsWS + `]*` + noOutputWords + `[` + jsWS + `]*[)）]` + noOutputTrail + `$`)
	noOutputBracket = regexp.MustCompile(`(?i)^` + noOutputLead + `[(（][` + jsWS + `]*` + noOutputWords + `[^()（）\n]{0,16}[)）]` + noOutputTrail + `$`)
)

// IsNoOutputSentinel is isNoOutputSentinel: the reply says it has nothing
// to say ("(no output)", "（无输出）", …), alone or at the end.
func IsNoOutputSentinel(text string) bool {
	t := jsonx.TrimJS(text)
	if t == "" {
		return false
	}
	return noOutputBare.MatchString(t) || noOutputBracket.MatchString(t) || noOutputTail.MatchString(t)
}

// dupNormalize is duplicateReply.ts normalize: lowercased, letters and
// digits only. ok=false for a capital sigma, which V8 lowercases by its
// place in the word and Go does not.
func dupNormalize(s string) ([]rune, bool) {
	if strings.ContainsRune(s, 'Σ') {
		return nil, false
	}
	var out []rune
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			out = append(out, r)
		}
	}
	return out, true
}

func dupBigrams(s []rune) map[[2]rune]int {
	out := map[[2]rune]int{}
	for i := 0; i+1 < len(s); i++ {
		out[[2]rune{s[i], s[i+1]}]++
	}
	return out
}

// IsNearDuplicateReply is isNearDuplicateReply(earlier, later): later
// mostly restates earlier (70% of its character bigrams are there already,
// and it adds little of its own); both at least 12 letters or digits.
func IsNearDuplicateReply(earlier, later string) (dup, ok bool) {
	const minChars, overlap = 12, 0.7
	a, okA := dupNormalize(earlier)
	b, okB := dupNormalize(later)
	if !okA || !okB {
		return false, false
	}
	if len(a) < minChars || len(b) < minChars {
		return false, true
	}
	if string(a) == string(b) {
		return true, true
	}
	ga, gb := dupBigrams(a), dupBigrams(b)
	total, shared := 0, 0
	for g, n := range gb {
		total += n
		shared += min(n, ga[g])
	}
	if total == 0 || float64(shared)/float64(total) < overlap {
		return false, true
	}
	return float64(total-shared) <= max(20, float64(total)*0.3), true
}

func rowRole(row *jsonx.Object) any {
	if m, ok := jsonx.AsObject(row.Val("message")); ok {
		return m.Val("role")
	}
	return nil
}

// isUnseenReply is replyTarget.ts isUnseenReply: a marked repeat, a
// "(no output)" notice, the compaction rows.
func isUnseenReply(row *jsonx.Object) bool {
	meta := rowMeta(row)
	if jsonx.Truthy(meta.Val("isCompactionIndicator")) || jsonx.Truthy(meta.Val("isCompactionSummary")) {
		return true
	}
	if rowRole(row) != "assistant" {
		return false
	}
	if d, ok := meta.Val("personalDuplicateOf").(string); ok && d != "" {
		return true // isHiddenDuplicateReply
	}
	// isNoOutputNotice
	if !jsonx.Truthy(meta.Val("personal")) {
		return false
	}
	m, _ := jsonx.AsObject(row.Val("message"))
	parts, _ := m.Val("parts").([]any)
	if len(parts) == 0 {
		return false
	}
	for _, p := range parts {
		po, ok := jsonx.AsObject(p)
		if !ok || po.Val("type") != "text" {
			return false
		}
	}
	return IsNoOutputSentinel(rowText(row))
}

// isoTime is Date.parse of row.createdAt (an empty string for none): the instant of a
// toISOString stamp, finite=false for none (NaN); ok=false for any other
// form, which Go leaves to V8.
func isoTime(v any) (ms int64, finite, ok bool) {
	s, isStr := v.(string)
	if v == nil || (isStr && s == "") {
		return 0, false, true
	}
	if !isStr || len(s) != 24 || s[23] != 'Z' {
		return 0, false, false
	}
	t, err := time.Parse("2006-01-02T15:04:05.000Z", s)
	if err != nil {
		return 0, false, false
	}
	return t.UnixMilli(), true, true
}

// RepeatedReply is repeatedReply(path, messageId): the id of the earlier
// reply that reply messageId repeats, "" for none.
func RepeatedReply(path []any, messageID string) (string, bool) {
	rows := make([]*jsonx.Object, len(path))
	at := -1
	for i, r := range path {
		ro, ok := jsonx.AsObject(r)
		if !ok {
			return "", false
		}
		rows[i] = ro
		if at < 0 && ro.Val("id") == messageID {
			at = i
		}
	}
	if at < 0 || rowRole(rows[at]) != "assistant" {
		return "", true
	}
	text := rowText(rows[at])
	if text == "" {
		return "", true
	}
	nudged := false
	for i := at - 1; i >= 0; i-- {
		row := rows[i]
		if isUserRequest(row) {
			return "", true
		}
		role := rowRole(row)
		if role == "user" {
			nudged = nudged || jsonx.Truthy(rowMeta(row).Val("personalNudge"))
			continue
		}
		if role != "assistant" || isUnseenReply(row) {
			continue
		}
		earlier := rowText(row)
		if earlier == "" {
			continue // tools only: nothing on screen to repeat
		}
		t0, f0, ok0 := isoTime(row.Val("createdAt"))
		t1, f1, ok1 := isoTime(rows[at].Val("createdAt"))
		if !ok0 || !ok1 {
			return "", false
		}
		if f0 && f1 && time.Duration(t1-t0)*time.Millisecond > DuplicateReplyWindow {
			return "", true
		}
		id, isStr := row.Val("id").(string)
		if !isStr {
			return "", false
		}
		if nudged && IsNoOutputSentinel(text) {
			return id, true
		}
		dup, ok := IsNearDuplicateReply(earlier, text)
		if !ok {
			return "", false
		}
		if dup {
			return id, true
		}
		return "", true
	}
	return "", true
}
