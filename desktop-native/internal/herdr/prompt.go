package herdr

// Port of origin src/lib/herdr/prompt.ts: the numbered choices of a prompt
// waiting on an agent's screen, read from the text the pane shows.

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// PromptOption is one numbered choice.
type PromptOption struct {
	Number   string `json:"number"`
	Label    string `json:"label"`
	Selected bool   `json:"selected"`
	// Checked: nil for a plain choice; ticked or not in a multiple choice.
	Checked *bool `json:"checked"`
	// Value: a field's setting beside its name, changed with ←/→ (Cycles:
	// drawn as ‹ Mixed ›). Only in a list without numbers.
	Value  string `json:"value,omitempty"`
	Cycles bool   `json:"cycles,omitempty"`
	// Detail: what the choice means, from the agent's transcript (an
	// AskUserQuestion option's description; AlignPrompt).
	Detail string `json:"detail,omitempty"`
}

// PromptContext is what the question is about.
type PromptContext struct {
	Title   string   `json:"title"`
	Detail  []string `json:"detail"`
	Command *string  `json:"command"`
	Notes   []string `json:"notes"`
	// FromCall: the command is the transcript's (AlignPrompt), not the
	// screen's.
	FromCall bool `json:"-"`
}

// PromptSubmit is a multiple-choice question's closing row.
type PromptSubmit struct {
	Label string
	Row   int
}

// PendingPrompt is a prompt on screen.
type PendingPrompt struct {
	Question *string
	Options  []PromptOption
	Context  *PromptContext
	// Header: the short tag over the question (an AskUserQuestion's header).
	Header *string
	Submit *PromptSubmit
	// Cursor: the row the cursor is on, -1 when unknown.
	Cursor int
	// Bare: the choices carry no numbers on screen (theirs are made up), so
	// an answer moves the cursor; Cancel: Esc dismisses it.
	Bare   bool
	Cancel bool
}

// RowOfOption is rowOfOption.
func (p *PendingPrompt) RowOfOption(i int) int {
	if p.Submit != nil && i >= p.Submit.Row {
		return i + 1
	}
	return i
}

// StepsTo is stepsTo; ok false when the cursor is unknown.
func (p *PendingPrompt) StepsTo(row int) (int, bool) {
	if p.Cursor < 0 {
		return 0, false
	}
	return row - p.Cursor, true
}

// IsFreeText is isFreeText.
func (p *PendingPrompt) IsFreeText(i int) bool {
	o := p.Options[i]
	if strings.HasPrefix(o.Label, "Type something") {
		return true
	}
	if p.Submit == nil || o.Checked == nil {
		return false
	}
	last := -1
	for k, x := range p.Options {
		if x.Checked != nil {
			last = k
		}
	}
	return i == last
}

func promptOptionKey(p *PendingPrompt) string {
	var b strings.Builder
	for _, o := range p.Options {
		c := "-"
		if o.Checked != nil {
			if *o.Checked {
				c = "true"
			} else {
				c = "false"
			}
		}
		b.WriteString(o.Number + "\x00" + o.Label + "\x00" + c + "\x01")
	}
	return b.String()
}

func strPtrEq(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// IsSameQuestion is isSameQuestion.
func IsSameQuestion(a, b *PendingPrompt) bool {
	sa, sb := PromptSubmit{Row: -1}, PromptSubmit{Row: -1}
	if a.Submit != nil {
		sa = *a.Submit
	}
	if b.Submit != nil {
		sb = *b.Submit
	}
	return strPtrEq(a.Question, b.Question) && sa == sb && promptOptionKey(a) == promptOptionKey(b)
}

// SamePrompt is samePrompt.
func SamePrompt(a, b *PendingPrompt) bool {
	if a == nil || b == nil {
		return a == b
	}
	ja, _ := json.Marshal(a.Context)
	jb, _ := json.Marshal(b.Context)
	oa, _ := json.Marshal(a.Options)
	ob, _ := json.Marshal(b.Options)
	return IsSameQuestion(a, b) && a.Cursor == b.Cursor && strPtrEq(a.Header, b.Header) && string(ja) == string(jb) && string(oa) == string(ob)
}

// MoveKeys is moveKeys.
func MoveKeys(n int) []string {
	k := "down"
	if n < 0 {
		k, n = "up", -n
	}
	out := make([]string, n)
	for i := range out {
		out[i] = k
	}
	return out
}

var (
	rePromptOption  = regexp.MustCompile(`^([❯›>]\s*)?(\d{1,2})[.)]\s+(.+)$`)
	rePromptClosing = regexp.MustCompile(`^([❯›>]\s*)?(Submit|Next)(\s{3,}.*)?$`)
	rePromptBox     = regexp.MustCompile(`^\[([ xX✓✔☒])\]\s+`)
	reIndented3     = regexp.MustCompile(`^ {3}`)
	reHasCommand    = regexp.MustCompile(`(?i)command`)
)

func trimFrame(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r == '│' || r == '┃' || r == '║' || unicode.IsSpace(r) })
}

func allIn(s, set string) bool {
	for _, r := range s {
		if !strings.ContainsRune(set, r) {
			return false
		}
	}
	return true
}

// ParsePrompt is parsePrompt: the last numbered list on screen and the line
// above it. screen has no escapes.
func ParsePrompt(screen string) *PendingPrompt {
	raw := strings.Split(screen, "\n")
	if len(raw) > 40 {
		raw = raw[len(raw)-40:]
	}
	d, ok := DividerColumn(raw)
	if !ok {
		d, ok = PanelColumn(raw)
	}
	if ok {
		cut := make([]string, len(raw))
		for i, l := range raw {
			cut[i] = prefixColumns(l, d)
		}
		raw = cut
	}
	lines := make([]string, len(raw))
	for i, l := range raw {
		lines[i] = trimFrame(l)
	}
	type submitT struct {
		label    string
		after    int
		selected bool
	}
	type bestT struct {
		start   int
		options []PromptOption
		submit  *submitT
	}
	var best *bestT
	var current []PromptOption
	var submit *submitT
	start := 0
	anyChecked := func() bool {
		for _, o := range current {
			if o.Checked != nil {
				return true
			}
		}
		return false
	}
	for i, line := range lines {
		if c := rePromptClosing.FindStringSubmatch(line); c != nil && len(current) > 0 && anyChecked() {
			submit = &submitT{label: c[2], after: len(current), selected: c[1] != ""}
			if len(current) >= 2 {
				best = &bestT{start, current, submit}
			}
			continue
		}
		m := rePromptOption.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		n := m[2]
		if n == "1" {
			current = nil
			submit = nil
			start = i
		} else if n != chatItoa(len(current)+1) {
			current = nil
			submit = nil
			continue
		}
		label := m[3]
		var checked *bool
		if box := rePromptBox.FindStringSubmatch(label); box != nil {
			v := box[1] != " "
			checked = &v
			label = label[len(box[0]):]
		}
		next := make([]PromptOption, len(current), len(current)+1)
		copy(next, current)
		current = append(next, PromptOption{Number: n, Label: label, Selected: m[1] != "", Checked: checked})
		if len(current) >= 2 {
			best = &bestT{start, current, submit}
		}
	}
	if best == nil {
		return parseBarePrompt(raw)
	}
	above := lines[:best.start]
	p := &PendingPrompt{Options: best.options, Cursor: -1}
	q := -1
	for k := len(above) - 1; k >= 0; k-- {
		if above[k] != "" && !allIn(above[k], "─━═╭╮╰╯") {
			s := above[k]
			p.Question = &s
			q = k
			break
		}
	}
	if q >= 0 {
		p.Context = promptContext(raw, q)
	}
	if best.submit != nil {
		p.Submit = &PromptSubmit{Label: best.submit.label, Row: best.submit.after}
	}
	// Esc dismisses it when the keys under it say so: the banner's ×.
	if h := hintRow(raw); h >= 0 {
		p.Cancel = reEsc.MatchString(reParen.ReplaceAllString(trimFrame(raw[h]), ""))
	}
	if best.submit != nil && best.submit.selected {
		p.Cursor = best.submit.after
	} else {
		for i, o := range best.options {
			if o.Selected {
				p.Cursor = p.RowOfOption(i)
				break
			}
		}
	}
	return p
}

func chatItoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}

func promptContext(raw []string, q int) *PromptContext {
	i := q - 1
	for i >= 0 && q-i <= 30 {
		t := strings.TrimSpace(raw[i])
		if t != "" && allIn(t, "─━═╭╮") {
			break
		}
		i--
	}
	if i < 0 || q-i > 30 {
		return nil
	}
	boxed := strings.HasPrefix(strings.TrimSpace(raw[i]), "╭")
	type block struct {
		quoted, indented bool
		lines            []string
	}
	var blocks []*block
	open := false
	for _, line := range raw[i+1 : q] {
		if boxed {
			line = strings.TrimSpace(line)
			line = strings.TrimPrefix(line, "│")
			line = strings.TrimSuffix(line, "│")
		}
		t := strings.TrimSpace(line)
		if t == "" || allIn(t, "╌┄┈╍") {
			open = false
			continue
		}
		quoted := strings.HasPrefix(t, "│")
		text := t
		if quoted {
			text = strings.TrimSpace(strings.TrimPrefix(t, "│"))
		}
		indented := reIndented3.MatchString(line)
		if open && len(blocks) > 0 && blocks[len(blocks)-1].quoted == quoted {
			last := blocks[len(blocks)-1]
			last.lines = append(last.lines, text)
		} else {
			blocks = append(blocks, &block{quoted, indented, []string{text}})
			open = true
		}
	}
	if len(blocks) == 0 || blocks[0].quoted || len(blocks[0].lines) == 0 {
		return nil
	}
	head := blocks[0]
	title := head.lines[0]
	sep := "\n"
	if reHasCommand.MatchString(title) {
		sep = " "
	}
	ctx := &PromptContext{Title: title, Detail: append([]string{}, head.lines[1:]...), Notes: []string{}}
	rest := blocks[1:]
	c := -1
	for k, b := range rest {
		if b.quoted {
			c = k
			break
		}
	}
	if c >= 0 {
		cmd := strings.Join(rest[c].lines, sep)
		ctx.Command = &cmd
		for _, b := range rest[:c] {
			ctx.Detail = append(ctx.Detail, strings.Join(b.lines, " "))
		}
		for _, b := range rest[c+1:] {
			ctx.Notes = append(ctx.Notes, strings.Join(b.lines, " "))
		}
	} else if boxed && len(rest) > 0 && rest[0].indented {
		cmd := rest[0].lines[0]
		ctx.Command = &cmd
		ctx.Detail = append(ctx.Detail, rest[0].lines[1:]...)
		for _, b := range rest[1:] {
			ctx.Notes = append(ctx.Notes, strings.Join(b.lines, " "))
		}
	} else {
		return nil
	}
	return ctx
}

// DividerColumn is dividerColumn.
func DividerColumn(lines []string) (int, bool) {
	hits := map[int]int{}
	texted := map[int]int{}
	order := []int{}
	rows := 0
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		rows++
		col := 0
		text := false
		for _, ch := range promptGraphemes(line) {
			if ch == "│" || ch == "┃" || ch == "║" {
				if col > 0 {
					if _, ok := hits[col]; !ok {
						order = append(order, col)
					}
					hits[col]++
				}
				if text {
					texted[col]++
				}
			} else if strings.TrimSpace(ch) != "" {
				text = true
			}
			col += promptCellWidth(ch)
		}
	}
	top, topN := -1, 0
	for _, c := range order {
		if texted[c] >= 2 && (hits[c] > topN || hits[c] == topN && c < top) {
			top, topN = c, hits[c]
		}
	}
	if rows < 4 || top < 0 || topN*2 < rows {
		return 0, false
	}
	return top, true
}

// PanelColumn is where a panel beside the main column starts when it is
// drawn by its background alone, with no edge for DividerColumn: Claude
// Code's /diff panel. Its rows start their text at one column, past a gap,
// down most of the screen; prose and the main column's own rows don't line
// up there.
func PanelColumn(lines []string) (int, bool) {
	hits := map[int]int{}
	rows := 0
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		rows++
		col, gap := 0, 0
		for _, ch := range promptGraphemes(line) {
			if strings.TrimSpace(ch) == "" {
				gap++
			} else {
				// A word after one space in a line of prose doesn't count;
				// two spaces, or a row blank up to it, do.
				if col >= panelMinColumn && (gap >= 2 || gap == col) {
					hits[col]++
				}
				gap = 0
			}
			col += promptCellWidth(ch)
		}
	}
	top, topN, second := -1, 0, 0
	for c, n := range hits {
		if n > topN || n == topN && c < top {
			top, topN = c, n
		}
	}
	for c, n := range hits {
		if (c < top-1 || c > top+1) && n > second {
			second = n
		}
	}
	if top < 0 || topN < 6 || topN*4 < rows || topN < second*2 {
		return 0, false
	}
	return top, true
}

// panelMinColumn: a panel beside the main column starts past this.
const panelMinColumn = 40

func prefixColumns(line string, columns int) string {
	col := 0
	var b strings.Builder
	for _, ch := range promptGraphemes(line) {
		col += promptCellWidth(ch)
		if col > columns {
			break
		}
		b.WriteString(ch)
	}
	return b.String()
}

// promptGraphemes splits s into rough grapheme clusters: a rune with the
// combining marks, variation selectors and ZWJ sequences after it.
func promptGraphemes(s string) []string {
	var out []string
	for i := 0; i < len(s); {
		_, n := utf8.DecodeRuneInString(s[i:])
		j := i + n
		for j < len(s) {
			r, m := utf8.DecodeRuneInString(s[j:])
			if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || (r >= 0xFE00 && r <= 0xFE0F) || (r >= 0x1F3FB && r <= 0x1F3FF) {
				j += m
				continue
			}
			if r == 0x200D && j+m < len(s) {
				_, k := utf8.DecodeRuneInString(s[j+m:])
				j += m + k
				continue
			}
			break
		}
		out = append(out, s[i:j])
		i = j
	}
	return out
}

var promptWide = [][2]rune{{0x1100, 0x115f}, {0x2e80, 0x303e}, {0x3041, 0x33ff}, {0x3400, 0x4dbf}, {0x4e00, 0x9fff}, {0xa000, 0xa4cf}, {0xac00, 0xd7a3}, {0xf900, 0xfaff}, {0xfe30, 0xfe4f}, {0xff00, 0xff60}, {0xffe0, 0xffe6}, {0x20000, 0x3fffd}}

// promptCellWidth: 2 for East Asian wide characters and emoji, else 1.
func promptCellWidth(ch string) int {
	r, _ := utf8.DecodeRuneInString(ch)
	if r < 0x80 && len(ch) == 1 {
		return 1
	}
	if strings.ContainsRune(ch, 0xFE0F) || (r >= 0x1F300 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF && strings.ContainsRune(ch, 0xFE0F)) {
		return 2
	}
	for _, w := range promptWide {
		if r >= w[0] && r <= w[1] {
			return 2
		}
	}
	return 1
}

// PromptStripAnsi removes CSI / OSC escapes (terminal.ts stripAnsi, for
// parsePrompt's input).
func PromptStripAnsi(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != 0x1b {
			b.WriteByte(c)
			continue
		}
		if i+1 >= len(s) {
			break
		}
		switch s[i+1] {
		case '[':
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			i = j
		case ']':
			j := i + 2
			for j < len(s) && s[j] != 0x07 && !(s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\') {
				j++
			}
			if j < len(s) && s[j] == 0x1b {
				j++
			}
			i = j
		default:
			i++
		}
	}
	return b.String()
}
