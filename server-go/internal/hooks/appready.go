package hooks

// G52 (PLAN.md): hooks.json's app.ready rules, run by Go. Node fires
// app.ready once its plugins are activated (server.ts: pluginHooks.trigger),
// and hooksManager's handlers run the file's commands for it; a launch with
// such a rule started Node for that alone. Go now runs them at launch the
// way hooksManager's handlers would (createHandler, executeCommand), and a
// Node started later skips them (ALMA_GO_APP_READY=1: triggerExcept the
// file hooks). PlanAppReady reads the file as loadConfig and registerHooks
// would; anything they would read differently, or Go's regexp would match
// differently, leaves the event to Node.

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// AppReadyEnv tells Node that Go ran the app.ready rules (server.ts).
const AppReadyEnv = "ALMA_GO_APP_READY"

// Command is one hooks.json command of an app.ready rule.
type Command struct {
	Command string
	// Timeout is cmd.timeout ?? 10000 in ms; 0: none (Node's timeout > 0).
	Timeout time.Duration
}

// Rule is the enabled commands of a rule whose matcher matches app.ready's
// target ("").
type Rule []Command

const defaultTimeout = 10 * time.Second

// maxTimer is the longest setTimeout Node keeps (a longer one fires at 1 ms).
const maxTimer = 2147483647

// PlanAppReady reads hooks.json at path for app.ready: the rules whose
// commands Node's handlers would run, in the order they run. why != ""
// when the event is Node's: Go would not read the file as Node does.
func PlanAppReady(path string) (rules []Rule, why string) {
	return PlanEvent(path, "app.ready")
}

// PlanEvent reads hooks.json at path for hookName (an empty-matcher-target
// lifecycle hook such as app.ready, thread.created, or thread.deleted): the
// rules whose commands Node's handlers would run, in the order they run.
// why != "" when the event is Node's: Go would not read the file as Node does.
func PlanEvent(path, hookName string) (rules []Rule, why string) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "" // loadConfig: { hooks: {} }
	}
	if err != nil {
		return nil, "hooks.json unreadable"
	}
	if hasSurrogateEscape(data) {
		return nil, "hooks.json has a surrogate escape"
	}
	v, err := jsonx.Parse(data)
	if err != nil {
		return nil, "hooks.json not parsed"
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil, "hooks.json not an object"
	}
	h, _ := o.Get("hooks")
	if !jsonx.Truthy(h) {
		return nil, "" // `if (!this.config.hooks) this.config.hooks = {}`
	}
	ho, ok := jsonx.AsObject(h)
	if !ok {
		return nil, "hooks not an object"
	}
	// registerHooks throws on a rule it cannot read, and leaves the hooks
	// after it unregistered: any such rule is Node's.
	for _, k := range ho.Keys() {
		rs, _ := ho.Get(k)
		list, ok := rs.([]any)
		if !ok {
			continue // `!rules || !Array.isArray(rules)`
		}
		for _, r := range list {
			if why := ruleReadable(r); why != "" {
				return nil, k + ": " + why
			}
		}
	}
	rs, _ := ho.Get(hookName)
	list, _ := rs.([]any)
	for _, r := range list {
		ro, ok := jsonx.AsObject(r)
		if !ok {
			continue // a primitive or an array: rule.hooks is undefined
		}
		cmds, why := ruleCommands(ro)
		if why != "" {
			return nil, hookName + ": " + why
		}
		if len(cmds) == 0 {
			continue
		}
		m, _ := ro.Get("matcher")
		match, why := matchesEmpty(m)
		if why != "" {
			return nil, hookName + ": " + why
		}
		if match {
			rules = append(rules, cmds)
		}
	}
	return rules, ""
}

// ruleReadable: registerHooks' `(rule.hooks || []).filter(h => h.enabled
// !== false)` does not throw on r.
func ruleReadable(r any) string {
	if r == nil {
		return "a null rule"
	}
	ro, ok := jsonx.AsObject(r)
	if !ok {
		return ""
	}
	hs, _ := ro.Get("hooks")
	if !jsonx.Truthy(hs) {
		return ""
	}
	list, ok := hs.([]any)
	if !ok {
		return "rule.hooks not an array"
	}
	for _, c := range list {
		if c == nil {
			return "a null command"
		}
	}
	return ""
}

// ruleCommands is the rule's enabled commands, as Go runs them.
func ruleCommands(ro *jsonx.Object) ([]Command, string) {
	hs, _ := ro.Get("hooks")
	list, _ := hs.([]any)
	var out []Command
	for _, c := range list {
		co, ok := jsonx.AsObject(c)
		if !ok {
			return nil, "a command not an object"
		}
		if en, ok := co.Get("enabled"); ok && en == false {
			continue
		}
		cmd, ok := co.Get("command")
		s, isStr := cmd.(string)
		if !ok || !isStr {
			return nil, "a command not a string"
		}
		t := defaultTimeout
		switch tv, _ := co.Get("timeout"); x := tv.(type) {
		case nil:
		case float64:
			if x > maxTimer {
				return nil, "a timeout past setTimeout's"
			}
			t = time.Duration(x * float64(time.Millisecond))
			if x <= 0 {
				t = 0
			}
		default:
			return nil, "a timeout not a number"
		}
		out = append(out, Command{Command: s, Timeout: t})
	}
	return out, ""
}

// matchesEmpty is new RegExp(rule.matcher || '.*').test(""), for the
// matchers Go reads as JS does.
func matchesEmpty(m any) (bool, string) {
	if !jsonx.Truthy(m) {
		return true, ""
	}
	s, ok := m.(string)
	if !ok {
		return false, "a matcher not a string"
	}
	if !plainMatcher(s) {
		return false, "a matcher Go may read otherwise"
	}
	re, err := regexp.Compile(s)
	if err != nil {
		return false, "a matcher Go does not compile"
	}
	return re.MatchString(""), ""
}

// plainMatcher: s uses only the regexp syntax JS and Go share (no classes,
// no groups' (? forms, no counted repeats, escapes of punctuation and the
// shorthand classes only).
func plainMatcher(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\':
			if i+1 >= len(s) || !strings.ContainsRune(`dDwWsSbB.*+?()|^$\/-`, rune(s[i+1])) {
				return false
			}
			i++
		case c == '(' && i+1 < len(s) && s[i+1] == '?':
			return false
		case c == '[' || c == ']' || c == '{' || c == '}':
			return false
		case c >= 0x80 || c < 0x20:
			return false
		}
	}
	return true
}

// EventInput is the stdin of an empty-matcher-target hook command:
// JSON.stringify({ hook, input, matcher: "" }).
func EventInput(hookName string, input *jsonx.Object) []byte {
	o := jsonx.NewRecord(3)
	o.Set("hook", hookName)
	o.Set("input", input)
	o.Set("matcher", "")
	return jsonx.Marshal(o)
}

// AppReadyInput is the stdin of an app.ready command:
// JSON.stringify({ hook, input: { version }, matcher: "" }).
func AppReadyInput(version string) []byte {
	in := jsonx.NewRecord(1)
	in.Set("version", version)
	return EventInput("app.ready", in)
}

// ThreadCreatedInput is the stdin of a thread.created command:
// JSON.stringify({ hook: "thread.created", input: { threadId, title, model }, matcher: "" }).
// Matches electron/server.ts: { threadId: data.id, title: data.title ?? '', model: data.model ?? undefined }.
func ThreadCreatedInput(threadID, title string, model any) []byte {
	in := jsonx.NewRecord(3)
	in.Set("threadId", threadID)
	in.Set("title", title)
	if model != nil {
		in.Set("model", model)
	}
	return EventInput("thread.created", in)
}

// ThreadDeletedInput is the stdin of a thread.deleted command:
// JSON.stringify({ hook: "thread.deleted", input: { threadId }, matcher: "" }).
func ThreadDeletedInput(threadID string) []byte {
	in := jsonx.NewRecord(1)
	in.Set("threadId", threadID)
	return EventInput("thread.deleted", in)
}

// RunRules runs the rules one after another, as trigger awaits each
// handler: a rule's commands in order, until one exits 2 or says block.
// env is Node's process.env.
func RunRules(ctx context.Context, rules []Rule, stdin []byte, env []string, logf func(string, ...any)) {
	for _, r := range rules {
		for _, c := range r {
			res := execCommand(ctx, c, stdin, env, logf)
			if res.exitCode == 2 || res.decision == "block" {
				break
			}
		}
	}
}

// RunAppReady runs app.ready rules one after another.
func RunAppReady(ctx context.Context, rules []Rule, stdin []byte, env []string, logf func(string, ...any)) {
	RunRules(ctx, rules, stdin, env, logf)
}

type result struct {
	exitCode int
	decision string
}

// capBuf keeps the first 1 MB written (executeCommand's cap).
type capBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (c *capBuf) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := 1<<20 - c.b.Len(); room > 0 {
		if len(p) > room {
			c.b.Write(p[:room])
		} else {
			c.b.Write(p)
		}
	}
	return len(p), nil
}

func (c *capBuf) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.b.String()
}

// execCommand is executeCommand: sh -c, the JSON on stdin, SIGTERM at the
// timeout and SIGKILL 500 ms later, the exit code (1 for a signal) and the
// decision of stdout's last JSON line.
func execCommand(ctx context.Context, c Command, stdin []byte, env []string, logf func(string, ...any)) result {
	cmd := hookShellCommand(c.Command, env)
	isolateHookProc(cmd)
	cmd.Env = append(append([]string{}, env...), "ALMA_HOOK=true")
	var stdout, stderr capBuf
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	in, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		logf("[Hooks] Command error: %v", err)
		return result{exitCode: 1}
	}
	go func() {
		in.Write(stdin)
		in.Close()
	}()
	done := make(chan struct{})
	if c.Timeout > 0 {
		go func() {
			select {
			case <-done:
				return
			case <-ctx.Done():
			case <-time.After(c.Timeout):
			}
			if terminateHookProc(cmd.Process) != nil {
				killHookProc(cmd.Process)
				return
			}
			select {
			case <-done:
			case <-time.After(500 * time.Millisecond):
				killHookProc(cmd.Process)
			}
		}()
	}
	werr := cmd.Wait()
	close(done)
	code := 0
	if werr != nil {
		code = 1
		var ee *exec.ExitError
		if errors.As(werr, &ee) && ee.ExitCode() >= 0 {
			code = ee.ExitCode()
		}
	}
	res := result{exitCode: code, decision: lastDecision(stdout.String())}
	if e := strings.TrimSpace(stderr.String()); e != "" {
		logf("[Hooks] Command stderr: %s", e)
	}
	return res
}

// lastDecision: the last non-empty stdout line that parses as a JSON
// object (or array) gives the decision, "allow" or "block".
func lastDecision(stdout string) string {
	lines := strings.Split(strings.ReplaceAll(stdout, "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" {
			continue
		}
		v, err := jsonx.Parse([]byte(l))
		if err != nil || !jsonx.IsJSObject(v) {
			continue
		}
		if o, ok := jsonx.AsObject(v); ok {
			if d, _ := o.Get("decision"); d == "allow" || d == "block" {
				return d.(string)
			}
		}
		return ""
	}
	return ""
}
