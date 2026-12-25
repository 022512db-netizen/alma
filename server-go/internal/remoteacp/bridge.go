package remoteacp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const bridgeMaxWorkers = 4

// LocalBridge 在本地工作区长轮询远端下发的工具调用并并发回传执行结果。
type LocalBridge struct {
	baseURL        string
	token          string
	enabled        bool
	allowExec      bool
	fixedRoot      string
	explicitTarget string
	bridgeID       string
	hostname       string
	machineName    string
	osLabel        string
	shellName      string
	shellExe       string
	almaAPIURL     string
	almaThreadID   string
	almaParentCall string
	stderrMu       sync.Mutex
	stderr         io.Writer

	transport  *http.Transport
	httpClient *http.Client
	workerSem  chan struct{}
	workerWG   sync.WaitGroup

	mu         sync.Mutex
	acpID      string
	root       string
	delegateTo string
	started    bool
	stopped    bool
	readyOnce  sync.Once
	readyCh    chan struct{}
	loopCancel context.CancelFunc
	loopDone   chan struct{}
	tracker    *cmdTracker
}

func randomBridgeID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("%012x", time.Now().UnixNano())[:12]
}

func cleanHostname() (rawHost, cleanHost string) {
	h, err := os.Hostname()
	if err != nil || strings.TrimSpace(h) == "" {
		return "localhost", "localhost"
	}
	rawHost = strings.TrimSpace(h)
	cleanHost = rawHost
	if strings.HasSuffix(strings.ToLower(cleanHost), ".local") {
		cleanHost = cleanHost[:len(cleanHost)-6]
	}
	return rawHost, cleanHost
}

func isExistingDir(p string) (string, bool) {
	s := strings.TrimSpace(p)
	if s == "" {
		return "", false
	}
	abs, err := filepath.Abs(expandHome(s))
	if err != nil {
		return "", false
	}
	st, err := os.Stat(abs)
	if err != nil || !st.IsDir() {
		return "", false
	}
	return abs, true
}

func detectRemoteTargetMachine(root, explicit string) string {
	if val := strings.TrimSpace(explicit); val != "" {
		if len(val) > 64 {
			return val[:64]
		}
		return val
	}
	if root == "" {
		return ""
	}
	cur := root
	for i := 0; i < 3; i++ {
		cfgPath := filepath.Join(cur, ".agy-remote-target.json")
		if raw, err := os.ReadFile(cfgPath); err == nil {
			var data map[string]any
			if json.Unmarshal(raw, &data) == nil && data != nil {
				cand := strings.TrimSpace(firstNonEmpty(argString(data, "target_machine", ""), argString(data, "machine", "")))
				if cand != "" {
					if len(cand) > 64 {
						return cand[:64]
					}
					return cand
				}
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

// NewLocalBridge 创建并初始化内置本地工作区桥接实例。
func NewLocalBridge(cfg *Config, initialCwd string, stderr io.Writer) *LocalBridge {
	if cfg == nil {
		cfg = defaultConfig()
	}
	if stderr == nil {
		stderr = io.Discard
	}
	rawHost, cleanHost := cleanHostname()
	machineName := strings.TrimSpace(cfg.MachineName)
	if machineName == "" {
		machineName = cleanHost
	}
	fixedRoot := ""
	if abs, ok := isExistingDir(cfg.FixedRoot); ok {
		fixedRoot = abs
	}
	shellName, shellExe, err := resolveShell(cfg.Shell)
	if err != nil {
		shellName = "sh"
		shellExe = ""
	}
	tr := newSharedTransport()
	b := &LocalBridge{
		baseURL:        strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"),
		token:          strings.TrimSpace(cfg.Token),
		enabled:        cfg.BridgeEnabled,
		allowExec:      cfg.AllowExec,
		fixedRoot:      fixedRoot,
		explicitTarget: strings.TrimSpace(cfg.TargetMachine),
		bridgeID:       randomBridgeID(),
		hostname:       rawHost,
		machineName:    machineName,
		osLabel:        platformOSLabel(),
		shellName:      shellName,
		shellExe:       shellExe,
		almaAPIURL:     cfg.AlmaAPIURL,
		almaThreadID:   cfg.AlmaThreadID,
		almaParentCall: cfg.AlmaParentToolCallID,
		stderr:         stderr,
		transport:      tr,
		httpClient:     &http.Client{Transport: tr},
		workerSem:      make(chan struct{}, bridgeMaxWorkers),
		readyCh:        make(chan struct{}),
		root:           fixedRoot,
		tracker:        newCmdTracker(),
	}
	if b.root == "" {
		if abs, ok := isExistingDir(initialCwd); ok {
			b.root = abs
		}
	}
	if b.root != "" {
		b.delegateTo = detectRemoteTargetMachine(b.root, b.explicitTarget)
	}
	return b
}

// writeStderr 线程安全地向桥接错误流写入日志。
func (b *LocalBridge) writeStderr(msg string) {
	b.stderrMu.Lock()
	defer b.stderrMu.Unlock()
	if b.stderr != nil {
		fmt.Fprint(b.stderr, msg)
	}
}

// BridgeID 返回当前桥接实例的唯一标识。
func (b *LocalBridge) BridgeID() string {
	return b.bridgeID
}

// Root 返回当前桥接绑定的本地工作区根目录。
func (b *LocalBridge) Root() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.root
}

func (b *LocalBridge) markReady() {
	b.readyOnce.Do(func() {
		close(b.readyCh)
	})
}

func (b *LocalBridge) pickRoot(candidateCwd, currentRoot string) string {
	if b.fixedRoot != "" {
		if abs, ok := isExistingDir(b.fixedRoot); ok {
			return abs
		}
		return ""
	}
	if abs, ok := isExistingDir(candidateCwd); ok {
		return abs
	}
	if abs, ok := isExistingDir(currentRoot); ok {
		return abs
	}
	if wd, err := os.Getwd(); err == nil {
		if abs, ok := isExistingDir(wd); ok {
			return abs
		}
	}
	return ""
}

func (b *LocalBridge) buildPollURL(root, acpID, delegateTo string, waitSec int) string {
	q := url.Values{}
	q.Set("name", b.machineName)
	q.Set("host", b.hostname)
	q.Set("os", b.osLabel)
	q.Set("root", root)
	q.Set("allow_exec", boolEnvStr(b.allowExec))
	q.Set("shell", b.shellName)
	q.Set("bridge_id", b.bridgeID)
	q.Set("ephemeral", "1")
	q.Set("batch", "1")
	if waitSec < 0 {
		waitSec = 0
	}
	q.Set("wait", fmt.Sprintf("%d", waitSec))
	if acpID != "" {
		q.Set("acp_id", acpID)
	}
	if delegateTo != "" {
		q.Set("delegate_to", delegateTo)
	}
	return b.baseURL + "/api/bridge/poll?" + q.Encode()
}

func (b *LocalBridge) doRequest(ctx context.Context, method, fullURL string, body []byte, contentType string, timeout time.Duration) (int, []byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, fullURL, r)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+b.token)
	req.Header.Set("User-Agent", remoteUserAgent)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := b.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	return resp.StatusCode, data, err
}

func (b *LocalBridge) postResult(ctx context.Context, callID string, ok bool, output string) error {
	payload, err := json.Marshal(map[string]any{
		"call_id": callID,
		"ok":      ok,
		"output":  output,
	})
	if err != nil {
		return err
	}
	status, data, err := b.doRequest(ctx, http.MethodPost, b.baseURL+"/api/bridge/result", payload, "application/json", 20*time.Second)
	if err != nil {
		return err
	}
	if status >= 400 {
		return &httpStatusError{statusCode: status, body: string(data)}
	}
	return nil
}

func (b *LocalBridge) handleCallAsync(ctx context.Context, item map[string]any) {
	defer b.workerWG.Done()
	select {
	case b.workerSem <- struct{}{}:
		defer func() { <-b.workerSem }()
	case <-ctx.Done():
		return
	}

	callID := argString(item, "call_id", "")
	tool := argString(item, "tool", "")
	args, _ := item["args"].(map[string]any)
	if args == nil {
		args = map[string]any{}
	}

	b.mu.Lock()
	root := b.root
	b.mu.Unlock()

	var (
		ok     bool
		output string
	)
	if root == "" {
		ok, output = false, "本地工作区目录未就绪。"
	} else {
		ok, output = ExecuteTool(ctx, ToolExecContext{
			Root:                 root,
			AllowExec:            b.allowExec,
			ShellName:            b.shellName,
			ShellExe:             b.shellExe,
			AlmaAPIURL:           b.almaAPIURL,
			AlmaThreadID:         b.almaThreadID,
			AlmaParentToolCallID: b.almaParentCall,
			tracker:              b.tracker,
		}, tool, args)
	}
	_ = b.postResult(ctx, callID, ok, output)
}

func (b *LocalBridge) dispatchPollPayload(ctx context.Context, raw []byte) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return
	}
	var parsed map[string]any
	if err := json.Unmarshal(trimmed, &parsed); err != nil || parsed == nil {
		return
	}
	if items, ok := parsed["items"].([]any); ok {
		for _, entry := range items {
			it, ok := entry.(map[string]any)
			if !ok || argString(it, "call_id", "") == "" || ctx.Err() != nil {
				continue
			}
			b.workerWG.Add(1)
			go b.handleCallAsync(ctx, it)
		}
		return
	}
	if argString(parsed, "call_id", "") != "" && ctx.Err() == nil {
		b.workerWG.Add(1)
		go b.handleCallAsync(ctx, parsed)
	}
}

func (b *LocalBridge) registerOnce(ctx context.Context, root, acpID, delegateTo string) bool {
	pollURL := b.buildPollURL(root, acpID, delegateTo, 0)
	status, raw, err := b.doRequest(ctx, http.MethodGet, pollURL, nil, "", 4*time.Second)
	if err != nil {
		return false
	}
	if status == http.StatusUnauthorized {
		b.writeStderr("[work_acp] 内置桥接鉴权失败（HTTP 401），请检查访问密钥。\n")
		b.Stop(false)
		return false
	}
	if status >= 400 {
		return false
	}
	if status == http.StatusOK && len(raw) > 0 {
		b.dispatchPollPayload(ctx, raw)
	}
	return true
}

func (b *LocalBridge) pollLoop(ctx context.Context) {
	defer close(b.loopDone)
	backoff := time.Second
	for ctx.Err() == nil {
		b.mu.Lock()
		root := b.root
		acpID := b.acpID
		delegateTo := b.delegateTo
		b.mu.Unlock()

		if root == "" {
			if !sleepContext(ctx, 500*time.Millisecond) {
				return
			}
			continue
		}

		pollURL := b.buildPollURL(root, acpID, delegateTo, 25)
		status, raw, err := b.doRequest(ctx, http.MethodGet, pollURL, nil, "", 35*time.Second)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if !sleepContext(ctx, backoff) {
				return
			}
			backoff = minDuration(10*time.Second, backoff*3/2)
			continue
		}
		if status == http.StatusUnauthorized {
			b.writeStderr("[work_acp] 内置桥接鉴权失败（HTTP 401），已停止自动桥接。\n")
			b.markReady()
			return
		}
		if status >= 400 {
			if !sleepContext(ctx, backoff) {
				return
			}
			backoff = minDuration(10*time.Second, backoff*3/2)
			continue
		}

		backoff = time.Second
		b.markReady()
		if status == http.StatusNoContent || len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		b.dispatchPollPayload(ctx, raw)
	}
}

// EnsureAttached 绑定或热切换桥接工作区目录并启动长轮询。
func (b *LocalBridge) EnsureAttached(ctx context.Context, acpID, cwd string, waitReady time.Duration) {
	if !b.enabled {
		return
	}
	b.mu.Lock()
	if b.stopped {
		b.mu.Unlock()
		return
	}
	currentRoot := b.root
	b.mu.Unlock()

	picked := b.pickRoot(cwd, currentRoot)
	if picked == "" {
		return
	}
	detectedDelegate := detectRemoteTargetMachine(picked, b.explicitTarget)

	var (
		needRegister bool
		needStart    bool
		curACP       string
		loopCtx      context.Context
	)

	b.mu.Lock()
	if b.stopped {
		b.mu.Unlock()
		return
	}
	if acpID != "" && acpID != b.acpID {
		b.acpID = acpID
		needRegister = true
	}
	if b.root != picked {
		b.root = picked
		needRegister = true
	}
	if detectedDelegate != b.delegateTo {
		b.delegateTo = detectedDelegate
		needRegister = true
	}
	if !b.started {
		b.started = true
		needRegister = true
		needStart = true
		c, cancel := context.WithCancel(context.Background())
		b.loopCancel = cancel
		b.loopDone = make(chan struct{})
		loopCtx = c
	}
	curACP = b.acpID
	b.mu.Unlock()

	if needStart {
		go b.pollLoop(loopCtx)
	}

	regCtx := ctx
	if regCtx == nil {
		regCtx = context.Background()
	}
	if needRegister {
		if b.registerOnce(regCtx, picked, curACP, detectedDelegate) {
			b.markReady()
		}
	}

	if waitReady > 0 {
		t := time.NewTimer(waitReady)
		defer t.Stop()
		select {
		case <-b.readyCh:
		case <-t.C:
		case <-regCtx.Done():
		}
	}
}

// Stop 停止桥接轮询、清理活跃子进程并通知远端断开注册。
func (b *LocalBridge) Stop(disconnect bool) {
	b.mu.Lock()
	if b.stopped {
		b.mu.Unlock()
		return
	}
	b.stopped = true
	wasStarted := b.started
	acpID := b.acpID
	cancel := b.loopCancel
	loopDone := b.loopDone
	b.mu.Unlock()

	b.markReady()
	if cancel != nil {
		cancel()
	}

	if wasStarted && disconnect {
		q := url.Values{}
		q.Set("bridge_id", b.bridgeID)
		q.Set("acp_id", acpID)
		discURL := b.baseURL + "/api/bridge/disconnect?" + q.Encode()
		dctx, dcancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
		status, _, err := b.doRequest(dctx, http.MethodDelete, discURL, nil, "", 2500*time.Millisecond)
		if err == nil && status == http.StatusMethodNotAllowed {
			_, _, _ = b.doRequest(dctx, http.MethodPost, discURL, nil, "", 2500*time.Millisecond)
		}
		dcancel()
	}

	b.tracker.killAll()

	if loopDone != nil {
		select {
		case <-loopDone:
		case <-time.After(1 * time.Second):
		}
	}
	workersDone := make(chan struct{})
	go func() {
		b.workerWG.Wait()
		close(workersDone)
	}()
	select {
	case <-workersDone:
	case <-time.After(1 * time.Second):
	}

	b.transport.CloseIdleConnections()
}

var _ = errors.New
