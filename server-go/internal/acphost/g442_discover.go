package acphost

import (
	"context"
	"errors"
	"io"
	"regexp"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/ai/acp"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/acpsession"
)

// AgentSaidError is an error Node marks acpAgentSaid: why the agent could
// not start, or what it said when it would not, the whole answer.
type AgentSaidError struct{ Msg string }

func (e *AgentSaidError) Error() string { return e.Msg }

// AcpAgentSaid marks the error for callers that do not import this package.
func (e *AgentSaidError) AcpAgentSaid() bool { return true }

// DiscoverSession is fetchProviderModels' ACP discovery (G442): a throwaway
// agent's session/new answer, as JSON, the agent ended. Each try has
// acpInitTimeoutMs; an npx launch gets a second one after its cache is
// purged, unless the spawn itself failed. The error is what Node's catch
// reads: an *AgentSaidError, else the message (a JSON-RPC error's with its
// detail, the timeout's).
func (h *Host) DiscoverSession(ctx context.Context, l ProbeLaunch) ([]byte, error) {
	timeout := l.Timeout
	if timeout <= 0 {
		timeout = time.Duration(acpsession.AcpInitTimeoutMs(l.Launcher)) * time.Millisecond
	}
	tries := 1
	if l.Launcher == "npx" {
		tries = 2
	}
	for try := 1; ; try++ {
		b, tail, timedOut, err := h.discoverOnce(ctx, l, timeout)
		if err == nil {
			return b, nil
		}
		var spawn *acp.SpawnError
		if try >= tries || errors.As(err, &spawn) {
			return nil, discoverFailure(l.AcpCommand, err, tail, timedOut)
		}
		h.d.Log("[ACP] Discovery attempt %d failed for %q; purging npx cache and retrying: %v", try, l.AcpCommand, err)
		if l.Purge != nil {
			l.Purge()
		}
	}
}

// discoverOnce is one try: the session's answer, else the error, what the
// agent wrote to stderr, and whether the try ran out of time.
func (h *Host) discoverOnce(ctx context.Context, l ProbeLaunch, timeout time.Duration) ([]byte, string, bool, error) {
	tail := &stderrBuf{}
	var w io.Writer = tail
	if h.d.Stderr != nil {
		w = io.MultiWriter(h.d.Stderr, tail)
	}
	p := acp.NewProvider(acp.Settings{
		Command: l.Command, Args: l.Args, Env: h.mgr.LaunchEnv(l.Command, l.Args, l.APIEnv),
		Session:      jsjson.Obj("cwd", l.Cwd, "mcpServers", []any{}),
		AuthMethodID: l.AuthMethodID,
		Stderr:       w,
		Spawn:        h.d.Spawn,
	})
	defer h.mgr.DisposeLoose(&acpsession.ModelAgent{Provider: p})
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	resp, err := p.InitSession(tctx, nil)
	if err != nil {
		timedOut := errors.Is(tctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil
		return nil, tail.String(), timedOut, err
	}
	if resp == nil {
		resp = jsjson.NewObject()
	}
	b, err := jsjson.Marshal(resp)
	if err != nil {
		return nil, "", false, err
	}
	return b, "", false, nil
}

// hiddenStart is acpStartupFailureText's test for an error that hides why
// the agent would not start.
var hiddenStart = regexp.MustCompile(`Timeout:|did not respond|Unknown error`)

// discoverFailure is the discovery's last error as Node's catch sees it: a
// spawn failure as it is; an agent that exited, timed out or failed without
// saying why, what it wrote to stderr when it wrote anything.
func discoverFailure(acpCommand string, err error, stderr string, timedOut bool) error {
	var spawn *acp.SpawnError
	if errors.As(err, &spawn) {
		e := *spawn
		e.Command = acpCommand
		return &AgentSaidError{e.Error()}
	}
	var exited *acp.ExitedError
	var re *acp.RequestError
	msg := err.Error()
	switch {
	case errors.As(err, &exited):
		e := *exited
		e.Command = acpCommand
		msg = e.Error()
		if exited.Stderr != "" {
			stderr = exited.Stderr
		}
	case timedOut:
		msg = `Timeout: "` + acpCommand + `" did not respond. Make sure it is installed and working.`
	case errors.As(err, &re):
		msg = re.Detail()
	}
	if exited != nil || hiddenStart.MatchString(msg) {
		if said := acpsession.StartupErrorText(stderr); said != "" {
			return &AgentSaidError{`"` + acpCommand + `" failed to start: ` + said}
		}
	}
	return errors.New(msg)
}

// stderrBuf keeps the last 64 KB the agent wrote to stderr.
type stderrBuf struct {
	mu  sync.Mutex
	buf []byte
}

func (b *stderrBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if n := len(b.buf); n > 64<<10 {
		b.buf = append([]byte(nil), b.buf[n-64<<10:]...)
	}
	return len(p), nil
}

func (b *stderrBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}
