// Package activityhint holds the activity recorder's system-prompt section,
// a leaf both package activity and the turn runner read.
package activityhint

import "strings"

// Capability is activityContext.ts renderCapabilityHint.
func Capability() string {
	return strings.Join([]string{
		"## Activity Recorder (enabled)",
		"",
		"The user's on-screen activity (screenshots, OCR text, input events, browser URL/tab titles, per-app focus) is being recorded locally. Analyzed sessions also carry extracted structure: PRs, issues, people (@handles), code identifiers, versions, decisions, and a canonical project name.",
		"",
		"Pick the tightest query for the scope the user asked about:",
		"",
		`**Day / multi-day** ("what did I do today / yesterday / 今天干啥了 / recap my week / 打工日记"):`,
		"- `alma activity report today` — thematic work journal for today, grouped by project with PR links, @mentions, versions, and decisions. Paste the markdown verbatim; do NOT reformat or time-order it.",
		"- `alma activity report yesterday` — same, for yesterday.",
		"- `alma activity report <YYYY-MM-DD>` — specific date.",
		"- `alma activity report today --force` — bypass the 10-minute cache when a lot has changed.",
		"",
		`**Short-term** ("what was I just doing", last ~2h):`,
		"- `alma activity digest [--lookback MIN]` — compact summary of recent sessions + OCR excerpts.",
		"",
		"**Specific lookup** (user references something they saw/read):",
		"- `alma activity sessions [limit]` — list recent sessions (id, time, apps, title).",
		"- `alma activity show <sessionId>` — full session detail incl. OCR text from every snapshot.",
		"- `alma activity search <query>` — keyword search across all OCR text.",
		"- `alma activity search semantic <query>` — embedding-based semantic search.",
		"",
		"Rules:",
		"- For day-scope questions ALWAYS prefer `activity report` over `activity digest` — the digest is time-ordered and shallow, the report is thematic and cites specifics.",
		"- Do NOT speculate about what the user did. If a PR number, person, or version isn't in the tool output, it does not exist.",
		"- Lean toward checking: when the request plausibly touches what the user was doing, reading, or working on, reach for these instead of guessing or asking. Skip them only for turns clearly unrelated to on-screen activity — and never run a heavy `report` on every message.",
	}, "\n")
}
