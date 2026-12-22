package herdrtranscript

// /resume on a Claude Code session that is running in the background does
// not load it into the pane's Claude: that Claude parks its own talk as a
// job and opens the picked job in its agents view, after writing
// `Opening "<name>", running in the background (<job>)` into its own
// transcript. Claude's hooks for the picked session run in that job's
// process, not the pane's, so herdr's agent_session keeps the UUID from
// before /resume and the chat shows only "/resume" and that line
// (Discord: AndyChen1024). The line names the job, and the job's
// state.json names its session.

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	reAttachedJob = regexp.MustCompile(`Opening .{1,600}?, running in the background \(([A-Za-z0-9_-]{4,64})\)`)
	reTalkLine    = regexp.MustCompile(`"type"\s*:\s*"(user|assistant)"`)
)

// attachTail is how much of a transcript's end is read for the line.
const attachTail = 256 << 10

// ClaudeAttachedJob is the job a Claude's transcript last said it opened
// from /resume, when nothing was said in that transcript after it; "" for
// none. Once the talk goes on here, the pane is back on its own session.
func ClaudeAttachedJob(transcript string) string {
	f, err := os.Open(transcript)
	if err != nil {
		return ""
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return ""
	}
	from := fi.Size() - attachTail
	if from < 0 {
		from = 0
	}
	b := make([]byte, fi.Size()-from)
	if _, err := f.ReadAt(b, from); err != nil && err != io.EOF {
		return ""
	}
	lines := strings.Split(string(b), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		if m := reAttachedJob.FindStringSubmatch(line); m != nil {
			return m[1]
		}
		if reTalkLine.MatchString(line) {
			return ""
		}
	}
	return ""
}

// ClaudeConfigOfTranscript is the Claude config folder a transcript is in
// (<config>/projects/<folder>/<id>.jsonl); "" when it is laid out otherwise.
func ClaudeConfigOfTranscript(transcript string) string {
	projects := filepath.Dir(filepath.Dir(transcript))
	if filepath.Base(projects) != "projects" {
		return ""
	}
	return filepath.Dir(projects)
}

// ClaudeAttached remembers, by transcript size and time, which session a
// Claude pane shows after /resume opened a background job.
type ClaudeAttached struct {
	Home   string
	EnvDir string

	mu      sync.Mutex
	seen    map[string]attachSeen
	missing map[string]time.Time // session → when no transcript was found
}

type attachSeen struct {
	size    int64
	mtimeNs int64
	session string
}

// Session is the session a Claude pane whose agent_session is session (in
// folder cwd) shows instead; "" when it shows that one.
func (a *ClaudeAttached) Session(session, cwd string) string {
	if !ValidSessionID(session) {
		return ""
	}
	// Looking for a transcript not in cwd's folder reads every project
	// folder, so one not found is looked for again only after a while.
	a.mu.Lock()
	missed, wasMissing := a.missing[session]
	a.mu.Unlock()
	if wasMissing && time.Since(missed) < 30*time.Second {
		return ""
	}
	path := FindClaudeTranscript(session, cwd, a.Home, nil, a.EnvDir)
	if path == "" {
		a.mu.Lock()
		if a.missing == nil || len(a.missing) > 256 {
			a.missing = map[string]time.Time{}
		}
		a.missing[session] = time.Now()
		a.mu.Unlock()
		return ""
	}
	fi, err := os.Stat(path)
	if err != nil {
		return ""
	}
	a.mu.Lock()
	if s, ok := a.seen[path]; ok && s.size == fi.Size() && s.mtimeNs == fi.ModTime().UnixNano() {
		a.mu.Unlock()
		return s.session
	}
	a.mu.Unlock()
	shown := ""
	if job := ClaudeAttachedJob(path); job != "" {
		for _, dir := range uniqNonEmpty([]string{ClaudeConfigOfTranscript(path), a.EnvDir, filepath.Join(a.Home, ".claude")}) {
			for _, j := range ClaudeJobs(dir) {
				if j.Short == job && j.SessionID != session && FindClaudeTranscript(j.SessionID, cwd, a.Home, []string{dir}, a.EnvDir) != "" {
					shown = j.SessionID
					break
				}
			}
			if shown != "" {
				break
			}
		}
	}
	a.mu.Lock()
	if a.seen == nil {
		a.seen = map[string]attachSeen{}
	}
	if len(a.seen) > 256 {
		a.seen = map[string]attachSeen{}
	}
	a.seen[path] = attachSeen{size: fi.Size(), mtimeNs: fi.ModTime().UnixNano(), session: shown}
	a.mu.Unlock()
	return shown
}
