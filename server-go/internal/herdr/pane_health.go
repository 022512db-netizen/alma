package herdr

// Pane health detection for abnormal coding-agent states in Herdr panes
// (Discord: Taichi94):
//
//  1. Usage limit reached — an agent hit its provider/plan quota (Codex
//     "You've hit your usage limit. ... or try again at 3:06 PM.", Claude Code
//     "You've hit your weekly limit · resets 5am (Asia/Shanghai)", pi/omp
//     rate-limit error, etc.) so the pane is NOT "done".
//  2. Disconnected / exited agent — the agent process exited to a bare shell
//     after printing a reconnect/resume command (Codex "Disconnected from this
//     task. Any running work continues. To reconnect, run: codex resume <id>"
//     above a PowerShell/POSIX prompt, Claude "claude --resume <id>", etc.) so
//     the pane is NOT "idle" and can be resumed in one click.

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// UsageLimitInfo describes a detected provider/plan usage limit on a pane.
type UsageLimitInfo struct {
	Message   string
	ResetText string
	ResetAt   int64 // Unix ms; 0 when unknown
}

// JSON encodes UsageLimitInfo for snapshots and /api/herdr/workspaces.
func (u *UsageLimitInfo) JSON() *jsonx.Object {
	if u == nil {
		return nil
	}
	o := jsonx.NewRecord(3)
	o.Set("message", u.Message)
	if u.ResetText != "" {
		o.Set("reset_text", u.ResetText)
	}
	if u.ResetAt > 0 {
		o.Set("reset_at", float64(u.ResetAt))
	}
	return o
}

// Equal reports whether two UsageLimitInfo pointers carry identical values.
func (u *UsageLimitInfo) Equal(other *UsageLimitInfo) bool {
	if u == nil || other == nil {
		return u == other
	}
	return u.Message == other.Message && u.ResetText == other.ResetText && u.ResetAt == other.ResetAt
}

// DisconnectedInfo describes an agent that disconnected/exited to a bare shell
// with a known session that can be resumed.
type DisconnectedInfo struct {
	Agent     string
	SessionID string
	Command   string
	Reason    string
}

// JSON encodes DisconnectedInfo for snapshots and /api/herdr/workspaces.
func (d *DisconnectedInfo) JSON() *jsonx.Object {
	if d == nil {
		return nil
	}
	o := jsonx.NewRecord(4)
	o.Set("agent", d.Agent)
	if d.SessionID != "" {
		o.Set("session_id", d.SessionID)
	}
	if d.Command != "" {
		o.Set("command", d.Command)
	}
	if d.Reason != "" {
		o.Set("reason", d.Reason)
	}
	return o
}

// Equal reports whether two DisconnectedInfo pointers carry identical values.
func (d *DisconnectedInfo) Equal(other *DisconnectedInfo) bool {
	if d == nil || other == nil {
		return d == other
	}
	return d.Agent == other.Agent && d.SessionID == other.SessionID && d.Command == other.Command && d.Reason == other.Reason
}

var (
	healthAnsiRe = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])`)

	// High-signal usage limit banners printed by coding agents. Deliberately
	// specific so ordinary code/discussion mentioning "usage limit" never matches.
	reUsageLimitStrong = regexp.MustCompile(`(?i)(?:^|[\s■⚠✕✗•·│:])(?:you['’]ve hit your (?:(?:weekly|daily|\d+-hour|session)\s+)?(?:usage\s+)?limit\b|you have hit your (?:(?:weekly|daily|\d+-hour|session)\s+)?(?:usage\s+)?limit\b|(?:claude\s+|codex\s+)?(?:\d+-hour\s+)?usage limit reached\b|\d+-hour limit reached\b|weekly limit reached\b|usage_limit_reached\b)`)
	reUsageLimitError  = regexp.MustCompile(`(?i)(?:usage_limit_reached|rate_limit_exceeded|rate_limit_error|usage limit reached|hit your (?:(?:weekly|daily|\d+-hour|session)\s+)?(?:usage\s+)?limit|quota exceeded|insufficient_quota|too many requests|429\b.*(?:rate|limit|quota|rejected|too many))`)
	reScreenLimitMark  = regexp.MustCompile(`(?i)^(?:[■⚠✕✗!]\s*|(?:api\s+)?error:\s*)(?:.*(?:rate limit|usage limit|quota exceeded|too many requests|429\b|hit your (?:(?:weekly|daily|\d+-hour|session)\s+)?(?:usage\s+)?limit).*)`)
	reBillingQuota     = regexp.MustCompile(`(?i)(?:insufficient[_\s]quota|out of credits|credit balance is too low|insufficient (?:balance|credits?)|billing hard limit|check your (?:plan and )?billing)`)

	// Reset time extraction patterns.
	reRetryAfterHTTP  = regexp.MustCompile(`(?i)\bretry[-_\s]?after\s*[:=]\s*([A-Z][a-z]{2},\s+\d{1,2}\s+[A-Z][a-z]{2}\s+\d{4}\s+\d{2}:\d{2}:\d{2}\s+GMT)`)
	reRetryAfterDur   = regexp.MustCompile(`(?i)\bretry[-_\s]?after\s*[:=]\s*(\d+(?:\.\d+)?)\s*(ms|s|sec|secs|seconds?|m|min|mins|minutes?|h|hr|hrs|hours?)?\b`)
	reJSONResetsAt    = regexp.MustCompile(`(?i)"resets_?at"\s*:\s*(\d{9,13})\b`)
	reJSONResetsAtISO = regexp.MustCompile(`(?i)"resets_?at"\s*:\s*"([^"]+)"`)
	reJSONResetsInSec = regexp.MustCompile(`(?i)"(?:resets_in_seconds|retry_after_seconds)"\s*:\s*(\d+(?:\.\d+)?)\b`)
	reResetIn         = regexp.MustCompile(`(?i)\b(?:try again|resets?)\s+in\s+(?:(\d+)\s*(?:hours?|hrs?|h)(?:\s*(?:,|and)\s*|\s+)?)?(?:(\d+)\s*(?:minutes?|mins?|m)(?:\s*(?:,|and)\s*|\s+)?)?(?:(\d+)\s*(?:seconds?|secs?|s))?`)
	reResetAt         = regexp.MustCompile(`(?i)\b(?:try again\s+(?:at|before|after)|resets?(?:\s+at)?)\s+(\d{4}-\d{2}-\d{2}[T ]\d{1,2}:\d{2}(?::\d{2})?|[A-Za-z]{3,9}\s+\d{1,2}(?:st|nd|rd|th)?(?:,\s*\d{4})?,?\s+\d{1,2}(?::\d{2})?\s*(?:am|pm)?|\d{1,2}(?::\d{2})?\s*(?:am|pm)|\d{1,2}:\d{2})(?:\s*(?:\(([^)]+)\)|((?:UTC|GMT)(?:[+-]\d{1,2}(?::?\d{2})?)?|Z)\b))?`)
	reFixedZone       = regexp.MustCompile(`(?i)^(?:UTC|GMT)(?:\s*([+-])\s*(\d{1,2})(?::?(\d{2}))?)?$`)
	reOrdSuffix       = regexp.MustCompile(`(\d+)(?:st|nd|rd|th)\b`)
	reModelSwitchRow  = regexp.MustCompile(`(?i)^(?:(?:default\s+|session-only\s+)?model:\s+\S|model\s+changed\s+to\b|set\s+model\s+to\b)`)
	// PowerShell and Windows prompts (e.g. "PS C:\Users\foo>", "C:\Users\foo>").
	reWinShellPrompt    = regexp.MustCompile(`^(?:PS\s+[A-Za-z]:\\[^>]*>|PS\s+[^>]*>|[A-Za-z]:\\[^>]*>)$`)
	reStrictShellEnd    = regexp.MustCompile(`[%$#>❯➜λ»→]$`)
	reStrictShellHead   = regexp.MustCompile(`^[➜❯λ]\s`)
	reAgentFooterNotice = regexp.MustCompile(`(?i)(?:\?\s*for shortcuts|shift\+tab\s+to\s+cycle|\besc(?:ape)?\s+to\s+cancel\b|\benter\s+to\s+(?:confirm|select|submit)\b|\bpress enter to confirm\b)`)
	reCodexBanner       = regexp.MustCompile(`(?i)(?:openai codex\b|\b(?:started new|new) session\b)`)
	reCodexFullContext  = regexp.MustCompile(`(?i)\b100%\s+(?:context\s+)?left\b`)
	reCodexTurnRow      = regexp.MustCompile(`^(?:[•●⏺]\s|›\s+\S|Worked for\b)`)

	// Disconnected / reconnect lines printed by agents before returning to shell.
	reCodexDisconnected = regexp.MustCompile(`(?i)disconnected from this task\b[^\n]*`)
	reCodexResumeCmd    = regexp.MustCompile(`(?i)\b(?:to reconnect,\s*run:|to continue this session,\s*run:?)\s*(codex(?:\.exe)?\s+resume\s+([A-Za-z0-9._-]+))`)
	reClaudeResumeCmd   = regexp.MustCompile(`(?i)\b(?:resume this session with:?|to continue,\s*run:?)\s*(claude(?:\.exe)?\s+(?:--resume|-r)\s+([A-Za-z0-9._-]+))`)
	rePiResumeCmd       = regexp.MustCompile(`(?i)\b((?:pi|omp)(?:\.exe)?\s+(?:--session|--resume)\s+([A-Za-z0-9._:/\\-]+))`)
	reDisconnectedHint  = regexp.MustCompile(`(?i)(?:disconnected from this task|connection (?:closed|lost)|session disconnected|exited unexpectedly|to reconnect,\s*run:)`)

	// Prompt rows that delimit the live composer vs previous user messages on screen.
	reLivePromptRow = regexp.MustCompile(`^[>❯›]\s*$`)
	reSentPromptRow = regexp.MustCompile(`^[>❯›]\s+\S`)
)

func stripHealthAnsi(s string) string {
	return healthAnsiRe.ReplaceAllString(s, "")
}

func isHealthRule(s string) bool {
	if len([]rune(s)) < 4 {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune("─━═-_╭╮╰╯┌┐└┘│", r) {
			return false
		}
	}
	return true
}

// parseZoneLocation resolves an IANA zone ("America/Los_Angeles") or a
// fixed UTC/GMT offset ("UTC+8", "GMT-5:30", "Z").
func parseZoneLocation(tzName string) *time.Location {
	tz := strings.TrimSpace(tzName)
	if tz == "" {
		return nil
	}
	if strings.EqualFold(tz, "Z") || strings.EqualFold(tz, "UTC") || strings.EqualFold(tz, "GMT") {
		return time.UTC
	}
	if m := reFixedZone.FindStringSubmatch(tz); m != nil {
		if m[1] == "" {
			return time.UTC
		}
		h, _ := strconv.Atoi(m[2])
		min := 0
		if m[3] != "" {
			min, _ = strconv.Atoi(m[3])
		}
		off := (h*60 + min) * 60
		if m[1] == "-" {
			off = -off
		}
		return time.FixedZone(tz, off)
	}
	if loaded, err := time.LoadLocation(tz); err == nil {
		return loaded
	}
	return nil
}

func formatResetTarget(target, now time.Time) string {
	t := target.In(now.Location())
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("3:04 PM")
	}
	return t.Format("Jan 2 3:04 PM")
}

// ParseResetTime extracts a human reset string and Unix ms timestamp from a
// usage-limit notice such as "or try again at 3:06 PM.",
// "resets 11:30am (America/Los_Angeles)", "resets in 2h 15m",
// "retry-after: 120", or JSON `"resets_at": 1797652881` / `"resets_in_seconds": 3600`.
func ParseResetTime(text string, now time.Time) (string, int64) {
	if now.IsZero() {
		now = time.Now()
	}
	if m := reJSONResetsAt.FindStringSubmatch(text); m != nil {
		if raw, err := strconv.ParseInt(m[1], 10, 64); err == nil && raw > 0 {
			ms := raw * 1000
			if raw >= 1e12 {
				ms = raw
			}
			target := time.UnixMilli(ms).In(now.Location())
			if target.After(now.Add(-2 * time.Minute)) {
				return formatResetTarget(target, now), ms
			}
		}
	}
	if m := reJSONResetsAtISO.FindStringSubmatch(text); m != nil {
		if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(m[1])); err == nil {
			target := t.In(now.Location())
			if target.After(now.Add(-2 * time.Minute)) {
				return formatResetTarget(target, now), target.UnixMilli()
			}
		}
	}
	if m := reJSONResetsInSec.FindStringSubmatch(text); m != nil {
		if sec, err := strconv.ParseFloat(m[1], 64); err == nil && sec > 0 {
			target := now.Add(time.Duration(math.Round(sec*1000)) * time.Millisecond)
			return formatResetTarget(target, now), target.UnixMilli()
		}
	}
	if m := reRetryAfterHTTP.FindStringSubmatch(text); m != nil {
		if t, err := time.Parse(time.RFC1123, strings.TrimSpace(m[1])); err == nil {
			return t.In(now.Location()).Format("3:04 PM"), t.UnixMilli()
		}
	}
	if m := reRetryAfterDur.FindStringSubmatch(text); m != nil {
		if n, err := strconv.ParseFloat(m[1], 64); err == nil && n > 0 {
			unit := strings.ToLower(m[2])
			var d time.Duration
			switch {
			case unit == "ms":
				d = time.Duration(math.Round(n)) * time.Millisecond
			case strings.HasPrefix(unit, "h"):
				d = time.Duration(math.Round(n*3600)) * time.Second
			case strings.HasPrefix(unit, "m") && unit != "ms":
				d = time.Duration(math.Round(n*60)) * time.Second
			default:
				d = time.Duration(math.Round(n*1000)) * time.Millisecond
			}
			if d > 0 {
				target := now.Add(d)
				return target.Format("3:04 PM"), target.UnixMilli()
			}
		}
	}
	if m := reResetIn.FindStringSubmatch(text); m != nil && (m[1] != "" || m[2] != "" || m[3] != "") {
		var d time.Duration
		if m[1] != "" {
			if n, err := strconv.Atoi(m[1]); err == nil {
				d += time.Duration(n) * time.Hour
			}
		}
		if m[2] != "" {
			if n, err := strconv.Atoi(m[2]); err == nil {
				d += time.Duration(n) * time.Minute
			}
		}
		if m[3] != "" {
			if n, err := strconv.Atoi(m[3]); err == nil {
				d += time.Duration(n) * time.Second
			}
		}
		if d > 0 {
			target := now.Add(d)
			return target.Format("3:04 PM"), target.UnixMilli()
		}
	}
	m := reResetAt.FindStringSubmatch(text)
	if m == nil {
		return "", 0
	}
	raw := strings.TrimSpace(m[1])
	tzName := strings.TrimSpace(m[2])
	if tzName == "" {
		tzName = strings.TrimSpace(m[3])
	}
	display := raw
	if tzName != "" {
		display = raw + " (" + tzName + ")"
	}
	loc := now.Location()
	if tzName != "" {
		if loaded := parseZoneLocation(tzName); loaded != nil {
			loc = loaded
		}
	}
	ref := now.In(loc)
	cleaned := reOrdSuffix.ReplaceAllString(raw, "$1")
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	upper := strings.ToUpper(cleaned)

	// ISO-like date+time formats ("2026-12-16 11:30", "2026-12-16T11:30:00").
	isoLayouts := []string{
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04",
	}
	for _, layout := range isoLayouts {
		if t, err := time.ParseInLocation(layout, cleaned, loc); err == nil {
			return display, t.UnixMilli()
		}
	}

	// Full date + time formats ("Dec 16, 2026 3:06 PM", "December 16, 2026 3:06 PM").
	fullLayouts := []string{
		"Jan 2, 2006 3:04 PM",
		"Jan 2, 2006 3:04PM",
		"Jan 2, 2006 3 PM",
		"Jan 2, 2006 3PM",
		"January 2, 2006 3:04 PM",
		"January 2, 2006 3:04PM",
		"Jan 2, 2006 15:04",
	}
	for _, layout := range fullLayouts {
		if t, err := time.ParseInLocation(layout, cleaned, loc); err == nil {
			return display, t.UnixMilli()
		}
		if t, err := time.ParseInLocation(layout, upper, loc); err == nil {
			return display, t.UnixMilli()
		}
	}
	mdLayouts := []string{
		"Jan 2 3:04 PM",
		"Jan 2 3:04PM",
		"Jan 2 3 PM",
		"Jan 2 3PM",
		"Jan 2 15:04",
		"Jan 2, 3:04 PM",
		"Jan 2, 3:04PM",
		"Jan 2, 3 PM",
		"Jan 2, 3PM",
		"Jan 2, 15:04",
		"January 2, 3:04 PM",
		"January 2 3:04 PM",
	}
	for _, layout := range mdLayouts {
		if t, err := time.ParseInLocation(layout, cleaned, loc); err == nil {
			cand := time.Date(ref.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, loc)
			if cand.Before(ref.Add(-2 * time.Minute)) {
				cand = cand.AddDate(1, 0, 0)
			}
			return display, cand.UnixMilli()
		}
		if t, err := time.ParseInLocation(layout, upper, loc); err == nil {
			cand := time.Date(ref.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, loc)
			if cand.Before(ref.Add(-2 * time.Minute)) {
				cand = cand.AddDate(1, 0, 0)
			}
			return display, cand.UnixMilli()
		}
	}

	// Clock-only formats ("3:06 PM", "11:30am", "5am", "15:06").
	clockLayouts := []string{"3:04 PM", "3:04PM", "3 PM", "3PM", "15:04"}
	for _, layout := range clockLayouts {
		if t, err := time.ParseInLocation(layout, upper, loc); err == nil {
			cand := time.Date(ref.Year(), ref.Month(), ref.Day(), t.Hour(), t.Minute(), 0, 0, loc)
			if !cand.After(ref.Add(-2 * time.Minute)) {
				cand = cand.AddDate(0, 0, 1)
			}
			return display, cand.UnixMilli()
		}
	}
	return display, 0
}

// IsBillingQuotaWithoutReset reports whether u looks like a billing/credits
// exhaustion with no reset timestamp (waiting will not lift it).
func IsBillingQuotaWithoutReset(u *UsageLimitInfo) bool {
	return u != nil && u.ResetAt <= 0 && reBillingQuota.MatchString(u.Message)
}

// IncidentKey returns a stable key identifying one usage-limit incident on a
// pane so cancelling or firing an auto-snooze does not re-arm on redecoration.
func (u *UsageLimitInfo) IncidentKey() string {
	if u == nil {
		return ""
	}
	if u.ResetAt > 0 {
		return "at:" + strconv.FormatInt(u.ResetAt/60_000, 10)
	}
	if u.ResetText != "" {
		return "txt:" + strings.ToLower(strings.TrimSpace(u.ResetText))
	}
	return "msg:" + strings.ToLower(strings.TrimSpace(u.Message))
}

// ParseUsageLimitText inspects a single agent error/notice string (from a
// transcript API error or terminal error banner) for a usage-limit message.
func ParseUsageLimitText(text string, now time.Time, knownError bool) *UsageLimitInfo {
	clean := strings.TrimSpace(stripHealthAnsi(text))
	if clean == "" {
		return nil
	}
	if knownError {
		if !reUsageLimitError.MatchString(clean) && !reUsageLimitStrong.MatchString(clean) {
			return nil
		}
	} else {
		if !reUsageLimitStrong.MatchString(clean) {
			return nil
		}
	}
	msg := clean
	if len(msg) > 280 {
		msg = strings.TrimSpace(msg[:280]) + "…"
	}
	resetText, resetAt := ParseResetTime(clean, now)
	return &UsageLimitInfo{
		Message:   msg,
		ResetText: resetText,
		ResetAt:   resetAt,
	}
}

// ParseScreenUsageLimit inspects the tail of a terminal screen (above any live
// prompt box and after the last echoed user message) for an agent usage-limit
// banner (e.g., Codex's "You've hit your usage limit. ... or try again at 3:06 PM.").
func ParseScreenUsageLimit(screen string, now time.Time) *UsageLimitInfo {
	if screen == "" {
		return nil
	}
	rawLines := strings.Split(stripHealthAnsi(screen), "\n")
	lines := make([]string, len(rawLines))
	for i, l := range rawLines {
		lines[i] = strings.TrimSpace(l)
	}
	// Stop above the live prompt / status footer at the bottom of the TUI.
	end := len(lines)
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-10; i-- {
		if reLivePromptRow.MatchString(lines[i]) {
			end = i
			break
		}
	}
	// Walk upward from end collecting up to 12 meaningful lines, stopping at
	// an echoed user message so earlier turns cannot trigger a false positive.
	var tail []string
	for i := end - 1; i >= 0 && len(tail) < 12; i-- {
		l := lines[i]
		if l == "" || isHealthRule(l) {
			continue
		}
		if reSentPromptRow.MatchString(l) || reModelSwitchRow.MatchString(l) {
			break
		}
		tail = append(tail, l)
	}
	if len(tail) == 0 {
		return nil
	}
	// Reverse tail into top-to-bottom reading order.
	for i, j := 0, len(tail)-1; i < j; i, j = i+1, j-1 {
		tail[i], tail[j] = tail[j], tail[i]
	}
	// Scan for a strong usage-limit line or marked error line; join the
	// following wrapped line(s) so "or try again at 3:06 PM." stays attached.
	for i := len(tail) - 1; i >= 0; i-- {
		line := tail[i]
		if !reUsageLimitStrong.MatchString(line) && !reScreenLimitMark.MatchString(line) {
			continue
		}
		parts := []string{strings.TrimLeft(line, "■⚠✕✗•·│ ")}
		for j := i + 1; j < len(tail) && j <= i+3; j++ {
			next := tail[j]
			if reSentPromptRow.MatchString(next) || strings.HasPrefix(next, "Tip:") {
				break
			}
			parts = append(parts, next)
		}
		joined := strings.TrimSpace(strings.Join(parts, " "))
		if info := ParseUsageLimitText(joined, now, reScreenLimitMark.MatchString(line)); info != nil {
			return info
		}
	}
	return nil
}

// looksLikeAnyShellPrompt extends LooksLikeShellPrompt with Windows PowerShell
// and cmd.exe prompts ("PS C:\Users\foo>", "C:\Users\foo>").
func looksLikeAnyShellPrompt(screen string) bool {
	if LooksLikeShellPrompt(screen) {
		return true
	}
	line := jsTrim(lastLine(screen))
	return reWinShellPrompt.MatchString(line)
}

// IsBareShellScreen reports whether screen ends at a bare shell prompt (such as
// ">", "❯", "PS C:\...>", "user@host ~ % ") with no agent composer, footer,
// picker, or permission/question dialog on screen. Used to clear stale
// "blocked" status when a Herdr agent exited/disconnected back to a shell
// without a reconnect banner (Discord: jym).
func IsBareShellScreen(screen string) bool {
	if screen == "" {
		return false
	}
	clean := stripHealthAnsi(screen)
	line := jsTrim(lastLine(clean))
	if line == "" {
		return false
	}
	if !reWinShellPrompt.MatchString(line) {
		if !reStrictShellEnd.MatchString(line) && !reStrictShellHead.MatchString(line) {
			return false
		}
		// Reject XML/HTML closing tags like "</tag>" that end with ">".
		if strings.HasSuffix(line, ">") && strings.Contains(line, "<") {
			return false
		}
	}
	if WaitsOnPerson(clean) || PickerOpen(clean) || InputBoxShows(clean) || ParsePermissionPrompt(clean) != nil {
		return false
	}
	if _, ok := ClaudeComposer(clean); ok {
		return false
	}
	if _, ok := CodexComposer(clean); ok {
		return false
	}
	if _, ok := PiComposer(clean); ok {
		return false
	}
	rawLines := strings.Split(clean, "\n")
	for i, seen := len(rawLines)-1, 0; i >= 0 && seen < 6; i-- {
		t := strings.TrimSpace(rawLines[i])
		if t == "" {
			continue
		}
		seen++
		if reAgentFooterNotice.MatchString(t) {
			return false
		}
	}
	return true
}

// CodexScreenShowsNewSession reports whether a Codex TUI screen shows a freshly
// started empty session (after `/new` or `/clear`) with no conversation turns
// above its composer (Discord: xy). Codex writes no new rollout file until the
// first message is sent, so its screen is what tells Alma it left the old chat.
func CodexScreenShowsNewSession(screen string) bool {
	if screen == "" {
		return false
	}
	clean := stripHealthAnsi(screen)
	if WaitsOnPerson(clean) || PickerOpen(clean) {
		return false
	}
	rows := crlf.Split(clean, -1)
	for i, l := range rows {
		rows[i] = trimEndJS(l)
	}
	composerIdx := -1
	for i := len(rows) - 1; i >= 0; i-- {
		if !codexRow.MatchString(rows[i]) {
			continue
		}
		end := i + 1
		for end < len(rows) && rows[end] != "" {
			end++
		}
		footerOK := true
		for _, l := range rows[end:] {
			if l != "" && !codexLead.MatchString(l) {
				footerOK = false
				break
			}
		}
		if footerOK {
			composerIdx = i
			break
		}
	}
	if composerIdx < 0 {
		return false
	}
	hasBanner := false
	for i := 0; i < composerIdx; i++ {
		trimmed := strings.TrimSpace(rows[i])
		if trimmed == "" {
			continue
		}
		if reCodexTurnRow.MatchString(trimmed) {
			return false
		}
		if reCodexBanner.MatchString(trimmed) {
			hasBanner = true
		}
	}
	if hasBanner {
		return true
	}
	for i := composerIdx + 1; i < len(rows); i++ {
		if reCodexFullContext.MatchString(rows[i]) {
			return true
		}
	}
	return false
}

// ParseScreenDisconnected detects when an agent has disconnected or exited to
// a bare shell prompt and printed a reconnect/resume command (e.g., Codex's
// "Disconnected from this task. Any running work continues. To reconnect, run:
// codex resume <id>" followed by "PS ...>").
func ParseScreenDisconnected(screen string) *DisconnectedInfo {
	if screen == "" {
		return nil
	}
	clean := stripHealthAnsi(screen)
	if !looksLikeAnyShellPrompt(clean) {
		return nil
	}
	rawLines := strings.Split(clean, "\n")
	var tail []string
	// Skip the trailing shell prompt line itself and inspect up to 14 non-empty lines above it.
	seenPrompt := false
	for i := len(rawLines) - 1; i >= 0 && len(tail) < 14; i-- {
		l := strings.TrimSpace(rawLines[i])
		if l == "" {
			continue
		}
		if !seenPrompt {
			seenPrompt = true
			continue
		}
		tail = append(tail, l)
	}
	if len(tail) == 0 {
		return nil
	}
	for i, j := 0, len(tail)-1; i < j; i, j = i+1, j-1 {
		tail[i], tail[j] = tail[j], tail[i]
	}
	block := strings.Join(tail, "\n")

	if m := reCodexResumeCmd.FindStringSubmatch(block); m != nil {
		reason := "Disconnected from task"
		if dm := reCodexDisconnected.FindString(block); dm != "" {
			reason = strings.TrimSpace(dm)
		}
		return &DisconnectedInfo{
			Agent:     "codex",
			SessionID: m[2],
			Command:   strings.TrimSpace(m[1]),
			Reason:    reason,
		}
	}
	if m := reClaudeResumeCmd.FindStringSubmatch(block); m != nil {
		reason := "Session exited"
		if dm := reDisconnectedHint.FindString(block); dm != "" {
			reason = strings.TrimSpace(dm)
		}
		return &DisconnectedInfo{
			Agent:     "claude",
			SessionID: m[2],
			Command:   strings.TrimSpace(m[1]),
			Reason:    reason,
		}
	}
	if reDisconnectedHint.MatchString(block) {
		if m := rePiResumeCmd.FindStringSubmatch(block); m != nil {
			cmd := strings.TrimSpace(m[1])
			agent := "pi"
			if strings.HasPrefix(strings.ToLower(cmd), "omp") {
				agent = "omp"
			}
			return &DisconnectedInfo{
				Agent:     agent,
				SessionID: m[2],
				Command:   cmd,
				Reason:    strings.TrimSpace(reDisconnectedHint.FindString(block)),
			}
		}
	}
	return nil
}

// TranscriptUsageLimit checks the final turn of an agent's transcript for a
// usage-limit error (Claude Code synthetic/API rate_limit message, Codex error
// or exhausted rate_limits on an aborted turn, pi/omp stopReason=error).
// Returns nil once a subsequent user message or normal assistant turn begins.
func TranscriptUsageLimit(agent string, lines []string, now time.Time) *UsageLimitInfo {
	switch agent {
	case "claude":
		return claudeTranscriptUsageLimit(lines, now)
	case "codex":
		return codexTranscriptUsageLimit(lines, now)
	case "pi", "omp":
		return piTranscriptUsageLimit(lines, now)
	}
	return nil
}

func claudeTranscriptUsageLimit(lines []string, now time.Time) *UsageLimitInfo {
	for i := len(lines) - 1; i >= 0; i-- {
		j := parseLine(lines[i])
		if j == nil || j.Val("isSidechain") == true {
			continue
		}
		switch j.Val("type") {
		case "system":
			continue
		case "user":
			if j.Val("isMeta") == true || j.Val("isCompactSummary") == true {
				continue
			}
			// A newer user prompt was sent after any previous limit.
			return nil
		case "assistant":
			msg := objOrEmpty(j.Val("message"))
			var text strings.Builder
			for _, blk := range blockList(msg.Val("content")) {
				if blk.Val("type") == "text" {
					if text.Len() > 0 {
						text.WriteByte(' ')
					}
					text.WriteString(orBlank(blk.Val("text")))
				}
			}
			body := strings.TrimSpace(text.String())
			isApiErr := j.Val("isApiErrorMessage") == true
			apiErr := orBlank(j.Val("apiError"))
			errKind := orBlank(j.Val("error"))
			errType := orBlank(j.Val("apiErrorType"))
			statusNum, _ := numAt(j, "apiErrorStatus")
			synthetic := orBlank(msg.Val("model")) == "<synthetic>"
			limitFlag := isApiErr && (apiErr == "usage_limit_reached" || errKind == "rate_limit" || errType == "rate_limit_error" || statusNum == 429)
			if !limitFlag && !synthetic {
				return nil
			}
			info := ParseUsageLimitText(body, now, limitFlag)
			if info == nil && limitFlag {
				info = &UsageLimitInfo{Message: "Usage limit reached"}
			}
			if info == nil {
				return nil
			}
			// Prefer exact Unix timestamp from quotaLimits.resetsAt / apiErrorParams.rate_limit_info.resetsAt.
			var resetsSec float64
			if q := objOf(j.Val("quotaLimits")); q != nil {
				resetsSec, _ = numAt(q, "resetsAt")
			}
			if resetsSec == 0 {
				if p := objOf(j.Val("apiErrorParams")); p != nil {
					if rl := objOf(p.Val("rate_limit_info")); rl != nil {
						resetsSec, _ = numAt(rl, "resetsAt")
					}
				}
			}
			if resetsSec > 0 {
				ms := int64(math.Round(resetsSec * 1000))
				if resetsSec > 1e12 {
					ms = int64(math.Round(resetsSec))
				}
				info.ResetAt = ms
				if info.ResetText == "" {
					info.ResetText = time.UnixMilli(ms).In(now.Location()).Format("3:04 PM")
				}
			}
			return info
		}
	}
	return nil
}

func codexHasAvailableCredits(rl *jsonx.Object) bool {
	if rl == nil {
		return false
	}
	credits := objOf(rl.Val("credits"))
	if credits == nil {
		return false
	}
	if credits.Val("unlimited") == true {
		return true
	}
	if credits.Val("has_credits") != true {
		return false
	}
	if bal, ok := numAt(credits, "balance"); ok {
		return !math.IsNaN(bal) && !math.IsInf(bal, 0) && bal > 0
	}
	if raw, ok := credits.Val("balance").(string); ok {
		cleaned := strings.TrimSpace(raw)
		cleaned = strings.TrimPrefix(cleaned, "$")
		cleaned = strings.ReplaceAll(cleaned, ",", "")
		if cleaned != "" {
			if n, err := strconv.ParseFloat(cleaned, 64); err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
				return n > 0
			}
		}
	}
	return true
}

func codexTranscriptUsageLimit(lines []string, now time.Time) *UsageLimitInfo {
	sawAborted := false
	sawComplete := false
	sawAssistant := false
	var pendingTokenLimit *UsageLimitInfo
	for i := len(lines) - 1; i >= 0; i-- {
		j := parseLine(lines[i])
		if j == nil {
			continue
		}
		p := objOrEmpty(j.Val("payload"))
		typ := orBlank(p.Val("type"))
		switch j.Val("type") {
		case "event_msg":
			switch typ {
			case "error":
				msg := orBlank(p.Val("message"))
				if info := ParseUsageLimitText(msg, now, true); info != nil {
					return info
				}
				return nil
			case "turn_aborted":
				reason := orBlank(p.Val("reason"))
				msg := orBlank(p.Val("message"))
				if info := ParseUsageLimitText(msg+" "+reason, now, true); info != nil {
					return info
				}
				if strings.EqualFold(strings.TrimSpace(reason), "interrupted") {
					return nil
				}
				sawAborted = true
			case "task_complete":
				sawComplete = true
				if strings.TrimSpace(orBlank(p.Val("last_agent_message"))) != "" {
					sawAssistant = true
				}
			case "task_started", "user_message":
				if sawAssistant {
					return nil
				}
				return pendingTokenLimit
			case "agent_message":
				sawAssistant = true
				if !sawAborted {
					return nil
				}
			case "item_completed":
				if item := objOf(p.Val("item")); item != nil && orBlank(item.Val("type")) == "AgentMessage" {
					sawAssistant = true
					if !sawAborted {
						return nil
					}
				}
			case "token_count":
				if !sawAborted && !sawComplete {
					continue
				}
				rl := objOf(p.Val("rate_limits"))
				if rl == nil {
					continue
				}
				explicitReached := strings.TrimSpace(orBlank(rl.Val("rate_limit_reached_type"))) != "" || rl.Val("spend_control_reached") == true
				if !explicitReached && codexHasAvailableCredits(rl) {
					continue
				}
				for _, slot := range []string{"primary", "secondary"} {
					b := objOf(rl.Val(slot))
					if b == nil {
						continue
					}
					pct, ok := numAt(b, "used_percent")
					if ok && pct >= 100 {
						info := &UsageLimitInfo{Message: "You've hit your usage limit."}
						if r, ok := numAt(b, "resets_at"); ok && r > 0 {
							ms := int64(math.Round(r * 1000))
							if r > 1e12 {
								ms = int64(math.Round(r))
							}
							info.ResetAt = ms
							info.ResetText = time.UnixMilli(ms).In(now.Location()).Format("3:04 PM")
						}
						if explicitReached || sawAborted {
							return info
						}
						if pendingTokenLimit == nil && !sawAssistant {
							pendingTokenLimit = info
						}
						break
					}
				}
			}
		case "response_item":
			if typ == "message" && orBlank(p.Val("role")) == "assistant" {
				sawAssistant = true
				if !sawAborted {
					return nil
				}
			}
		}
	}
	if sawAssistant {
		return nil
	}
	return pendingTokenLimit
}

func piTranscriptUsageLimit(lines []string, now time.Time) *UsageLimitInfo {
	for i := len(lines) - 1; i >= 0; i-- {
		j := parseLine(lines[i])
		if j == nil {
			continue
		}
		if j.Val("type") == "model_change" {
			return nil
		}
		if j.Val("type") != "message" {
			continue
		}
		m := objOrEmpty(j.Val("message"))
		switch m.Val("role") {
		case "user", "toolResult":
			return nil
		case "assistant":
			if m.Val("stopReason") != "error" {
				return nil
			}
			errMsg := orBlank(m.Val("errorMessage"))
			if errMsg == "" {
				for _, blk := range blockList(m.Val("content")) {
					if blk.Val("type") == "text" {
						errMsg += " " + orBlank(blk.Val("text"))
					}
				}
			}
			return ParseUsageLimitText(errMsg, now, true)
		}
	}
	return nil
}
