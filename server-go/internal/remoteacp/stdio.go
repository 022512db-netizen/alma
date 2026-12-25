package remoteacp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/ai/acp"
)

const internalReqPrefix = "__work_acp_cfg_"

type sessionSyncState struct {
	mu              sync.Mutex
	cond            *sync.Cond
	pendingNew      map[string]bool
	baseModels      map[string]map[string]bool
	currentModels   map[string]string
	configured      map[string]bool
	internalReplies map[string]map[string]any
	internalSeq     int64
}

func newSessionSyncState() *sessionSyncState {
	s := &sessionSyncState{
		pendingNew:      make(map[string]bool),
		baseModels:      make(map[string]map[string]bool),
		currentModels:   make(map[string]string),
		configured:      make(map[string]bool),
		internalReplies: make(map[string]map[string]any),
	}
	s.cond = sync.NewCond(&s.mu)
	return s
}

func idKey(id any) (string, bool) {
	if id == nil {
		return "", false
	}
	b, err := json.Marshal(id)
	if err != nil {
		return "", false
	}
	return string(b), true
}

func parseConfigOptions(raw any) (map[string]bool, string, string) {
	bases := make(map[string]bool)
	curModel := ""
	curEffort := ""
	list, ok := raw.([]any)
	if !ok {
		return bases, curModel, curEffort
	}
	for _, item := range list {
		opt, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id, _ := opt["id"].(string)
		cur, _ := opt["currentValue"].(string)
		cur = strings.TrimSpace(cur)
		choices, _ := opt["options"].([]any)
		switch id {
		case "model":
			if cur != "" {
				curModel = cur
			}
			for _, c := range choices {
				if cm, ok := c.(map[string]any); ok {
					if v, ok := cm["value"].(string); ok && strings.TrimSpace(v) != "" {
						bases[strings.TrimSpace(v)] = true
					}
				}
			}
		case "thought_level":
			if cur != "" {
				curEffort = cur
			}
		}
	}
	return bases, curModel, curEffort
}

// RunStream 启动远程 ACP 会话并将 stdin/stdout 双向桥接到远端与内置本地工具。
func RunStream(ctx context.Context, cfg *Config, initialCwd string, stdin io.Reader, stdout io.Writer, stderr io.Writer) error {
	if cfg == nil {
		return errors.New("remoteacp: nil config")
	}
	if _, ok := normalizeBaseURL(cfg.BaseURL); !ok || cleanToken(cfg.Token) == "" {
		return errors.New("remoteacp: invalid base URL or empty token")
	}
	if stderr == nil {
		stderr = io.Discard
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	client := NewClient(cfg.BaseURL, cfg.Token, cfg.AutoApprove)
	defer client.Close()

	bridge := NewLocalBridge(cfg, initialCwd, stderr)
	defer bridge.Stop(true)

	acpID, err := client.Open(runCtx, cfg.NativeActivity)
	if err != nil {
		return err
	}

	var stdoutMu sync.Mutex
	writeStdout := func(line string) {
		stdoutMu.Lock()
		defer stdoutMu.Unlock()
		if _, werr := io.WriteString(stdout, line+"\n"); werr != nil {
			cancel()
		}
	}

	coalesceInterval := time.Duration(cfg.CoalesceMS) * time.Millisecond
	if cfg.CoalesceMS <= 0 {
		coalesceInterval = 0
	}
	coalescer := newStreamChunkCoalescer(coalesceInterval, coalesceMaxChars, writeStdout)
	defer coalescer.Close()

	syncState := newSessionSyncState()
	hasDefaults := cfg.DefaultModel != "" || cfg.DefaultEffort != ""

	onRPC := func(rawJSON string) {
		if hasDefaults {
			var obj map[string]any
			if err := json.Unmarshal([]byte(rawJSON), &obj); err == nil && obj != nil {
				if ridStr, ok := obj["id"].(string); ok && strings.HasPrefix(ridStr, internalReqPrefix) {
					syncState.mu.Lock()
					syncState.internalReplies[ridStr] = obj
					syncState.cond.Broadcast()
					syncState.mu.Unlock()
					return
				}
				if key, hasID := idKey(obj["id"]); hasID {
					if res, ok := obj["result"].(map[string]any); ok {
						syncState.mu.Lock()
						isNew := syncState.pendingNew[key]
						if isNew {
							delete(syncState.pendingNew, key)
						}
						syncState.mu.Unlock()
						if isNew {
							if sid, _ := res["sessionId"].(string); sid != "" {
								bases, curModel, _ := parseConfigOptions(res["configOptions"])
								syncState.mu.Lock()
								syncState.baseModels[sid] = bases
								syncState.currentModels[sid] = curModel
								syncState.mu.Unlock()
							}
						}
					}
				}
			}
		}
		coalescer.Push(rawJSON)
	}

	sseDone := make(chan struct{})
	go func() {
		defer close(sseDone)
		_ = client.StreamEvents(runCtx, stderr, onRPC)
		cancel()
	}()
	defer func() {
		cancel()
		syncState.mu.Lock()
		syncState.cond.Broadcast()
		syncState.mu.Unlock()
		select {
		case <-sseDone:
		case <-time.After(2 * time.Second):
		}
	}()

	sendInternalAndWait := func(method string, params map[string]any, timeout time.Duration) map[string]any {
		syncState.mu.Lock()
		syncState.internalSeq++
		iid := fmt.Sprintf("%s%d", internalReqPrefix, syncState.internalSeq)
		syncState.mu.Unlock()

		if err := client.Send(runCtx, map[string]any{
			"jsonrpc": "2.0",
			"id":      iid,
			"method":  method,
			"params":  params,
		}); err != nil {
			return nil
		}

		timer := time.AfterFunc(timeout, func() {
			syncState.mu.Lock()
			syncState.cond.Broadcast()
			syncState.mu.Unlock()
		})
		defer timer.Stop()

		deadline := time.Now().Add(timeout)
		syncState.mu.Lock()
		defer syncState.mu.Unlock()
		for {
			if reply, ok := syncState.internalReplies[iid]; ok {
				delete(syncState.internalReplies, iid)
				return reply
			}
			if runCtx.Err() != nil || time.Now().After(deadline) {
				return nil
			}
			syncState.cond.Wait()
		}
	}

	applyDefaultsForSession := func(sid string) error {
		if !hasDefaults || sid == "" {
			return nil
		}
		syncState.mu.Lock()
		if syncState.configured[sid] {
			syncState.mu.Unlock()
			return nil
		}
		bases := syncState.baseModels[sid]
		curModel := syncState.currentModels[sid]
		syncState.mu.Unlock()

		if cfg.RequireModel && !bases[cfg.DefaultModel] {
			return errors.New("远端 ACP 未列出指定的任务模型")
		}
		if cfg.DefaultModel != "" && (!cfg.RequireModel || cfg.DefaultModel != curModel) {
			var resp map[string]any
			if bases[cfg.DefaultModel] {
				resp = sendInternalAndWait("session/set_config_option", map[string]any{
					"sessionId": sid,
					"configId":  "model",
					"value":     cfg.DefaultModel,
				}, 15*time.Second)
			} else {
				resp = sendInternalAndWait("session/set_model", map[string]any{
					"sessionId": sid,
					"modelId":   cfg.DefaultModel,
				}, 15*time.Second)
			}
			if cfg.RequireModel {
				res, _ := resp["result"].(map[string]any)
				_, confirmedModel, _ := parseConfigOptions(res["configOptions"])
				if resp == nil || resp["error"] != nil || confirmedModel != cfg.DefaultModel {
					return errors.New("远端 ACP 未确认指定的任务模型")
				}
			} else if resp != nil && resp["error"] != nil {
				fmt.Fprintf(stderr, "[work_acp] 设置默认模型失败：%v\n", resp["error"])
			}
		}
		if cfg.DefaultEffort != "" {
			resp := sendInternalAndWait("session/set_config_option", map[string]any{
				"sessionId": sid,
				"configId":  "thought_level",
				"value":     cfg.DefaultEffort,
			}, 15*time.Second)
			if resp != nil && resp["error"] != nil {
				fmt.Fprintf(stderr, "[work_acp] 设置默认思考强度失败：%v\n", resp["error"])
			}
		}
		syncState.mu.Lock()
		syncState.configured[sid] = true
		syncState.mu.Unlock()
		return nil
	}

	type lineRead struct {
		text string
		err  error
	}
	lineCh := make(chan lineRead, 16)
	go func() {
		defer close(lineCh)
		reader := bufio.NewReaderSize(stdin, 64*1024)
		for {
			line, rerr := readFullLine(reader)
			if line != "" {
				select {
				case lineCh <- lineRead{text: line}:
				case <-runCtx.Done():
					return
				}
			}
			if rerr != nil {
				select {
				case lineCh <- lineRead{err: rerr}:
				case <-runCtx.Done():
				}
				return
			}
		}
	}()

	writeRPCError := func(id any, err error) {
		payload, merr := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"error": map[string]any{
				"code":    -32000,
				"message": err.Error(),
			},
		})
		if merr == nil {
			coalescer.Push(string(payload))
		}
	}

	for {
		var item lineRead
		var ok bool
		select {
		case <-runCtx.Done():
			return nil
		case item, ok = <-lineCh:
			if !ok {
				return nil
			}
		}
		if item.err != nil {
			if errors.Is(item.err, io.EOF) {
				return nil
			}
			return item.err
		}

		trimmed := strings.TrimSpace(item.text)
		if trimmed == "" {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
			fmt.Fprintf(stderr, "[work_acp] 忽略无效 JSON 输入：%v\n", err)
			continue
		}
		if obj == nil {
			continue
		}

		method, _ := obj["method"].(string)
		params, _ := obj["params"].(map[string]any)

		switch method {
		case "session/new", "session/load", "session/resume":
			cwdVal, _ := params["cwd"].(string)
			if strings.TrimSpace(cwdVal) == "" {
				cwdVal = initialCwd
			}
			bridge.EnsureAttached(runCtx, acpID, cwdVal, 2500*time.Millisecond)
			if hasDefaults {
				if key, hasID := idKey(obj["id"]); hasID {
					syncState.mu.Lock()
					syncState.pendingNew[key] = true
					syncState.mu.Unlock()
				}
			}
		case "session/prompt":
			bridge.EnsureAttached(runCtx, acpID, "", 3000*time.Millisecond)
		case "session/set_model", "session/set_config_option":
			if hasDefaults && !cfg.RequireModel {
				if sid, _ := params["sessionId"].(string); sid != "" {
					syncState.mu.Lock()
					syncState.configured[sid] = true
					syncState.mu.Unlock()
				}
			}
		}

		var sendErr error
		if hasDefaults && method == "session/prompt" {
			sid, _ := params["sessionId"].(string)
			if sid == "" && cfg.RequireModel {
				sendErr = errors.New("ACP 任务缺少会话标识")
			} else if sid != "" {
				sendErr = applyDefaultsForSession(sid)
			}
		}
		if sendErr == nil {
			sendErr = client.SendRaw(runCtx, []byte(trimmed))
		}
		if sendErr != nil {
			if id, hasID := obj["id"]; hasID && id != nil {
				writeRPCError(id, sendErr)
			} else {
				fmt.Fprintf(stderr, "[work_acp] 发送失败：%v\n", sendErr)
			}
			var st *httpStatusError
			if errors.As(sendErr, &st) && (st.statusCode == 404 || st.statusCode == 410) {
				return nil
			}
			if runCtx.Err() != nil {
				return nil
			}
		}
	}
}

// SpawnProcess 以进程内管道形式启动远程 ACP 传输，实现 acp.SpawnFunc 契约。
func SpawnProcess(command string, args []string, cwd string, env []string, stderr io.Writer) (*acp.AgentProcess, error) {
	cfg, ok := ResolveConfigFromEnv(env)
	if !ok {
		return nil, errors.New("remoteacp: missing valid remote ACP URL or token in environment")
	}
	if strings.TrimSpace(cwd) == "" {
		cwd = cfg.AlmaWorkspacePath
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	exited := make(chan struct{})

	var (
		codeMu sync.Mutex
		code   int
	)

	go func() {
		defer close(exited)
		defer outW.Close()
		defer inR.Close()
		defer cancel()

		err := RunStream(ctx, cfg, cwd, inR, outW, stderr)
		if err != nil && !errors.Is(err, context.Canceled) {
			if stderr != nil {
				fmt.Fprintf(stderr, "[remote-acp] %v\n", err)
			}
			codeMu.Lock()
			code = 1
			codeMu.Unlock()
		}
	}()

	return &acp.AgentProcess{
		Stdout: outR,
		Stdin:  inW,
		PID:    0,
		Exited: exited,
		ExitStatus: func() (int, string) {
			<-exited
			codeMu.Lock()
			defer codeMu.Unlock()
			return code, ""
		},
		Kill: func() error {
			cancel()
			_ = inR.Close()
			_ = outW.Close()
			return nil
		},
	}, nil
}

// RunStdioFromEnv 从进程环境变量读取配置并在标准输入输出上运行远程 ACP 代理。
func RunStdioFromEnv(ctx context.Context) error {
	cfg, ok := ResolveConfigFromEnv(os.Environ())
	if !ok {
		return errors.New("remoteacp: missing valid ALMA_REMOTE_ACP_URL or ALMA_REMOTE_ACP_TOKEN")
	}
	cwd, err := os.Getwd()
	if err != nil {
		cwd = cfg.AlmaWorkspacePath
	}
	return RunStream(ctx, cfg, cwd, os.Stdin, os.Stdout, os.Stderr)
}
