package herdr

// A title for the turn an agent just finished or stopped in (turn-title.ts):
// the latest turn of a transcript (the user's last ask and what the agent
// said back), the ask itself as a title, and a model's answer cleaned into
// one and checked against what was said.

import (
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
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

const (
	// TurnTitleConcurrency is TURN_TITLE_CONCURRENCY: how many turns are
	// summarized at once; the rest wait their turn.
	TurnTitleConcurrency = 2
	// turnTitleCacheSize is CACHE_SIZE: titles kept, in memory and in the file.
	turnTitleCacheSize   = 500
	turnTitleSaveDelayMS = 1_000
)

// TurnSummarizer is TurnSummarizer: turns the text of one turn into a short
// title ("" for null) and calls done once, from any goroutine.
type TurnSummarizer func(turn string, done func(raw string, err error))

// TurnTitlesOptions are TurnTitles' model, file and clock.
type TurnTitlesOptions struct {
	Summarize TurnSummarizer
	// TimeoutMS is how long a notification waits (0: TurnTitleTimeoutMS).
	TimeoutMS float64
	// File keeps the titles ("" for none).
	File string
	// Concurrency is how many run at once (0: TurnTitleConcurrency).
	Concurrency int
	// After is setTimeout (nil: time.AfterFunc).
	After func(ms float64, f func()) (stop func())
	// Warn is console.warn (nil: log.Printf).
	Warn func(format string, args ...any)
}

type ttJob struct {
	urgent    bool
	key, text string
}

type ttEntry struct {
	job     *ttJob
	waiters []func(string)
}

// TurnTitles is turn-title.ts TurnTitles: names turns with the tool model,
// a few at a time (a notification's first), every title kept in a file so
// a restart doesn't ask for it again.
type TurnTitles struct {
	o TurnTitlesOptions

	mu        sync.Mutex
	keys      []string
	cache     map[string]string
	pending   map[string]*ttEntry
	queue     []*ttJob
	running   int
	saveTimer func()
}

// NewTurnTitles reads the titles kept in o.File.
func NewTurnTitles(o TurnTitlesOptions) *TurnTitles {
	if o.TimeoutMS == 0 {
		o.TimeoutMS = TurnTitleTimeoutMS
	}
	if o.Concurrency == 0 {
		o.Concurrency = TurnTitleConcurrency
	}
	t := &TurnTitles{o: o, cache: map[string]string{}, pending: map[string]*ttEntry{}}
	if o.File != "" {
		t.load()
	}
	return t
}

func (t *TurnTitles) warn(format string, args ...any) {
	if t.o.Warn != nil {
		t.o.Warn(format, args...)
		return
	}
	log.Printf(format, args...)
}

func (t *TurnTitles) after(ms float64, f func()) func() {
	if t.o.After != nil {
		return t.o.After(ms, f)
	}
	tm := time.AfterFunc(time.Duration(ms*float64(time.Millisecond)), f)
	return func() { tm.Stop() }
}

func (t *TurnTitles) cacheSet(key, title string) {
	if _, ok := t.cache[key]; !ok {
		t.keys = append(t.keys, key)
	}
	t.cache[key] = title
}

// TitleOfAsync is titleOf: done gets the title of the turn (id, text) in
// session, "" when the model is unavailable, fails or is too slow. A
// timeoutMS of +Inf is background naming: it waits however long the queue
// is, behind every notification (0: the notification's TimeoutMS).
func (t *TurnTitles) TitleOfAsync(session, id, text string, timeoutMS float64, done func(string)) {
	if timeoutMS == 0 {
		timeoutMS = t.o.TimeoutMS
	}
	urgent := !math.IsInf(timeoutMS, 0) && !math.IsNaN(timeoutMS)
	key := session + "\x00" + id
	t.mu.Lock()
	if hit := t.cache[key]; hit != "" {
		t.mu.Unlock()
		done(hit)
		return
	}
	entry := t.pending[key]
	var start []*ttJob
	if entry == nil {
		job := &ttJob{urgent: urgent, key: key, text: text}
		entry = &ttEntry{job: job}
		t.pending[key] = entry
		start = t.enqueueLocked(job)
	} else if urgent && entry.job != nil && !entry.job.urgent {
		// A notification now waits on a turn the background queued: it goes first.
		for i, j := range t.queue {
			if j == entry.job {
				t.queue = append(t.queue[:i:i], t.queue[i+1:]...)
				entry.job.urgent = true
				start = t.enqueueLocked(entry.job)
				break
			}
		}
	}
	if !urgent {
		entry.waiters = append(entry.waiters, done)
	} else {
		// A slow model doesn't hold the notification; a later alert in this turn gets the name.
		var once sync.Once
		answer := func(s string) { once.Do(func() { done(s) }) }
		stop := t.after(timeoutMS, func() { answer("") })
		entry.waiters = append(entry.waiters, func(s string) { stop(); answer(s) })
	}
	t.mu.Unlock()
	t.start(start)
}

// TitleOf is TitleOfAsync, waiting for the answer.
func (t *TurnTitles) TitleOf(session, id, text string, timeoutMS float64) string {
	ch := make(chan string, 1)
	t.TitleOfAsync(session, id, text, timeoutMS, func(s string) { ch <- s })
	return <-ch
}

func (t *TurnTitles) enqueueLocked(job *ttJob) []*ttJob {
	if job.urgent {
		at := len(t.queue)
		for i, j := range t.queue {
			if !j.urgent {
				at = i
				break
			}
		}
		t.queue = append(t.queue[:at:at], append([]*ttJob{job}, t.queue[at:]...)...)
	} else {
		t.queue = append(t.queue, job)
	}
	return t.nextLocked()
}

// nextLocked takes the jobs that may run now off the queue; the caller
// starts them (start) once the lock is let go.
func (t *TurnTitles) nextLocked() []*ttJob {
	var out []*ttJob
	for t.running < t.o.Concurrency && len(t.queue) > 0 {
		job := t.queue[0]
		t.queue = t.queue[1:]
		t.running++
		if e := t.pending[job.key]; e != nil {
			e.job = nil
		}
		out = append(out, job)
	}
	return out
}

func (t *TurnTitles) start(jobs []*ttJob) {
	for _, job := range jobs {
		job := job
		var once sync.Once
		t.o.Summarize(job.text, func(raw string, err error) {
			once.Do(func() { t.finish(job, raw, err) })
		})
	}
}

func (t *TurnTitles) finish(job *ttJob, raw string, err error) {
	title := ""
	if err != nil {
		t.warn("[herdr] summarizing a turn failed: %v", err)
	} else {
		title = Grounded(CleanTitle(raw), job.text)
	}
	t.mu.Lock()
	entry := t.pending[job.key]
	delete(t.pending, job.key)
	if title != "" {
		t.cacheSet(job.key, title)
		for len(t.keys) > turnTitleCacheSize {
			delete(t.cache, t.keys[0])
			t.keys = t.keys[1:]
		}
		t.scheduleSaveLocked()
	}
	var waiters []func(string)
	if entry != nil {
		waiters = entry.waiters
	}
	t.running--
	next := t.nextLocked()
	t.mu.Unlock()
	for _, w := range waiters {
		w(title)
	}
	t.start(next)
}

func (t *TurnTitles) load() {
	raw, err := os.ReadFile(t.o.File)
	if err != nil {
		return
	}
	v, err := jsonx.Parse(raw)
	if err != nil {
		return
	}
	saved, ok := v.([]any)
	if !ok {
		return
	}
	if len(saved) > turnTitleCacheSize {
		saved = saved[len(saved)-turnTitleCacheSize:]
	}
	for _, e := range saved {
		pair, ok := e.([]any)
		if !ok || len(pair) < 2 {
			continue
		}
		k, ok1 := pair[0].(string)
		title, ok2 := pair[1].(string)
		if ok1 && ok2 && title != "" {
			t.cacheSet(k, title)
		}
	}
}

func (t *TurnTitles) scheduleSaveLocked() {
	if t.o.File == "" || t.saveTimer != nil {
		return
	}
	t.saveTimer = t.after(turnTitleSaveDelayMS, func() {
		t.mu.Lock()
		t.saveTimer = nil
		t.saveLocked()
		t.mu.Unlock()
	})
}

// Save is save: writes the titles now (a quit that shouldn't lose the last few).
func (t *TurnTitles) Save() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.saveLocked()
}

func (t *TurnTitles) saveLocked() {
	if t.o.File == "" {
		return
	}
	pairs := make([]any, len(t.keys))
	for i, k := range t.keys {
		pairs[i] = []any{k, t.cache[k]}
	}
	err := os.MkdirAll(filepath.Dir(t.o.File), 0o755)
	if err == nil {
		tmp := t.o.File + ".tmp"
		if err = os.WriteFile(tmp, jsonx.Marshal(pairs), 0o644); err == nil {
			err = os.Rename(tmp, t.o.File)
		}
	}
	if err != nil {
		t.warn("[herdr] saving turn titles failed: %v", err)
	}
}
