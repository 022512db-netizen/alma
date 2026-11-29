package compaction

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// The shape of a compaction summary (a "context checkpoint",
// postmortem/357): electron/compaction-checkpoint.ts. FinalizeSummary keeps
// the fixed headings of SummarySections in order ("None" under an empty
// one) and puts back a line of the previous summary's Constraints, or of its
// Active work "Hard facts" field, whose verbatim values are gone from the new
// one, unless the new summary has a line with the same label there. Both
// ports run testdata/checkpoint_cases.json.

// SummarySections is SUMMARY_SECTIONS.
var SummarySections = []string{"Active work", "Constraints", "Decisions", "Context"}

const (
	activeWorkSection  = 0
	constraintsSection = 1
	contextSection     = 3
	factsLabel         = "Hard facts (verbatim)"
)

type section struct {
	title string
	lines []string
}

func trimSpaces(s string) string { return strings.Trim(s, " \t\r") }

var (
	headingRe    = regexp.MustCompile(`^##[ \t]+(.+)$`)
	numberingRe  = regexp.MustCompile(`^[0-9]+[.)][ \t]*`)
	trailColon   = regexp.MustCompile(`[:：][ \t]*$`)
	noneRe       = regexp.MustCompile(`(?i)^([-*][ \t]+)?none\b`)
	bulletRe     = regexp.MustCompile(`^[ \t]*[-*][ \t]+`)
	fieldRe      = regexp.MustCompile(`^ ?[-*][ \t]+\*\*(.+?)\*\*[ \t]*:?[ \t]*(.*)$`)
	factsFieldRe = regexp.MustCompile(`(?i)fact|事实`)
	subHeadRe    = regexp.MustCompile(`^#{1,3}[ \t]`)
	tokenRes     = []*regexp.Regexp{
		regexp.MustCompile("`([^`\n]+)`"),
		regexp.MustCompile(`"([^"\n]+)"`),
		regexp.MustCompile(`“([^”\n]+)”`),
		regexp.MustCompile(`「([^」\n]+)」`),
	}
)

func parseSections(text string) (preamble []string, sections []section) {
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSuffix(raw, "\r")
		if m := headingRe.FindStringSubmatch(line); m != nil {
			sections = append(sections, section{title: trimSpaces(m[1])})
			continue
		}
		if len(sections) > 0 {
			sections[len(sections)-1].lines = append(sections[len(sections)-1].lines, line)
		} else {
			preamble = append(preamble, line)
		}
	}
	return preamble, sections
}

func sectionIndex(title string) int {
	t := strings.ToLower(trimSpaces(trailColon.ReplaceAllString(numberingRe.ReplaceAllString(title, ""), "")))
	for i, s := range SummarySections {
		if strings.ToLower(s) == t {
			return i
		}
	}
	return -1
}

func trimBlankLines(lines []string) []string {
	a, b := 0, len(lines)
	for a < b && trimSpaces(lines[a]) == "" {
		a++
	}
	for b > a && trimSpaces(lines[b-1]) == "" {
		b--
	}
	return lines[a:b]
}

func isNone(lines []string) bool {
	return len(lines) == 1 && noneRe.MatchString(trimSpaces(lines[0]))
}

// HardTokens is hardTokens: a line's `code spans` and quoted text.
func HardTokens(line string) []string {
	var out []string
	for _, re := range tokenRes {
		for _, m := range re.FindAllStringSubmatch(line, -1) {
			if t := trimSpaces(m[1]); utf8.RuneCountInString(t) >= 2 {
				out = append(out, t)
			}
		}
	}
	return out
}

// labelCut is the bullet-less body of a line and the byte offsets of its
// first ":" or "：" (colon < 0: none).
func labelCut(line string) (body string, colon, after int) {
	body = bulletRe.ReplaceAllString(line, "")
	colon = strings.IndexAny(body, ":：")
	if colon < 0 {
		return body, -1, -1
	}
	_, size := utf8.DecodeRuneInString(body[colon:])
	return body, colon, colon + size
}

func labelOf(line string) string {
	body, colon, _ := labelCut(line)
	if colon <= 0 {
		return ""
	}
	prefix := body[:colon]
	if strings.ContainsAny(prefix, "`\"“「") || utf8.RuneCountInString(prefix) > 60 {
		return ""
	}
	return strings.ToLower(trimSpaces(strings.ReplaceAll(prefix, "*", "")))
}

// factTokens is a fact line's values: its hard tokens, or else the text
// after its label.
func factTokens(line string) []string {
	tokens := HardTokens(line)
	if len(tokens) > 0 || labelOf(line) == "" {
		return tokens
	}
	body, _, after := labelCut(line)
	if value := trimSpaces(body[after:]); utf8.RuneCountInString(value) >= 2 {
		return []string{value}
	}
	return nil
}

// factsField is where the Hard facts field of an Active work body is: its
// field line and the end of its sub-lines (at < 0: none).
func factsField(body []string) (at, end int) {
	at = -1
	for i, line := range body {
		if m := fieldRe.FindStringSubmatch(line); m != nil && factsFieldRe.MatchString(m[1]) {
			at = i
			break
		}
	}
	if at < 0 {
		return -1, -1
	}
	end = at + 1
	for end < len(body) && !fieldRe.MatchString(body[end]) && !subHeadRe.MatchString(body[end]) {
		end++
	}
	for end > at+1 && trimSpaces(body[end-1]) == "" {
		end--
	}
	return at, end
}

// factLines is the fact lines of an Active work body: the field's inline
// value when it is one, and its bullets.
func factLines(body []string) []string {
	at, end := factsField(body)
	if at < 0 {
		return nil
	}
	var out []string
	if inline := trimSpaces(fieldRe.FindStringSubmatch(body[at])[2]); inline != "" && !noneRe.MatchString(inline) {
		out = append(out, "- "+inline)
	}
	for _, line := range body[at+1 : end] {
		if bulletRe.MatchString(line) {
			out = append(out, line)
		}
	}
	return out
}

// dropped is the lines of prev missing from summary and not updated under
// the same label in current.
// singleLabels is singleLabels: the labels on exactly one line of lines. A
// label on several names a list, and a new line under it is not an update.
func singleLabels(lines []string) map[string]bool {
	count := map[string]int{}
	seen := map[string]bool{}
	for _, line := range lines {
		line = trimSpaces(line)
		if seen[line] {
			continue
		}
		seen[line] = true
		if lb := labelOf(line); lb != "" {
			count[lb]++
		}
	}
	out := map[string]bool{}
	for lb, n := range count {
		if n == 1 {
			out[lb] = true
		}
	}
	return out
}

// updatesValues is updatesValues (TS): each value of old that now lacks has
// a newer one of its shape in now.
func updatesValues(old, now []string) bool {
	has := func(list []string, v string) bool {
		for _, x := range list {
			if x == v {
				return true
			}
		}
		return false
	}
	for _, v := range old {
		if has(now, v) {
			continue
		}
		ok := false
		for _, n := range now {
			if !has(old, n) && gapShape(n) == gapShape(v) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// dropped is dropped (TS): lines of prev missing from summary and not
// updated by a line of current under the same single label that has a newer
// value of each identifier the old line lost.
func dropped(prev, current []string, summary string, tokensOf func(string) []string) []string {
	was, now := singleLabels(prev), singleLabels(current)
	nowByLabel := map[string]string{}
	for _, line := range current {
		nowByLabel[labelOf(line)] = line
	}
	var out []string
	for _, line := range prev {
		tokens := tokensOf(line)
		if len(tokens) == 0 {
			continue
		}
		present := true
		for _, t := range tokens {
			if !strings.Contains(summary, t) {
				present = false
				break
			}
		}
		if present {
			continue
		}
		if lb := labelOf(line); lb != "" && was[lb] && now[lb] {
			hard := HardTokens(line)
			if len(hard) == 0 || updatesValues(hard, HardTokens(nowByLabel[lb])) {
				continue
			}
		}
		out = append(out, line)
	}
	return out
}

// addRules is addRules: lines ("- …") appended to Constraints, its "None"
// replaced.
func addRules(bodies [][]string, lines []string) int {
	have := map[string]bool{}
	if !isNone(bodies[constraintsSection]) {
		for _, line := range bodies[constraintsSection] {
			have[trimSpaces(line)] = true
		}
	}
	trimmed := make([]string, len(lines))
	for i, line := range lines {
		trimmed[i] = strings.TrimRight(line, " \t\r")
	}
	lines = freshLines(trimmed, have)
	if len(lines) == 0 {
		return 0
	}
	if isNone(bodies[constraintsSection]) {
		bodies[constraintsSection] = nil
	}
	bodies[constraintsSection] = append(bodies[constraintsSection], lines...)
	return len(lines)
}

var (
	// ruleCue is RULE_CUE: words that make a user line a rule.
	ruleCue = regexp.MustCompile(`(?i)一定|必须|务必|不要|不用|不必|无需|直接|不许|不能|不准|禁止|每次|每回|总是|永远|以后|今后|一律|始终|都要|都得|只能|只用|记得|记住|默认|千万|不再|忽略|统一|优先|时(?:用|要|先|别|不|都|只)|前先|后再|(?:^|[^需主重只想])要(?:[^是不么]|$)|(?:^|[^特区分差告类识级个性])别(?:[^人的处]|$)|\b(?:always|never|must|don't|do not|every time|from now on|make sure|remember|use|prefer|avoid|stop)\b`)
	// questionRe is QUESTION: a line that asks.
	questionRe = regexp.MustCompile(`[?？]$|[吗呢][?？]`)
	// oneStepRe and lastingRe are ONE_STEP and LASTING.
	oneStepRe = regexp.MustCompile(`(?i)一下|帮我|帮忙|麻烦|赶紧|\b(?:please|can you|could you)\b`)
	lastingRe = regexp.MustCompile(`(?i)以后|今后|每次|每回|总是|永远|一律|始终|\b(?:always|never|every time|from now on)\b`)
)

// asksOnce is asksOnce: a question, or a one-step request without a word of
// lasting.
func asksOnce(text string) bool {
	return questionRe.MatchString(text) || (oneStepRe.MatchString(text) && !lastingRe.MatchString(text))
}

// RuleLike is ruleLike: whether a user line reads as a standing rule; the
// gap pass's kept user lines go into Constraints only then.
func RuleLike(line string) bool {
	text := trimSpaces(bulletRe.ReplaceAllString(line, ""))
	return ruleCue.MatchString(text) && !asksOnce(text)
}

// keepsRule is keepsRule: whether a previous Constraints line a merge dropped
// is put back — all but a question or a one-step request.
func keepsRule(line string) bool {
	return !asksOnce(trimSpaces(bulletRe.ReplaceAllString(line, "")))
}

// freshLines is fresh: values not in have and not repeated, have taking the
// ones kept.
func freshLines(values []string, have map[string]bool) []string {
	var out []string
	for _, v := range values {
		t := trimSpaces(v)
		if have[t] {
			continue
		}
		have[t] = true
		out = append(out, v)
	}
	return out
}

// addFacts is addFacts: values appended under Active work's Hard facts
// field (made when missing); one Active work already has, or a repeat, is
// not added again.
func addFacts(bodies [][]string, values []string) int {
	have := map[string]bool{}
	if !isNone(bodies[activeWorkSection]) {
		for _, line := range bodies[activeWorkSection] {
			if bulletRe.MatchString(line) {
				have[trimSpaces(bulletRe.ReplaceAllString(line, ""))] = true
			}
		}
	}
	values = freshLines(values, have)
	if len(values) == 0 {
		return 0
	}
	lines := make([]string, len(values))
	for i, v := range values {
		lines[i] = "  - " + v
	}
	body := bodies[activeWorkSection]
	if isNone(body) {
		body = nil
	}
	var next []string
	if at, end := factsField(body); at < 0 {
		next = append(append(append(next, body...), "- **"+factsLabel+":**"), lines...)
	} else {
		m := fieldRe.FindStringSubmatch(body[at])
		next = append(next, body[:at]...)
		next = append(next, "- **"+strings.TrimSuffix(m[1], ":")+":**")
		if inline := trimSpaces(m[2]); inline != "" && !noneRe.MatchString(inline) {
			next = append(next, "  - "+inline)
		}
		next = append(next, body[at+1:end]...)
		next = append(next, lines...)
		next = append(next, body[end:]...)
	}
	bodies[activeWorkSection] = next
	return len(values)
}

// IsCheckpoint is isCheckpoint: the summary has one of SummarySections'
// headings.
func IsCheckpoint(summary string) bool {
	_, sections := parseSections(summary)
	for _, s := range sections {
		if sectionIndex(s.title) >= 0 {
			return true
		}
	}
	return false
}

// FinalizeSummary is finalizeSummary: the summary in its fixed shape and
// how many Constraints / Hard facts lines of previous it put back.
func FinalizeSummary(summary, previous string) (string, int) {
	return FinalizeSummaryWith(summary, previous, nil, nil)
}

var (
	// wrappedRe is a bullet the model wrapped whole in backticks, its own
	// bullet inside: "- `- Port: `17883`" and a closing backtick.
	wrappedRe     = regexp.MustCompile("^([ \t]*(?:[-*]|[0-9]+\\.)[ \t]+)`[-*][ \t]+(.*)$")
	backtickRunRe = regexp.MustCompile("`{2,}")
)

// UnwrapBullets is unwrapBullets: each wrappedRe bullet of text unwrapped
// to "- Port: `17883`" — the outer backticks and the inner bullet go, a run
// of backticks (a span the wrapping doubled, at every compaction once more)
// becomes one, and a backtick left unpaired at the end goes.
func UnwrapBullets(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		m := wrappedRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		body := backtickRunRe.ReplaceAllString(m[2], "`")
		if strings.Count(body, "`")%2 == 1 && strings.HasSuffix(body, "`") {
			body = body[:len(body)-1]
		}
		lines[i] = m[1] + body
	}
	return strings.Join(lines, "\n")
}

// FinalizeSummaryWith is finalizeSummary with extra: the gap pass's kept
// facts (under Hard facts) and rules (under Constraints).
func FinalizeSummaryWith(summary, previous string, facts, rules []string) (string, int) {
	summary = UnwrapBullets(summary)
	previous = UnwrapBullets(previous)
	if !IsCheckpoint(summary) {
		return summary, 0
	}
	preamble, sections := parseSections(summary)

	bodies := make([][]string, len(SummarySections))
	var others []section
	for _, s := range sections {
		i := sectionIndex(s.title)
		if i < 0 {
			others = append(others, s)
			continue
		}
		lines := trimBlankLines(s.lines)
		if len(bodies[i]) > 0 && len(lines) > 0 {
			bodies[i] = append(bodies[i], "")
		}
		bodies[i] = append(bodies[i], lines...)
	}

	restored := 0
	if previous != "" {
		prev := make([][]string, len(SummarySections))
		_, ps := parseSections(previous)
		for _, s := range ps {
			if i := sectionIndex(s.title); i >= 0 {
				prev[i] = append(prev[i], s.lines...)
			}
		}

		var prevRules []string
		for _, line := range prev[constraintsSection] {
			if bulletRe.MatchString(line) && keepsRule(line) {
				prevRules = append(prevRules, line)
			}
		}
		lostRules := dropped(prevRules, bodies[constraintsSection], summary, HardTokens)
		restored += addRules(bodies, lostRules)

		lostFacts := dropped(factLines(prev[activeWorkSection]), factLines(bodies[activeWorkSection]), summary, factTokens)
		values := make([]string, len(lostFacts))
		for i, line := range lostFacts {
			values[i] = trimSpaces(bulletRe.ReplaceAllString(line, ""))
		}
		restored += addFacts(bodies, values)
	}
	if rules != nil || facts != nil {
		extra := make([]string, len(rules))
		for i, r := range rules {
			extra[i] = "- " + r
		}
		addRules(bodies, extra)
		addFacts(bodies, facts)
	}

	// A section of the model's own goes under Context as a "### " topic: the
	// note keeps its four headings.
	for _, s := range others {
		body := trimBlankLines(s.lines)
		if len(body) == 0 {
			continue
		}
		if isNone(bodies[contextSection]) {
			bodies[contextSection] = nil
		}
		if len(bodies[contextSection]) > 0 {
			bodies[contextSection] = append(bodies[contextSection], "")
		}
		bodies[contextSection] = append(append(bodies[contextSection], "### "+s.title), body...)
	}

	dedupeQuotes(bodies)

	var out []string
	if p := trimBlankLines(preamble); len(p) > 0 {
		out = append(out, strings.Join(p, "\n"))
	}
	for i, name := range SummarySections {
		body := bodies[i]
		if len(body) == 0 {
			body = []string{"None"}
		}
		out = append(out, "## "+name+"\n"+strings.Join(body, "\n"))
	}
	return strings.Join(out, "\n\n"), restored
}

var (
	// quoteBulletRe is a bullet that opens with a quote of the user.
	quoteBulletRe = regexp.MustCompile(`^[ \t]*[-*][ \t]+(?:"([^"\n]+)"|“([^”\n]+)”|「([^」\n]+)」)`)
	fenceRe       = regexp.MustCompile("^[ \t]*(?:```|~~~)")
)

func indentOf(line string) int { return len(line) - len(strings.TrimLeft(line, " \t")) }

// dedupeQuotes says each quote of the user once. A model may write one quote
// under Original request and again in Constraints (Flash, at a third
// compaction); one copy stays: the Constraints one when the quote reads as a
// rule (RuleLike), else the first outside Constraints, so a request is not
// filed as a rule. Hard facts lines, lines in a code fence and lines with
// sub-lines stay. The date after the quote does not count.
func dedupeQuotes(bodies [][]string) {
	type at struct {
		i, j int
		fact bool
	}
	seen := map[string][]at{}
	var keys []string
	for i, body := range bodies {
		fAt, fEnd := -1, -1
		if i == activeWorkSection {
			fAt, fEnd = factsField(body)
		}
		fenced := false
		for j, line := range body {
			if fenceRe.MatchString(line) {
				fenced = !fenced
			}
			if fenced {
				continue
			}
			m := quoteBulletRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			if j+1 < len(body) && trimSpaces(body[j+1]) != "" && indentOf(body[j+1]) > indentOf(line) {
				continue
			}
			key := trimSpaces(m[1] + m[2] + m[3])
			if _, ok := seen[key]; !ok {
				keys = append(keys, key)
			}
			seen[key] = append(seen[key], at{i, j, fAt >= 0 && j > fAt && j < fEnd})
		}
	}
	drop := map[[2]int]bool{}
	for _, key := range keys {
		ats := seen[key]
		if len(ats) < 2 {
			continue
		}
		keep := -1
		find := func(ok func(at) bool) {
			for k, a := range ats {
				if keep < 0 && ok(a) {
					keep = k
				}
			}
		}
		if RuleLike(key) {
			find(func(a at) bool { return a.i == constraintsSection })
		}
		find(func(a at) bool { return a.fact })
		find(func(a at) bool { return a.i != constraintsSection })
		find(func(at) bool { return true })
		for k, a := range ats {
			if k != keep && !a.fact {
				drop[[2]int{a.i, a.j}] = true
			}
		}
	}
	if len(drop) == 0 {
		return
	}
	for i, body := range bodies {
		var kept []string
		for j, line := range body {
			if !drop[[2]int{i, j}] {
				kept = append(kept, line)
			}
		}
		bodies[i] = trimBlankLines(kept)
	}
}
