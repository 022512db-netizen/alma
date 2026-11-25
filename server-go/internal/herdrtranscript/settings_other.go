package herdrtranscript

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
)

// headLineMax is HEAD_LINE_MAX: the most of a pi or Codex file's first
// line AgentSettings reads for the folder.
const headLineMax = 256 * 1024

// head is the file's first line, empty when it has none within headLineMax.
func (t *Transcript) head() ([]byte, error) {
	f, err := os.Open(t.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sz, err := size(f)
	if err != nil {
		return nil, err
	}
	buf, err := readAt(f, 0, min(headLineMax, sz))
	if err != nil {
		return nil, err
	}
	i := bytes.IndexByte(buf, '\n')
	if i < 0 {
		return nil, nil
	}
	return buf[:i], nil
}

// parseLine is parseLine: a line's object, nil when it is not one.
func parseLine(line string) any {
	e, ok := parseJSONString(line)
	if !ok || !isObj(e) {
		return nil
	}
	return e
}

// str is str: a non-empty string, else nil.
func str(v any) *string {
	if s, ok := v.(string); ok && s != "" {
		return &s
	}
	return nil
}

// jsObject is `v && typeof v === 'object'` for a JSON value.
func jsObject(v any) bool {
	if isObj(v) {
		return true
	}
	_, ok := v.([]any)
	return ok
}

func eqStr(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// readPiSettings is readPiSettings: what pi's footer shows, from a pi
// session file.
func readPiSettings(buf, head []byte) *Settings {
	out := &Settings{}
	effortKnown, contextKnown := false, false
	level := func(v any) {
		s := str(v)
		if effortKnown || s == nil {
			return
		}
		if *s == "off" {
			out.Effort = nil
		} else {
			out.Effort = ptr(jsLower(*s))
		}
		effortKnown = true
	}
	end := len(buf)
	for end > 0 && !(out.Model != nil && effortKnown && contextKnown && out.Cwd != nil) {
		start := bytes.LastIndexByte(buf[:end], '\n') + 1
		line := decode(buf[start:end])
		if start > 0 {
			end = start - 1
		} else {
			end = 0
		}
		e := parseLine(line)
		if e == nil {
			continue
		}
		switch get(e, "type") {
		case "session":
			if out.Cwd == nil {
				out.Cwd = str(get(e, "cwd"))
			}
		case "model_change":
			if out.Model == nil {
				out.Model = str(get(e, "modelId"))
			}
		case "thinking_level_change":
			level(get(e, "thinkingLevel"))
		case "compaction":
			contextKnown = true
		case "message":
			m := get(e, "message")
			if !jsObject(m) || !is(m, "role", "assistant") {
				continue
			}
			if out.Model == nil {
				out.Model = str(get(m, "model"))
			}
			level(get(m, "thinkingLevel"))
			if u := get(m, "usage"); !contextKnown && jsObject(u) {
				tokens := tokenCount(get(u, "input")) + tokenCount(get(u, "cacheRead")) + tokenCount(get(u, "cacheWrite"))
				if tokens > 0 {
					out.ContextTokens = &tokens
					contextKnown = true
				}
			}
		}
	}
	if out.Cwd == nil {
		if e := parseLine(decode(head)); is(e, "type", "session") {
			out.Cwd = str(get(e, "cwd"))
		}
	}
	return out
}

// readCodexSettings is readCodexSettings: what Codex's status line shows,
// from a Codex rollout.
func readCodexSettings(buf, head []byte) *Settings {
	out := &Settings{}
	turnKnown, contextKnown := false, false
	end := len(buf)
	for end > 0 && !(turnKnown && contextKnown) {
		start := bytes.LastIndexByte(buf[:end], '\n') + 1
		line := decode(buf[start:end])
		if start > 0 {
			end = start - 1
		} else {
			end = 0
		}
		wanted := (!turnKnown && bytes.Contains([]byte(line), []byte(`"turn_context"`))) ||
			(!contextKnown && (bytes.Contains([]byte(line), []byte(`"token_count"`)) || bytes.Contains([]byte(line), []byte(`"compacted"`))))
		if !wanted {
			continue
		}
		e := parseLine(line)
		p := get(e, "payload")
		if !jsObject(p) {
			continue
		}
		typ := get(e, "type")
		switch {
		case typ == "turn_context" && !turnKnown:
			out.Model = str(get(p, "model"))
			out.Effort = nil
			if ef := str(get(p, "effort")); ef != nil {
				out.Effort = ptr(jsLower(*ef))
			}
			out.Cwd = str(get(p, "cwd"))
			turnKnown = true
		case typ == "compacted":
			contextKnown = true
		case typ == "event_msg" && is(p, "type", "token_count") && !contextKnown:
			tokens := tokenCount(get(get(get(p, "info"), "last_token_usage"), "input_tokens"))
			if tokens > 0 {
				out.ContextTokens = &tokens
				contextKnown = true
			}
		}
	}
	if meta := parseLine(decode(head)); is(meta, "type", "session_meta") && jsObject(get(meta, "payload")) {
		mp := get(meta, "payload")
		if out.Cwd == nil {
			out.Cwd = str(get(mp, "cwd"))
		}
		if eqStr(out.Cwd, str(get(mp, "cwd"))) {
			out.GitBranch = str(get(get(mp, "git"), "branch"))
		}
	}
	return out
}

var (
	reGitDir  = regexp.MustCompile(`(?m)^gitdir:\s*(.+?)\s*$`)
	reHeadRef = regexp.MustCompile(`^ref:\s*refs/heads/(.+?)\s*$`)
)

// gitBranchOf is gitBranchOf: the branch checked out in dir's repository,
// from its HEAD; "" when detached or not a repository.
func gitBranchOf(dir string) string {
	d := dir
	for i := 0; i < 64; i++ {
		dotGit := filepath.Join(d, ".git")
		gitDir := ""
		if st, err := os.Stat(dotGit); err == nil {
			if st.IsDir() {
				gitDir = dotGit
			} else if b, err := os.ReadFile(dotGit); err == nil {
				// A worktree or submodule: ".git" is a file naming the real one.
				if m := reGitDir.FindStringSubmatch(string(b)); m != nil {
					gitDir = m[1]
					if !filepath.IsAbs(gitDir) {
						gitDir = filepath.Join(d, gitDir)
					}
				}
			}
		}
		if gitDir != "" {
			b, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
			if err != nil {
				return ""
			}
			if m := reHeadRef.FindStringSubmatch(string(b)); m != nil {
				return m[1]
			}
			return ""
		}
		up := filepath.Dir(d)
		if up == d {
			return ""
		}
		d = up
	}
	return ""
}
