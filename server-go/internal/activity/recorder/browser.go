package recorder

// browserAppleScript.ts: the frontmost browser's tab URL and title over
// AppleScript, through the long-lived compiled helper (one script at a
// time) or one osascript per poll when the helper could not be built; and
// the front window over Accessibility through the same helper (an "ax:"
// request), for browsers AppleScript can't read and every other app's
// window title.

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

const chromiumScript = `
tell application id "%s"
    if it is running then
        try
            set activeTab to active tab of front window
            set tabUrl to URL of activeTab
            set tabTitle to title of activeTab
            return tabUrl & (character id 9) & tabTitle
        on error
            return ""
        end try
    end if
end tell
return ""
`

const safariScript = `
tell application id "%s"
    if it is running then
        try
            set currentTab to current tab of front window
            set tabUrl to URL of currentTab
            set tabTitle to name of currentTab
            return tabUrl & (character id 9) & tabTitle
        on error
            return ""
        end try
    end if
end tell
return ""
`

var chromiumBundleIDs = map[string]bool{
	"com.google.Chrome": true, "com.google.Chrome.canary": true, "com.google.Chrome.beta": true, "com.google.Chrome.dev": true,
	"org.chromium.Chromium": true, "com.microsoft.edgemac": true, "com.microsoft.edgemac.Beta": true, "com.microsoft.edgemac.Dev": true,
	"com.microsoft.edgemac.Canary": true, "com.brave.Browser": true, "com.brave.Browser.beta": true, "com.brave.Browser.nightly": true,
	"company.thebrowser.Browser": true, "company.thebrowser.dia": true, "com.vivaldi.Vivaldi": true, "com.vivaldi.Vivaldi.snapshot": true,
	"com.operasoftware.Opera": true, "com.operasoftware.OperaGX": true, "com.openai.atlas": true, "ai.perplexity.comet": true,
}

var safariBundleIDs = map[string]bool{"com.apple.Safari": true, "com.apple.SafariTechnologyPreview": true}

// browserAppleScript is getBrowserAppleScript ("" for none).
func browserAppleScript(bundleID string) string {
	if chromiumBundleIDs[bundleID] {
		return fmt.Sprintf(chromiumScript, bundleID)
	}
	if safariBundleIDs[bundleID] {
		return fmt.Sprintf(safariScript, bundleID)
	}
	return ""
}

// browserPollTimeout is BROWSER_POLL_TIMEOUT_MS.
const browserPollTimeout = 60 * time.Second

// frontWindowTimeout: how long Alma waits for one Accessibility read of
// the front window. The helper gives a read 1.5s in all (0.5s a call), so
// a read still unanswered at 3s means the helper itself is stuck.
const frontWindowTimeout = 3 * time.Second

// After a failed front-window read the next waits frontWindowBackoffBase,
// doubling with each failure in a row up to frontWindowBackoffMax; a read
// that works resets it. A Mac too busy to answer is not asked again every
// poll (each failure restarts the helper).
const (
	frontWindowBackoffBase = 30 * time.Second
	frontWindowBackoffMax  = 10 * time.Minute
)

// frontWindowBackoff is the wait after the n-th failure in a row (n >= 1).
func frontWindowBackoff(n int) time.Duration {
	d := frontWindowBackoffBase
	for i := 1; i < n && d < frontWindowBackoffMax; i++ {
		d *= 2
	}
	return min(d, frontWindowBackoffMax)
}

// frontWindow is FrontWindow.
type frontWindow struct {
	windowTitle string
	browser     bool   // the app opens https links
	url         string // the http(s) page a browser shows, "" when unread
	title       string // that page's title, "" when unknown
}

// parseFrontWindow is parseFrontWindow: the helper's "ax:" reply, or nil
// when it is about another app (focus moved) or unreadable.
func parseFrontWindow(out, bundleID string) *frontWindow {
	raw, err := jsonx.Parse([]byte(out))
	if err != nil {
		return nil
	}
	o, ok := jsonx.AsObject(raw)
	if !ok {
		return nil
	}
	if b, _ := o.Get("bundleId"); b != bundleID {
		return nil
	}
	str := func(k string) string {
		v, _ := o.Get(k)
		s, _ := v.(string)
		return collapseJSSpace(s)
	}
	url := str("url")
	if !hasHTTPPrefixFold(url) {
		url = ""
	}
	b, _ := o.Get("browser")
	return &frontWindow{windowTitle: str("windowTitle"), browser: b == true, url: url, title: str("title")}
}

// collapseJSSpace is s.replace(/\s+/g, ' ').trim().
func collapseJSSpace(s string) string {
	var sb strings.Builder
	space := false
	for _, c := range s {
		if jsonx.IsJSSpace(c) {
			space = true
			continue
		}
		if space {
			sb.WriteByte(' ')
			space = false
		}
		sb.WriteRune(c)
	}
	if space {
		sb.WriteByte(' ')
	}
	return jsonx.TrimJS(sb.String())
}

// hasHTTPPrefixFold is /^https?:\/\//i (ASCII case folding only, as a
// non-unicode JS regex folds).
func hasHTTPPrefixFold(s string) bool {
	fold := func(p string) bool {
		if len(s) < len(p) {
			return false
		}
		for i := 0; i < len(p); i++ {
			c := s[i]
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != p[i] {
				return false
			}
		}
		return true
	}
	return fold("http://") || fold("https://")
}

// errScriptTimeout is AppleScriptTimeoutError.
type errScriptTimeout struct{ msg string }

func (e *errScriptTimeout) Error() string { return e.msg }

// helperEnv is helperEnv(): the environment without __CFBundleIdentifier.
func helperEnv(env []string) []string {
	if env == nil {
		env = os.Environ()
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, "__CFBundleIdentifier=") {
			out = append(out, kv)
		}
	}
	return out
}

// scriptRunner runs one AppleScript.
type scriptRunner interface {
	run(script string, timeout time.Duration) (string, error)
	stop()
}

// osascriptRunner is runAppleScript.
type osascriptRunner struct{ env []string }

func (o osascriptRunner) stop() {}

func (o osascriptRunner) run(script string, timeout time.Duration) (string, error) {
	cmd := exec.Command("/usr/bin/osascript", "-e", script)
	cmd.Env = helperEnv(o.env)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		return "", err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			return strings.TrimSpace(stdout.String()), nil
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", errors.New(msg)
		}
		code := -1
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		}
		return "", fmt.Errorf("osascript exited %d", code)
	case <-time.After(timeout):
		_ = cmd.Process.Kill()
		<-done
		return "", &errScriptTimeout{fmt.Sprintf("osascript timed out after %dms", timeout.Milliseconds())}
	}
}

// helperRunner is AppleScriptHelper: the compiled helper, one request per
// line (a base64 script, or "ax:<bundle id>" for the front window), one
// JSON reply per line.
type helperRunner struct {
	binary string
	env    []string

	mu      sync.Mutex
	proc    *exec.Cmd
	stdin   io.WriteCloser
	replies chan helperReply
	busy    bool
}

type helperReply struct {
	out string
	err error
}

func (h *helperRunner) run(script string, timeout time.Duration) (string, error) {
	return h.send(base64.StdEncoding.EncodeToString([]byte(script)), timeout)
}

// frontWindow is AppleScriptHelper.frontWindow: the front window over
// Accessibility, when bundleID is still the frontmost app. A bundle id that
// is not a string is asked as JS's template literal would, and never
// matches the helper's reply (NSRunningApplication's, always a string).
func (h *helperRunner) frontWindow(bundleID any, timeout time.Duration) (*frontWindow, error) {
	out, err := h.send("ax:"+jsonx.ToString(bundleID), timeout)
	if err != nil {
		return nil, err
	}
	id, ok := bundleID.(string)
	if !ok {
		return nil, nil
	}
	return parseFrontWindow(out, id), nil
}

func (h *helperRunner) send(line string, timeout time.Duration) (string, error) {
	h.mu.Lock()
	if h.busy {
		h.mu.Unlock()
		return "", errors.New("AppleScript helper is busy")
	}
	if err := h.ensureLocked(); err != nil {
		h.mu.Unlock()
		return "", err
	}
	h.busy = true
	replies, stdin := h.replies, h.stdin
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.busy = false
		h.mu.Unlock()
	}()
	_, _ = io.WriteString(stdin, line+"\n")
	select {
	case r := <-replies:
		return r.out, r.err
	case <-time.After(timeout):
		// Stuck on UI (a consent prompt): drop the process, start fresh.
		h.stop()
		return "", &errScriptTimeout{fmt.Sprintf("AppleScript timed out after %dms", timeout.Milliseconds())}
	}
}

func (h *helperRunner) ensureLocked() error {
	if h.proc != nil {
		return nil
	}
	cmd := exec.Command(h.binary)
	cmd.Env = helperEnv(h.env)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	replies := make(chan helperReply, 1)
	h.proc, h.stdin, h.replies = cmd, stdin, replies
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			if msg := strings.TrimSpace(sc.Text()); msg != "" {
				log.Printf("[AppleScriptHelper] stderr: %s", msg)
			}
		}
	}()
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 16<<20)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var r struct {
				OK    bool   `json:"ok"`
				Out   string `json:"out"`
				Code  *int   `json:"code"`
				Error string `json:"error"`
			}
			if json.Unmarshal([]byte(line), &r) != nil {
				continue
			}
			var rep helperReply
			if r.OK {
				rep.out = strings.TrimSpace(r.Out)
			} else {
				msg := r.Error
				if msg == "" {
					msg = "AppleScript error"
				}
				code := 0
				if r.Code != nil {
					code = *r.Code
				}
				rep.err = fmt.Errorf("%s (%d)", msg, code)
			}
			select {
			case replies <- rep:
			default:
			}
		}
		err := cmd.Wait()
		code := -1
		if cmd.ProcessState != nil {
			code = cmd.ProcessState.ExitCode()
		}
		_ = err
		h.mu.Lock()
		if h.proc == cmd {
			h.proc = nil
			select {
			case replies <- helperReply{err: fmt.Errorf("AppleScript helper exited (%d)", code)}:
			default:
			}
		}
		h.mu.Unlock()
	}()
	return nil
}

func (h *helperRunner) stop() {
	h.mu.Lock()
	cmd := h.proc
	h.proc = nil
	h.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Signal(os.Kill)
	}
}
