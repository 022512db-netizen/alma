package remoteacp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

const (
	maxReadBytes      = 40 * 1024
	maxCmdOutputBytes = 32 * 1024
	maxGrepFileBytes  = 1024 * 1024
	maxScanDuration   = 15 * time.Second
)

var bridgeSkipDirs = map[string]bool{
	".git":                 true,
	"node_modules":         true,
	"__pycache__":          true,
	".venv":                true,
	"venv":                 true,
	"target":               true,
	"build":                true,
	"dist":                 true,
	".next":                true,
	".nuxt":                true,
	".turbo":               true,
	".gradle":              true,
	".idea":                true,
	".cache":               true,
	".alma-snapshots":      true,
	".cosmic-runtime":      true,
	"script_modules":       true,
	"script_modules_cache": true,
	"filestorage":          true,
	"logs":                 true,
	"out":                  true,
	"coverage":             true,
	"vendor":               true,
	"tmp":                  true,
	".tmp":                 true,
	"__MACOSX":             true,
}

var bridgeBinaryExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".bmp": true, ".ico": true, ".webp": true, ".svgz": true,
	".pdf": true, ".zip": true, ".jar": true, ".war": true, ".ear": true, ".class": true, ".tar": true, ".gz": true, ".tgz": true, ".7z": true, ".rar": true,
	".exe": true, ".dll": true, ".so": true, ".dylib": true, ".bin": true, ".dat": true, ".db": true, ".sqlite": true, ".sqlite3": true,
	".woff": true, ".woff2": true, ".ttf": true, ".eot": true, ".otf": true,
	".mp3": true, ".mp4": true, ".wav": true, ".avi": true, ".mov": true, ".mkv": true,
	".pyc": true, ".pyo": true, ".o": true, ".obj": true, ".a": true, ".lib": true, ".wasm": true, ".map": true, ".lockb": true,
	".xlsx": true, ".xls": true, ".docx": true, ".doc": true, ".pptx": true, ".ppt": true,
}

var (
	scanSem          = make(chan struct{}, 2)
	almaSpecURLRe    = regexp.MustCompile(`http://(?:localhost|127\.0\.0\.1):[0-9]+`)
	loopbackClient   = &http.Client{Transport: &http.Transport{Proxy: nil}}
	validAlmaEfforts = map[string]bool{
		"off": true, "low": true, "medium": true, "high": true,
		"xhigh": true, "max": true, "ultra": true, "persistent": true,
	}
)

type cmdTracker struct {
	mu   sync.Mutex
	cmds map[*exec.Cmd]struct{}
}

func newCmdTracker() *cmdTracker {
	return &cmdTracker{cmds: make(map[*exec.Cmd]struct{})}
}

func (t *cmdTracker) add(cmd *exec.Cmd) {
	if t == nil || cmd == nil {
		return
	}
	t.mu.Lock()
	t.cmds[cmd] = struct{}{}
	t.mu.Unlock()
}

func (t *cmdTracker) remove(cmd *exec.Cmd) {
	if t == nil || cmd == nil {
		return
	}
	t.mu.Lock()
	delete(t.cmds, cmd)
	t.mu.Unlock()
}

func (t *cmdTracker) killAll() {
	if t == nil {
		return
	}
	t.mu.Lock()
	list := make([]*exec.Cmd, 0, len(t.cmds))
	for cmd := range t.cmds {
		list = append(list, cmd)
	}
	t.mu.Unlock()
	for _, cmd := range list {
		killProcessTree(cmd, nil)
	}
}

// ToolExecContext 描述本地工具执行所需的目录、Shell 与 Alma 上下文。
type ToolExecContext struct {
	Root                 string
	AllowExec            bool
	ShellName            string
	ShellExe             string
	AlmaAPIURL           string
	AlmaThreadID         string
	AlmaParentToolCallID string
	AlmaACPProviderID    string
	BaseEnv              []string
	tracker              *cmdTracker
}

func setEnvKV(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		k, _, ok := strings.Cut(kv, "=")
		if ok && strings.EqualFold(k, key) {
			if !replaced {
				out = append(out, key+"="+value)
				replaced = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !replaced {
		out = append(out, key+"="+value)
	}
	return out
}

func sanitizeCommandEnv(base []string) []string {
	if base == nil {
		base = os.Environ()
	}
	out := make([]string, 0, len(base)+2)
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if strings.Contains(strings.ToUpper(k), "TOKEN") {
			continue
		}
		out = append(out, kv)
	}
	out = setEnvKV(out, "PYTHONIOENCODING", "utf-8")
	out = setEnvKV(out, "PYTHONUTF8", "1")
	return out
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func safeResolve(root, rel string) (string, error) {
	cleanRel := strings.TrimSpace(rel)
	if cleanRel == "" {
		cleanRel = "."
	}
	cleanRel = expandHome(cleanRel)
	if filepath.IsAbs(cleanRel) {
		return filepath.Abs(filepath.Clean(cleanRel))
	}
	return filepath.Abs(filepath.Join(root, cleanRel))
}

func displayPath(root, target string) string {
	if rel, err := filepath.Rel(root, target); err == nil {
		if rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "..") {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(target)
}

func hasNullBytePrefix(raw []byte) bool {
	limit := len(raw)
	if limit > 4096 {
		limit = 4096
	}
	return bytes.IndexByte(raw[:limit], 0) >= 0
}

func decodeGB18030Strict(raw []byte) (string, bool) {
	dec, err := simplifiedchinese.GB18030.NewDecoder().Bytes(raw)
	if err != nil {
		return "", false
	}
	if bytes.ContainsRune(dec, utf8.RuneError) {
		return "", false
	}
	return string(dec), true
}

func readTextSmart(path string) (string, string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	if hasNullBytePrefix(raw) {
		return "", "", errors.New("该文件看起来是二进制文件，不支持按文本读取")
	}
	if bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		if rest := raw[3:]; utf8.Valid(rest) {
			return string(rest), "utf-8-sig", nil
		}
	}
	if utf8.Valid(raw) {
		return string(raw), "utf-8", nil
	}
	if txt, ok := decodeGB18030Strict(raw); ok {
		return txt, "gb18030", nil
	}
	return strings.ToValidUTF8(string(raw), "\uFFFD"), "utf-8", nil
}

func encodeTextSmart(text, enc string) ([]byte, error) {
	switch enc {
	case "utf-8-sig":
		out := make([]byte, 3+len(text))
		copy(out, []byte{0xEF, 0xBB, 0xBF})
		copy(out[3:], text)
		return out, nil
	case "gb18030":
		return simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(text))
	default:
		return []byte(text), nil
	}
}

func decodeCmdBytes(raw []byte) string {
	if utf8.Valid(raw) {
		return string(raw)
	}
	if txt, ok := decodeGB18030Strict(raw); ok {
		return txt
	}
	return strings.ToValidUTF8(string(raw), "\uFFFD")
}

func splitLinesPreserve(text string) []string {
	if text == "" {
		return nil
	}
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	norm = strings.TrimSuffix(norm, "\n")
	if norm == "" {
		return []string{""}
	}
	return strings.Split(norm, "\n")
}

func argString(args map[string]any, key, def string) string {
	if args == nil {
		return def
	}
	v, ok := args[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case string:
		return t
	default:
		return fmt.Sprint(t)
	}
}

func argBool(args map[string]any, key string, def bool) bool {
	if args == nil {
		return def
	}
	v, ok := args[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return parseBoolFlag(t, def)
	case float64:
		return t != 0
	case int:
		return t != 0
	default:
		return def
	}
}

func argInt(args map[string]any, key string, def int) int {
	if args == nil {
		return def
	}
	v, ok := args[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return n
		}
		return def
	default:
		return def
	}
}

func clampInt(v, minV, maxV int) int {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func fnmatchLower(pattern, target string) bool {
	p := []rune(strings.ToLower(pattern))
	s := []rune(strings.ToLower(target))
	return matchRunes(p, s)
}

func matchRunes(p, s []rune) bool {
	for len(p) > 0 {
		switch p[0] {
		case '*':
			for len(p) > 1 && p[1] == '*' {
				p = p[1:]
			}
			if len(p) == 1 {
				return true
			}
			for i := 0; i <= len(s); i++ {
				if matchRunes(p[1:], s[i:]) {
					return true
				}
			}
			return false
		case '?':
			if len(s) == 0 {
				return false
			}
			p = p[1:]
			s = s[1:]
		case '[':
			if len(s) == 0 {
				return false
			}
			end := -1
			for i := 1; i < len(p); i++ {
				if p[i] == ']' && i > 1 {
					end = i
					break
				}
			}
			if end < 0 {
				if p[0] != s[0] {
					return false
				}
				p = p[1:]
				s = s[1:]
				continue
			}
			classSpec := p[1:end]
			negate := false
			if len(classSpec) > 0 && (classSpec[0] == '!' || classSpec[0] == '^') {
				negate = true
				classSpec = classSpec[1:]
			}
			matched := false
			ch := s[0]
			for i := 0; i < len(classSpec); i++ {
				if i+2 < len(classSpec) && classSpec[i+1] == '-' {
					if ch >= classSpec[i] && ch <= classSpec[i+2] {
						matched = true
					}
					i += 2
				} else if ch == classSpec[i] {
					matched = true
				}
			}
			if negate {
				matched = !matched
			}
			if !matched {
				return false
			}
			p = p[end+1:]
			s = s[1:]
		default:
			if len(s) == 0 || p[0] != s[0] {
				return false
			}
			p = p[1:]
			s = s[1:]
		}
	}
	return len(s) == 0
}

// ExecuteTool 分发并执行指定的本地工作区或 Alma 工具。
func ExecuteTool(ctx context.Context, tctx ToolExecContext, tool string, args map[string]any) (bool, string) {
	var (
		out string
		err error
	)
	switch tool {
	case "workpc_list_dir":
		out, err = toolListDir(tctx.Root, args)
	case "workpc_find_files":
		out, err = toolFindFiles(ctx, tctx.Root, args)
	case "workpc_grep":
		out, err = toolGrep(ctx, tctx.Root, args)
	case "workpc_read_file":
		out, err = toolReadFile(tctx.Root, args)
	case "workpc_edit_file":
		out, err = toolEditFile(tctx.Root, args)
	case "workpc_write_file":
		out, err = toolWriteFile(tctx.Root, args)
	case "workpc_run_command":
		out, err = toolRunCommand(ctx, tctx, args)
	case "workpc_alma_task":
		out, err = toolAlmaTask(ctx, tctx, args)
	case "workpc_alma_task_output":
		out, err = toolAlmaTaskOutput(ctx, tctx, args)
	default:
		return false, fmt.Sprintf("未知本地工具：%s", tool)
	}
	if err != nil {
		return false, err.Error()
	}
	return true, out
}

func toolListDir(root string, args map[string]any) (string, error) {
	rawPath := argString(args, "path", ".")
	target, err := safeResolve(root, rawPath)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("目录不存在：%s", rawPath)
		}
		return "", err
	}
	if !st.IsDir() {
		return "", fmt.Errorf("不是目录：%s", rawPath)
	}
	maxDepth := clampInt(argInt(args, "depth", 2), 1, 5)
	maxEntries := clampInt(argInt(args, "max_entries", 200), 10, 500)

	var lines []string
	truncated := false
	var walk func(cur string, depth int, prefix string)
	walk = func(cur string, depth int, prefix string) {
		if depth > maxDepth || truncated {
			return
		}
		entries, rerr := os.ReadDir(cur)
		if rerr != nil {
			return
		}
		sort.Slice(entries, func(i, j int) bool {
			di, dj := entries[i].IsDir(), entries[j].IsDir()
			if di != dj {
				return di
			}
			return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
		})
		for _, ent := range entries {
			if bridgeSkipDirs[ent.Name()] {
				continue
			}
			if len(lines) >= maxEntries {
				truncated = true
				return
			}
			full := filepath.Join(cur, ent.Name())
			rel := displayPath(root, full)
			if ent.IsDir() {
				lines = append(lines, fmt.Sprintf("%s%s/", prefix, rel))
				walk(full, depth+1, prefix+"  ")
			} else {
				var sz int64
				if info, serr := ent.Info(); serr == nil {
					sz = info.Size()
				}
				lines = append(lines, fmt.Sprintf("%s%s (%d B)", prefix, rel, sz))
			}
		}
	}

	walk(target, 1, "")
	if len(lines) == 0 {
		return "（目录为空）", nil
	}
	out := strings.Join(lines, "\n")
	if truncated {
		out += fmt.Sprintf("\n...（已达上限 %d 条，可指定子目录缩小范围）", maxEntries)
	}
	return out, nil
}

func toolFindFiles(ctx context.Context, root string, args map[string]any) (string, error) {
	rawPath := argString(args, "path", ".")
	base, err := safeResolve(root, rawPath)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(base)
	if err != nil || !st.IsDir() {
		return "", fmt.Errorf("目录不存在：%s", rawPath)
	}
	pattern := strings.TrimSpace(argString(args, "pattern", "*"))
	if pattern == "" {
		pattern = "*"
	}
	maxResults := clampInt(argInt(args, "max_results", 100), 1, 300)
	hasGlob := strings.ContainsAny(pattern, "*?[")
	patLower := strings.ToLower(pattern)

	select {
	case scanSem <- struct{}{}:
		defer func() { <-scanSem }()
	case <-ctx.Done():
		return "", ctx.Err()
	}

	deadline := time.Now().Add(maxScanDuration)
	stack := []string{base}
	var matches []string
	timedOut := false

	for len(stack) > 0 && len(matches) < maxResults {
		if time.Now().After(deadline) || ctx.Err() != nil {
			timedOut = true
			break
		}
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		entries, rerr := os.ReadDir(cur)
		if rerr != nil {
			continue
		}
		var dirs []string
		var files []os.DirEntry
		for _, ent := range entries {
			if ent.Type()&os.ModeSymlink != 0 {
				continue
			}
			if ent.IsDir() {
				if !bridgeSkipDirs[ent.Name()] {
					dirs = append(dirs, filepath.Join(cur, ent.Name()))
				}
			} else {
				files = append(files, ent)
			}
		}
		sort.Slice(files, func(i, j int) bool {
			return strings.ToLower(files[i].Name()) < strings.ToLower(files[j].Name())
		})
		for _, ent := range files {
			full := filepath.Join(cur, ent.Name())
			rel := displayPath(root, full)
			var hit bool
			if hasGlob {
				hit = fnmatchLower(patLower, ent.Name()) || fnmatchLower(patLower, rel)
			} else {
				hit = strings.Contains(strings.ToLower(rel), patLower)
			}
			if hit {
				matches = append(matches, rel)
				if len(matches) >= maxResults {
					return strings.Join(matches, "\n") + fmt.Sprintf("\n...（已达上限 %d 条）", maxResults), nil
				}
			}
		}
		sort.Slice(dirs, func(i, j int) bool {
			return strings.ToLower(filepath.Base(dirs[i])) > strings.ToLower(filepath.Base(dirs[j]))
		})
		stack = append(stack, dirs...)
	}

	if len(matches) == 0 {
		if timedOut {
			return "扫描超时（15s），请指定更精确的子目录缩小范围。", nil
		}
		return "未找到匹配的文件。", nil
	}
	out := strings.Join(matches, "\n")
	if timedOut {
		out += "\n...（已达 15s 扫描保护上限，可指定子目录缩小范围）"
	}
	return out, nil
}

func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func clipGrepSnippet(line string) string {
	s := strings.TrimRight(line, " \t\r")
	runes := []rune(s)
	if len(runes) > 240 {
		return string(runes[:237]) + "..."
	}
	return s
}

func toolGrep(ctx context.Context, root string, args map[string]any) (string, error) {
	pattern := argString(args, "pattern", "")
	if pattern == "" {
		return "", errors.New("参数 `pattern` 不能为空")
	}
	rawPath := argString(args, "path", ".")
	base, err := safeResolve(root, rawPath)
	if err != nil {
		return "", err
	}
	useRegex := argBool(args, "regex", false)
	caseSensitive := argBool(args, "case_sensitive", false)
	globFilter := strings.ToLower(strings.TrimSpace(argString(args, "glob", "")))
	maxResults := clampInt(argInt(args, "max_results", 80), 1, 200)

	expr := pattern
	if !useRegex {
		expr = regexp.QuoteMeta(pattern)
	}
	if !caseSensitive {
		expr = "(?i)" + expr
	}
	rx, err := regexp.Compile(expr)
	if err != nil {
		return "", fmt.Errorf("无效正则表达式：%w", err)
	}

	var asciiNeedle []byte
	if !useRegex && isASCIIString(pattern) {
		if caseSensitive {
			asciiNeedle = []byte(pattern)
		} else {
			asciiNeedle = []byte(strings.ToLower(pattern))
		}
	}

	var hits []string
	timedOut := false

	searchFile := func(fp string, knownSize int64) bool {
		ext := strings.ToLower(filepath.Ext(fp))
		if bridgeBinaryExts[ext] && globFilter == "" {
			return false
		}
		sz := knownSize
		if sz < 0 {
			info, serr := os.Stat(fp)
			if serr != nil {
				return false
			}
			sz = info.Size()
		}
		if sz <= 0 || sz > maxGrepFileBytes {
			return false
		}
		raw, rerr := os.ReadFile(fp)
		if rerr != nil || hasNullBytePrefix(raw) {
			return false
		}
		if asciiNeedle != nil {
			hay := raw
			if !caseSensitive {
				hay = bytes.ToLower(raw)
			}
			if !bytes.Contains(hay, asciiNeedle) {
				return false
			}
		}
		var text string
		switch {
		case bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) && utf8.Valid(raw[3:]):
			text = string(raw[3:])
		case utf8.Valid(raw):
			text = string(raw)
		default:
			if dec, ok := decodeGB18030Strict(raw); ok {
				text = dec
			} else {
				text = strings.ToValidUTF8(string(raw), "\uFFFD")
			}
		}
		if !rx.MatchString(text) {
			return false
		}
		rel := displayPath(root, fp)
		lines := splitLinesPreserve(text)
		for idx, line := range lines {
			if rx.MatchString(line) {
				hits = append(hits, fmt.Sprintf("%s:%d: %s", rel, idx+1, clipGrepSnippet(line)))
				if len(hits) >= maxResults {
					return true
				}
			}
		}
		return false
	}

	select {
	case scanSem <- struct{}{}:
		defer func() { <-scanSem }()
	case <-ctx.Done():
		return "", ctx.Err()
	}

	deadline := time.Now().Add(maxScanDuration)
	st, err := os.Stat(base)
	if err != nil {
		return "", fmt.Errorf("路径不存在：%s", rawPath)
	}
	if !st.IsDir() {
		searchFile(base, st.Size())
	} else {
		stack := []string{base}
		done := false
		for len(stack) > 0 && !done {
			if time.Now().After(deadline) || ctx.Err() != nil {
				timedOut = true
				break
			}
			cur := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			entries, rerr := os.ReadDir(cur)
			if rerr != nil {
				continue
			}
			var dirs []string
			var files []os.DirEntry
			for _, ent := range entries {
				if ent.Type()&os.ModeSymlink != 0 {
					continue
				}
				if ent.IsDir() {
					if !bridgeSkipDirs[ent.Name()] {
						dirs = append(dirs, filepath.Join(cur, ent.Name()))
					}
				} else {
					files = append(files, ent)
				}
			}
			sort.Slice(files, func(i, j int) bool {
				return strings.ToLower(files[i].Name()) < strings.ToLower(files[j].Name())
			})
			for _, ent := range files {
				if time.Now().After(deadline) || ctx.Err() != nil {
					timedOut = true
					done = true
					break
				}
				if globFilter != "" && !fnmatchLower(globFilter, ent.Name()) {
					continue
				}
				info, ierr := ent.Info()
				if ierr != nil {
					continue
				}
				if searchFile(filepath.Join(cur, ent.Name()), info.Size()) {
					done = true
					break
				}
			}
			sort.Slice(dirs, func(i, j int) bool {
				return strings.ToLower(filepath.Base(dirs[i])) > strings.ToLower(filepath.Base(dirs[j]))
			})
			stack = append(stack, dirs...)
		}
	}

	if len(hits) == 0 {
		if timedOut {
			return "搜索超时（15s），未在已扫描文件中找到匹配，请指定更精确的子目录缩小范围。", nil
		}
		return "未找到匹配内容。", nil
	}
	out := strings.Join(hits, "\n")
	if len(hits) >= maxResults {
		out += fmt.Sprintf("\n...（已达上限 %d 条）", maxResults)
	} else if timedOut {
		out += "\n...（已达 15s 扫描保护上限，可指定子目录缩小范围）"
	}
	return out, nil
}

func toolReadFile(root string, args map[string]any) (string, error) {
	relArg := argString(args, "path", "")
	fp, err := safeResolve(root, relArg)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(fp)
	if err != nil || st.IsDir() {
		return "", fmt.Errorf("文件不存在：%s", relArg)
	}
	startLine := argInt(args, "start_line", 1)
	if startLine < 1 {
		startLine = 1
	}
	endLine := argInt(args, "end_line", startLine+299)
	if endLine < startLine {
		endLine = startLine
	}

	text, enc, err := readTextSmart(fp)
	if err != nil {
		return "", err
	}
	allLines := splitLinesPreserve(text)
	total := len(allLines)

	var outLines []string
	byteCount := 0
	truncated := false
	if startLine <= total {
		last := endLine
		if last > total {
			last = total
		}
		for idx := startLine; idx <= last; idx++ {
			formatted := fmt.Sprintf("%d: %s", idx, allLines[idx-1])
			b := len(formatted) + 1
			if byteCount+b > maxReadBytes {
				truncated = true
				break
			}
			outLines = append(outLines, formatted)
			byteCount += b
		}
	}

	rel := displayPath(root, fp)
	actualEnd := startLine - 1
	if len(outLines) > 0 {
		actualEnd = startLine + len(outLines) - 1
	}
	header := fmt.Sprintf("[%s | lines %d-%d of %d | encoding=%s]", rel, startLine, actualEnd, total, enc)
	body := strings.Join(outLines, "\n")
	if truncated {
		body += "\n...（已按 40KB 上限截断，可调大 start_line 分段继续读取）"
	}
	return header + "\n" + body, nil
}

func normalizeEOL(s, eol string) string {
	norm := strings.ReplaceAll(s, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	if eol != "\n" {
		norm = strings.ReplaceAll(norm, "\n", eol)
	}
	return norm
}

func toolEditFile(root string, args map[string]any) (string, error) {
	relArg := argString(args, "path", "")
	rawTarget, okT := args["target"].(string)
	if !okT || rawTarget == "" {
		return "", errors.New("参数 `target` 必须是非空字符串")
	}
	rawReplacement, okR := args["replacement"].(string)
	if !okR {
		return "", errors.New("参数 `replacement` 必须是字符串")
	}
	replaceAll := argBool(args, "replace_all", false)

	fp, err := safeResolve(root, relArg)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(fp)
	if err != nil || st.IsDir() {
		return "", fmt.Errorf("文件不存在：%s", relArg)
	}
	text, enc, err := readTextSmart(fp)
	if err != nil {
		return "", err
	}

	fileEOL := "\n"
	if strings.Contains(text, "\r\n") {
		fileEOL = "\r\n"
	}
	matchTarget := rawTarget
	matchReplacement := rawReplacement
	count := strings.Count(text, matchTarget)
	if count == 0 {
		normTarget := normalizeEOL(rawTarget, fileEOL)
		if normTarget != rawTarget {
			count = strings.Count(text, normTarget)
			if count > 0 {
				matchTarget = normTarget
				matchReplacement = normalizeEOL(rawReplacement, fileEOL)
			}
		}
	} else if fileEOL == "\r\n" && strings.Contains(matchReplacement, "\n") && !strings.Contains(matchReplacement, "\r\n") {
		matchReplacement = normalizeEOL(matchReplacement, "\r\n")
	}

	if count == 0 {
		return "", errors.New("未在文件中找到完全匹配的 `target` 文本，请先读取文件确认上下文和缩进")
	}
	if count > 1 && !replaceAll {
		return "", fmt.Errorf("`target` 在文件中匹配了 %d 处，请补充更多上下文使其唯一，或传 replace_all=true", count)
	}

	var newText string
	replacedN := 1
	if replaceAll {
		newText = strings.ReplaceAll(text, matchTarget, matchReplacement)
		replacedN = count
	} else {
		newText = strings.Replace(text, matchTarget, matchReplacement, 1)
	}

	encoded, err := encodeTextSmart(newText, enc)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(fp, encoded, 0o644); err != nil {
		return "", err
	}

	rel := displayPath(root, fp)
	return fmt.Sprintf("已修改 %s（替换 %d 处，总字符数 %d -> %d，编码=%s）。", rel, replacedN, utf8.RuneCountInString(text), utf8.RuneCountInString(newText), enc), nil
}

func toolWriteFile(root string, args map[string]any) (string, error) {
	relArg := argString(args, "path", "")
	content, ok := args["content"].(string)
	if !ok {
		return "", errors.New("参数 `content` 必须是字符串")
	}
	overwrite := argBool(args, "overwrite", true)
	appendMode := argBool(args, "append", false)

	fp, err := safeResolve(root, relArg)
	if err != nil {
		return "", err
	}
	if _, serr := os.Stat(fp); serr == nil && !overwrite && !appendMode {
		return "", fmt.Errorf("文件已存在且 overwrite=false：%s", relArg)
	}
	if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
		return "", err
	}

	flags := os.O_CREATE | os.O_WRONLY
	if appendMode {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(fp, flags, 0o644)
	if err != nil {
		return "", err
	}
	_, werr := io.WriteString(f, content)
	cerr := f.Close()
	if werr != nil {
		return "", werr
	}
	if cerr != nil {
		return "", cerr
	}

	rel := displayPath(root, fp)
	action := "写入"
	if appendMode {
		action = "追加写入"
	}
	return fmt.Sprintf("已%s %s（%d 字节）。", action, rel, len(content)), nil
}

func truncateUTF8Bytes(s string, maxBytes int) (string, bool) {
	if len(s) <= maxBytes {
		return s, false
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

func toolRunCommand(ctx context.Context, tctx ToolExecContext, args map[string]any) (string, error) {
	if !tctx.AllowExec {
		return "", errors.New("当前客户端禁用了命令执行")
	}
	command := strings.TrimSpace(argString(args, "command", ""))
	if command == "" {
		return "", errors.New("参数 `command` 不能为空")
	}
	rawCwd := argString(args, "cwd", ".")
	cwd, err := safeResolve(tctx.Root, rawCwd)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(cwd); err != nil || !st.IsDir() {
		return "", fmt.Errorf("工作目录不存在：%s", rawCwd)
	}
	timeoutSec := clampInt(argInt(args, "timeout_sec", 60), 5, 300)

	shellName := tctx.ShellName
	shellExe := tctx.ShellExe
	if shellName == "" {
		if resolvedName, resolvedExe, rerr := resolveShell("auto"); rerr == nil {
			shellName, shellExe = resolvedName, resolvedExe
		} else {
			shellName = "sh"
		}
	}

	exe, cmdArgs := buildShellCommand(shellName, shellExe, command)
	env := augmentShellEnv(sanitizeCommandEnv(tctx.BaseEnv), shellName, shellExe)

	cmd := exec.Command(exe, cmdArgs...)
	cmd.Dir = cwd
	cmd.Env = env
	cmd.SysProcAttr = platformSysProcAttr()

	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf

	start := time.Now()
	if err := cmd.Start(); err != nil {
		return "", err
	}
	tctx.tracker.add(cmd)
	defer tctx.tracker.remove(cmd)

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	timer := time.NewTimer(time.Duration(timeoutSec) * time.Second)
	defer timer.Stop()

	var waitErr error
	select {
	case waitErr = <-waitDone:
	case <-timer.C:
		killProcessTree(cmd, nil)
		select {
		case <-waitDone:
		case <-time.After(2 * time.Second):
		}
		return "", fmt.Errorf("命令执行超过 %d 秒已强行终止整棵子进程树", timeoutSec)
	case <-ctx.Done():
		killProcessTree(cmd, nil)
		select {
		case <-waitDone:
		case <-time.After(2 * time.Second):
		}
		return "", ctx.Err()
	}

	exitCode := 0
	if waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
		}
	}

	elapsed := time.Since(start).Seconds()
	outTxt := decodeCmdBytes(outBuf.Bytes())
	errTxt := decodeCmdBytes(errBuf.Bytes())
	combined := outTxt
	if errTxt != "" {
		if combined != "" && !strings.HasSuffix(combined, "\n") {
			combined += "\n"
		}
		combined += "[stderr]\n" + errTxt
	}
	if cut, truncated := truncateUTF8Bytes(combined, maxCmdOutputBytes); truncated {
		combined = cut + "\n...（输出已截断至 32KB）"
	}
	if combined == "" {
		combined = "（无输出）"
	}
	relCwd := displayPath(tctx.Root, cwd)
	return fmt.Sprintf("[exit_code=%d | shell=%s | cwd=%s | elapsed=%.2fs]\n%s", exitCode, shellName, relCwd, elapsed, combined), nil
}

func resolveAlmaAPIURL(tctx ToolExecContext) string {
	if s := strings.TrimRight(strings.TrimSpace(tctx.AlmaAPIURL), "/"); s != "" {
		return s
	}
	env := tctx.BaseEnv
	if env == nil {
		env = os.Environ()
	}
	raw, _ := envLookup(env, "ALMA_API_URL")
	port, _ := envLookup(env, "ALMA_API_PORT", "ALMA_PORT")
	if api := normalizeLocalAPIURL(raw, port); api != "" {
		return api
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		specPath := filepath.Join(home, ".config", "alma", "api-spec.md")
		if b, rerr := os.ReadFile(specPath); rerr == nil {
			if m := almaSpecURLRe.FindString(string(b)); m != "" {
				return m
			}
		}
	}
	return ""
}

func loopbackGetJSON(ctx context.Context, rawURL string, timeout time.Duration, dst any) error {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	resp, err := loopbackClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return &httpStatusError{statusCode: resp.StatusCode}
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4*1024*1024)).Decode(dst)
}

func invokeAlmaTool(ctx context.Context, apiURL string, timeout time.Duration, body any) (string, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, apiURL+"/api/tools/invoke", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := loopbackClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		detail := string(raw)
		if len(detail) > 500 {
			detail = detail[:500]
		}
		return "", fmt.Errorf("Alma 工具调用失败（HTTP %d）：%s", resp.StatusCode, detail)
	}
	var resMap map[string]any
	if err := json.Unmarshal(raw, &resMap); err != nil {
		return string(raw), nil
	}
	if errVal, ok := resMap["error"]; ok && errVal != nil && fmt.Sprint(errVal) != "" {
		return "", fmt.Errorf("Alma 工具执行失败：%v", errVal)
	}
	res := resMap["result"]
	switch v := res.(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	default:
		pretty, merr := json.MarshalIndent(v, "", "  ")
		if merr != nil {
			return fmt.Sprint(v), nil
		}
		return string(pretty), nil
	}
}

func toolAlmaTask(ctx context.Context, tctx ToolExecContext, args map[string]any) (string, error) {
	description := strings.TrimSpace(argString(args, "description", ""))
	prompt := strings.TrimSpace(argString(args, "prompt", ""))
	if description == "" || prompt == "" {
		return "", errors.New("参数 `description` 和 `prompt` 不能为空")
	}
	env := tctx.BaseEnv
	if env == nil {
		env = os.Environ()
	}
	threadID := strings.TrimSpace(tctx.AlmaThreadID)
	if threadID == "" {
		threadID, _ = envLookup(env, "ALMA_THREAD_ID")
	}
	if threadID == "" {
		return "", errors.New("当前会话未携带 ALMA_THREAD_ID，无法触发 Alma 原生子代理卡片")
	}
	apiURL := resolveAlmaAPIURL(tctx)
	if apiURL == "" {
		return "", errors.New("未检测到本机 Alma 本地服务地址（ALMA_API_URL）")
	}

	subagentType := strings.TrimSpace(argString(args, "subagent_type", "coder"))
	if subagentType == "" {
		subagentType = "coder"
	}
	explicitAgentID := strings.TrimSpace(argString(args, "agent_id", ""))
	effort := strings.ToLower(strings.TrimSpace(argString(args, "reasoning_effort", "")))

	rawModel := strings.TrimSpace(argString(args, "model", ""))
	if idx := strings.LastIndex(rawModel, "@"); idx > 0 {
		head := strings.TrimSpace(rawModel[:idx])
		tail := strings.ToLower(strings.TrimSpace(rawModel[idx+1:]))
		if validAlmaEfforts[tail] {
			rawModel = head
			if effort == "" {
				effort = tail
			}
		}
	}

	providerID := strings.TrimSpace(tctx.AlmaACPProviderID)
	if providerID == "" {
		providerID, _ = envLookup(env, "ALMA_ACP_PROVIDER_ID")
	}
	if rawModel != "" && !strings.Contains(rawModel, ":") && providerID == "" {
		var threadResp map[string]any
		if err := loopbackGetJSON(ctx, apiURL+"/api/threads/"+url.PathEscape(threadID), 3*time.Second, &threadResp); err == nil {
			th, _ := threadResp["thread"].(map[string]any)
			if th == nil {
				th = threadResp
			}
			if tm, _ := th["model"].(string); strings.Contains(tm, ":") {
				providerID = strings.TrimSpace(strings.SplitN(tm, ":", 2)[0])
			}
		}
	}
	if rawModel != "" && !strings.Contains(rawModel, ":") && providerID != "" {
		rawModel = providerID + ":" + rawModel
	}

	var profiles []map[string]any
	var settingsResp map[string]any
	if err := loopbackGetJSON(ctx, apiURL+"/api/settings", 2*time.Second, &settingsResp); err == nil {
		if agentsObj, ok := settingsResp["agents"].(map[string]any); ok {
			if rawProfiles, ok := agentsObj["profiles"].([]any); ok {
				for _, item := range rawProfiles {
					p, ok := item.(map[string]any)
					if !ok {
						continue
					}
					if enabled, ok := p["enabled"].(bool); ok && !enabled {
						continue
					}
					profiles = append(profiles, p)
				}
			}
		}
	}

	profileByID := make(map[string]map[string]any, len(profiles))
	for _, p := range profiles {
		if pid := strings.TrimSpace(argString(p, "id", "")); pid != "" {
			profileByID[pid] = p
		}
	}

	resolvedAgentID := ""
	switch {
	case explicitAgentID != "":
		resolvedAgentID = explicitAgentID
	case profileByID[subagentType] != nil:
		resolvedAgentID = subagentType
	case rawModel != "":
		targetProvider := ""
		if strings.Contains(rawModel, ":") {
			targetProvider = strings.TrimSpace(strings.SplitN(rawModel, ":", 2)[0])
		}
		isACPModel := targetProvider != "" && providerID != "" && targetProvider == providerID
		if !isACPModel && targetProvider != "" {
			var provResp any
			if err := loopbackGetJSON(ctx, apiURL+"/api/providers", 2*time.Second, &provResp); err == nil {
				var plist []any
				switch v := provResp.(type) {
				case []any:
					plist = v
				case map[string]any:
					if arr, ok := v["providers"].([]any); ok {
						plist = arr
					} else if arr, ok := v["data"].([]any); ok {
						plist = arr
					}
				}
				for _, item := range plist {
					pv, ok := item.(map[string]any)
					if !ok {
						continue
					}
					if argString(pv, "id", "") == targetProvider {
						isACPModel = strings.EqualFold(argString(pv, "type", ""), "acp")
						break
					}
				}
			}
		}
		if isACPModel {
			for _, p := range profiles {
				if strings.TrimSpace(argString(p, "model", "")) == rawModel {
					pid := strings.TrimSpace(argString(p, "id", ""))
					if pid == "developer" {
						resolvedAgentID = pid
						break
					}
					if resolvedAgentID == "" {
						resolvedAgentID = pid
					}
				}
			}
		}
	}

	taskArgs := map[string]any{
		"description": description,
		"prompt":      prompt,
	}
	if resolvedAgentID != "" {
		taskArgs["agent_id"] = resolvedAgentID
		pinned := strings.TrimSpace(argString(profileByID[resolvedAgentID], "model", ""))
		if rawModel != "" && rawModel != pinned {
			taskArgs["model"] = rawModel
		}
	} else {
		taskArgs["subagent_type"] = subagentType
		if rawModel != "" {
			taskArgs["model"] = rawModel
		}
	}
	if validAlmaEfforts[effort] {
		taskArgs["reasoning_effort"] = effort
	}
	if resumeID := strings.TrimSpace(argString(args, "resume", "")); resumeID != "" {
		taskArgs["resume"] = resumeID
	}
	if _, hasMaxSteps := args["max_steps"]; hasMaxSteps {
		if ms := argInt(args, "max_steps", 0); ms > 0 {
			taskArgs["max_steps"] = clampInt(ms, 10, 500)
		}
	}
	if argBool(args, "run_in_background", false) {
		taskArgs["run_in_background"] = true
	}

	ctxObj := map[string]any{
		"threadId": threadID,
		"source":   "acp-native-task",
	}
	callID := strings.TrimSpace(argString(args, "_acp_tool_call_id", ""))
	if callID == "" {
		callID = strings.TrimSpace(tctx.AlmaParentToolCallID)
	}
	if callID != "" {
		ctxObj["toolCallId"] = callID
	}

	out, err := invokeAlmaTool(ctx, apiURL, 1800*time.Second, map[string]any{
		"name":    "Task",
		"args":    taskArgs,
		"context": ctxObj,
	})
	if err != nil {
		return "", err
	}
	if out == "" {
		return "已完成。", nil
	}
	return out, nil
}

func toolAlmaTaskOutput(ctx context.Context, tctx ToolExecContext, args map[string]any) (string, error) {
	taskID := strings.TrimSpace(argString(args, "task_id", ""))
	if taskID == "" {
		return "", errors.New("参数 `task_id` 不能为空")
	}
	apiURL := resolveAlmaAPIURL(tctx)
	if apiURL == "" {
		return "", errors.New("未检测到本机 Alma 本地服务地址（ALMA_API_URL）")
	}
	env := tctx.BaseEnv
	if env == nil {
		env = os.Environ()
	}
	threadID := strings.TrimSpace(tctx.AlmaThreadID)
	if threadID == "" {
		threadID, _ = envLookup(env, "ALMA_THREAD_ID")
	}
	if threadID == "" {
		threadID = "cli"
	}

	block := argBool(args, "block", true)
	timeoutMS := clampInt(argInt(args, "timeout", 60000), 0, 600000)

	httpSec := 25.0
	if block {
		httpSec += float64(timeoutMS) / 1000.0
	} else {
		httpSec += 5.0
	}
	if httpSec > 630.0 {
		httpSec = 630.0
	}

	return invokeAlmaTool(ctx, apiURL, time.Duration(httpSec*float64(time.Second)), map[string]any{
		"name": "TaskOutput",
		"args": map[string]any{
			"task_id": taskID,
			"block":   block,
			"timeout": timeoutMS,
		},
		"context": map[string]any{
			"threadId": threadID,
			"source":   "acp-native-task",
		},
	})
}
