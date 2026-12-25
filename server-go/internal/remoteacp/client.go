package remoteacp

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	gzipThresholdBytes = 64 * 1024
	coalesceMaxChars   = 4096
	remoteUserAgent    = "alma-remote-acp/1.0"
)

type httpStatusError struct {
	statusCode int
	body       string
}

func (e *httpStatusError) Error() string {
	msg := strings.TrimSpace(e.body)
	if len(msg) > 300 {
		msg = msg[:300]
	}
	if msg == "" {
		return fmt.Sprintf("HTTP %d", e.statusCode)
	}
	return fmt.Sprintf("HTTP %d: %s", e.statusCode, msg)
}

func newSharedTransport() *http.Transport {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       45 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
}

// Client 封装与远端 agy-mcp 服务端交互的 HTTP+SSE 会话协议。
type Client struct {
	baseURL     string
	token       string
	autoApprove bool
	transport   *http.Transport
	httpClient  *http.Client

	mu        sync.Mutex
	acpID     string
	lastSeq   int64
	closed    bool
	closeOnce sync.Once
}

// NewClient 创建复用长连接池的远程 ACP 会话客户端。
func NewClient(baseURL, token string, autoApprove bool) *Client {
	tr := newSharedTransport()
	return &Client{
		baseURL:     strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:       strings.TrimSpace(token),
		autoApprove: autoApprove,
		transport:   tr,
		httpClient:  &http.Client{Transport: tr},
	}
}

func (c *Client) setHeaders(req *http.Request, extra map[string]string) {
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("User-Agent", remoteUserAgent)
	for k, v := range extra {
		req.Header.Set(k, v)
	}
}

func isRetryableStatus(code int) bool {
	return code == http.StatusBadGateway || code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout
}

func isFatalSSEStatus(code int) bool {
	return code == http.StatusUnauthorized || code == http.StatusForbidden || code == http.StatusNotFound || code == http.StatusGone
}

func isRetryableNetErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var st *httpStatusError
	if errors.As(err, &st) {
		return isRetryableStatus(st.statusCode)
	}
	return true
}

func (c *Client) doWithRetry(ctx context.Context, method, fullURL string, body []byte, headers map[string]string, timeout time.Duration, attempts int) ([]byte, error) {
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for idx := 0; idx < attempts; idx++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		var bodyReader io.Reader
		if body != nil {
			bodyReader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(reqCtx, method, fullURL, bodyReader)
		if err != nil {
			cancel()
			return nil, err
		}
		c.setHeaders(req, headers)
		resp, err := c.httpClient.Do(req)
		if err != nil {
			cancel()
			lastErr = err
			if idx+1 < attempts && isRetryableNetErr(err) && ctx.Err() == nil {
				if !sleepContext(ctx, time.Duration(400*(idx+1))*time.Millisecond) {
					return nil, ctx.Err()
				}
				continue
			}
			return nil, err
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
		resp.Body.Close()
		cancel()
		if readErr != nil {
			lastErr = readErr
			if idx+1 < attempts && ctx.Err() == nil {
				if !sleepContext(ctx, time.Duration(400*(idx+1))*time.Millisecond) {
					return nil, ctx.Err()
				}
				continue
			}
			return nil, readErr
		}
		if resp.StatusCode >= 400 {
			stErr := &httpStatusError{statusCode: resp.StatusCode, body: string(data)}
			lastErr = stErr
			if idx+1 < attempts && isRetryableStatus(resp.StatusCode) && ctx.Err() == nil {
				if !sleepContext(ctx, time.Duration(400*(idx+1))*time.Millisecond) {
					return nil, ctx.Err()
				}
				continue
			}
			return nil, stErr
		}
		return data, nil
	}
	return nil, lastErr
}

// ACPID 返回当前打开的远端会话 ID。
func (c *Client) ACPID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.acpID
}

// LastSeq 返回最近确认的 SSE 事件序号。
func (c *Client) LastSeq() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastSeq
}

// Open 在远端创建一个新的 ACP 会话并返回 acp_id。
func (c *Client) Open(ctx context.Context, nativeActivity bool) (string, error) {
	opts := struct {
		AutoApprove    bool `json:"auto_approve"`
		NativeActivity bool `json:"native_activity,omitempty"`
	}{
		AutoApprove:    c.autoApprove,
		NativeActivity: nativeActivity,
	}
	payload, err := json.Marshal(opts)
	if err != nil {
		return "", err
	}
	raw, err := c.doWithRetry(
		ctx,
		http.MethodPost,
		c.baseURL+"/api/acp/sessions",
		payload,
		map[string]string{"Content-Type": "application/json"},
		8*time.Second,
		3,
	)
	if err != nil {
		return "", fmt.Errorf("创建远程 ACP 会话失败（%w）", err)
	}
	var res struct {
		ACPID string `json:"acp_id"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", fmt.Errorf("解析远程 ACP 会话响应失败：%w", err)
	}
	acpID := strings.TrimSpace(res.ACPID)
	if acpID == "" {
		return "", errors.New("服务端未返回有效 acp_id")
	}
	c.mu.Lock()
	c.acpID = acpID
	c.mu.Unlock()
	return acpID, nil
}

// Send 将 JSON-RPC 对象序列化后发送至远端 ACP 会话。
func (c *Client) Send(ctx context.Context, obj any) error {
	payload, err := json.Marshal(obj)
	if err != nil {
		return err
	}
	return c.SendRaw(ctx, payload)
}

// SendRaw 发送原始 JSON 负载，大包自动启用 gzip 压缩与自适应超时。
func (c *Client) SendRaw(ctx context.Context, payload []byte) error {
	acpID := c.ACPID()
	if acpID == "" {
		return errors.New("ACP session not opened")
	}
	headers := map[string]string{"Content-Type": "application/json"}
	body := payload
	if len(payload) >= gzipThresholdBytes {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		if _, err := gz.Write(payload); err == nil && gz.Close() == nil && buf.Len() < len(payload) {
			body = buf.Bytes()
			headers["Content-Encoding"] = "gzip"
		}
	}
	timeoutSec := 8.0 + float64(len(body))/float64(256*1024)
	if timeoutSec < 8.0 {
		timeoutSec = 8.0
	} else if timeoutSec > 60.0 {
		timeoutSec = 60.0
	}
	_, err := c.doWithRetry(
		ctx,
		http.MethodPost,
		c.baseURL+"/api/acp/sessions/"+acpID+"/send",
		body,
		headers,
		time.Duration(timeoutSec*float64(time.Second)),
		3,
	)
	if err != nil {
		return fmt.Errorf("发送 ACP 消息失败（%w）", err)
	}
	return nil
}

// StreamEvents 持续消费远端 SSE 事件流，并在断线时带序号退避续传。
func (c *Client) StreamEvents(ctx context.Context, stderr io.Writer, onRPC func(rawJSON string)) error {
	backoff := 500 * time.Millisecond
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c.mu.Lock()
		acpID := c.acpID
		after := c.lastSeq
		closed := c.closed
		c.mu.Unlock()
		if closed || acpID == "" {
			return nil
		}

		streamURL := fmt.Sprintf("%s/api/acp/sessions/%s/events?after=%d", c.baseURL, acpID, after)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL, nil)
		if err != nil {
			return err
		}
		c.setHeaders(req, map[string]string{
			"Accept":        "text/event-stream",
			"Cache-Control": "no-cache",
		})
		resp, err := c.httpClient.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !sleepContext(ctx, backoff) {
				return ctx.Err()
			}
			backoff = minDuration(3*time.Second, backoff*3/2)
			continue
		}
		if resp.StatusCode >= 400 {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			if isFatalSSEStatus(resp.StatusCode) {
				if stderr != nil {
					fmt.Fprintf(stderr, "[work_acp] 远端会话结束或不可用（HTTP %d）\n", resp.StatusCode)
				}
				return &httpStatusError{statusCode: resp.StatusCode, body: string(body)}
			}
			if !sleepContext(ctx, backoff) {
				return ctx.Err()
			}
			backoff = minDuration(3*time.Second, backoff*3/2)
			continue
		}

		backoff = 500 * time.Millisecond
		done, parseErr := c.readSSEStream(resp.Body, onRPC)
		resp.Body.Close()
		if done {
			return nil
		}
		if parseErr != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		if !sleepContext(ctx, backoff) {
			return ctx.Err()
		}
		backoff = minDuration(3*time.Second, backoff*3/2)
	}
}

func (c *Client) readSSEStream(r io.Reader, onRPC func(rawJSON string)) (bool, error) {
	reader := bufio.NewReaderSize(r, 64*1024)
	evName := "message"
	var evID *int64
	var dataLines []string

	flushEvent := func() bool {
		if len(dataLines) == 0 {
			evName = "message"
			evID = nil
			return false
		}
		payload := strings.Join(dataLines, "\n")
		if evID != nil {
			c.mu.Lock()
			if *evID > c.lastSeq {
				c.lastSeq = *evID
			}
			c.mu.Unlock()
		}
		switch evName {
		case "rpc":
			if onRPC != nil {
				onRPC(payload)
			}
		case "closed":
			return true
		}
		evName = "message"
		evID = nil
		dataLines = nil
		return false
	}

	for {
		line, err := readFullLine(reader)
		if line != "" || err == nil {
			trimmed := strings.TrimRight(line, "\r\n")
			if trimmed == "" {
				if flushEvent() {
					return true, nil
				}
			} else if !strings.HasPrefix(trimmed, ":") {
				switch {
				case strings.HasPrefix(trimmed, "event:"):
					evName = strings.TrimSpace(trimmed[6:])
				case strings.HasPrefix(trimmed, "id:"):
					if parsed, perr := strconv.ParseInt(strings.TrimSpace(trimmed[3:]), 10, 64); perr == nil {
						v := parsed
						evID = &v
					} else {
						evID = nil
					}
				case strings.HasPrefix(trimmed, "data:"):
					val := trimmed[5:]
					if strings.HasPrefix(val, " ") {
						val = val[1:]
					}
					dataLines = append(dataLines, val)
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) && len(dataLines) > 0 {
				if flushEvent() {
					return true, nil
				}
			}
			return false, err
		}
	}
}

// Close 幂等关闭远端 ACP 会话并释放空闲 HTTP 连接。
func (c *Client) Close() error {
	var closeErr error
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		acpID := c.acpID
		c.mu.Unlock()

		if acpID != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			_, err := c.doWithRetry(ctx, http.MethodDelete, c.baseURL+"/api/acp/sessions/"+acpID, nil, nil, 8*time.Second, 1)
			closeErr = err
		}
		c.transport.CloseIdleConnections()
	})
	return closeErr
}

func readFullLine(r *bufio.Reader) (string, error) {
	var sb strings.Builder
	for {
		frag, err := r.ReadString('\n')
		sb.WriteString(frag)
		if err == nil || !errors.Is(err, bufio.ErrBufferFull) {
			return sb.String(), err
		}
	}
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

type chunkKey struct {
	sessionID  string
	updateType string
}

type coalescerCmd struct {
	kind   int // 0=push, 1=flush, 2=close
	raw    string
	doneCh chan struct{}
}

// streamChunkCoalescer 合并相邻的同类型增量文本块，保证发送顺序严格一致。
type streamChunkCoalescer struct {
	emit     func(string)
	interval time.Duration
	maxChars int
	cmdCh    chan coalescerCmd
	doneCh   chan struct{}
}

func newStreamChunkCoalescer(interval time.Duration, maxChars int, emit func(string)) *streamChunkCoalescer {
	if maxChars < 256 {
		maxChars = coalesceMaxChars
	}
	c := &streamChunkCoalescer{
		emit:     emit,
		interval: interval,
		maxChars: maxChars,
		cmdCh:    make(chan coalescerCmd, 64),
		doneCh:   make(chan struct{}),
	}
	go c.run()
	return c
}

func (c *streamChunkCoalescer) Push(rawJSON string) {
	select {
	case c.cmdCh <- coalescerCmd{kind: 0, raw: rawJSON}:
	case <-c.doneCh:
		c.emit(rawJSON)
	}
}

func (c *streamChunkCoalescer) Flush() {
	ack := make(chan struct{})
	select {
	case c.cmdCh <- coalescerCmd{kind: 1, doneCh: ack}:
		select {
		case <-ack:
		case <-c.doneCh:
		}
	case <-c.doneCh:
	}
}

func (c *streamChunkCoalescer) Close() {
	ack := make(chan struct{})
	select {
	case c.cmdCh <- coalescerCmd{kind: 2, doneCh: ack}:
		select {
		case <-ack:
		case <-c.doneCh:
		}
	case <-c.doneCh:
	}
}

func (c *streamChunkCoalescer) run() {
	defer close(c.doneCh)

	var (
		hasPending bool
		curKey     chunkKey
		template   map[string]any
		parts      strings.Builder
		charCount  int
		timer      *time.Timer
		timerC     <-chan time.Time
	)

	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer = nil
			timerC = nil
		}
	}

	flushPending := func() {
		stopTimer()
		if !hasPending {
			return
		}
		params, _ := template["params"].(map[string]any)
		upd, _ := params["update"].(map[string]any)
		content, _ := upd["content"].(map[string]any)
		content["text"] = parts.String()
		if encoded, err := json.Marshal(template); err == nil {
			c.emit(string(encoded))
		}
		hasPending = false
		curKey = chunkKey{}
		template = nil
		parts.Reset()
		charCount = 0
	}

	handleRaw := func(rawJSON string) {
		if c.interval <= 0 || (!strings.Contains(rawJSON, `"agent_thought_chunk"`) && !strings.Contains(rawJSON, `"agent_message_chunk"`)) {
			flushPending()
			c.emit(rawJSON)
			return
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(rawJSON), &obj); err != nil {
			flushPending()
			c.emit(rawJSON)
			return
		}
		method, _ := obj["method"].(string)
		if _, hasID := obj["id"]; hasID || method != "session/update" {
			flushPending()
			c.emit(rawJSON)
			return
		}
		params, ok := obj["params"].(map[string]any)
		if !ok {
			flushPending()
			c.emit(rawJSON)
			return
		}
		sid, okSid := params["sessionId"].(string)
		upd, okUpd := params["update"].(map[string]any)
		if !okSid || !okUpd {
			flushPending()
			c.emit(rawJSON)
			return
		}
		utype, _ := upd["sessionUpdate"].(string)
		content, okContent := upd["content"].(map[string]any)
		if (utype != "agent_thought_chunk" && utype != "agent_message_chunk") || !okContent {
			flushPending()
			c.emit(rawJSON)
			return
		}
		ctype, _ := content["type"].(string)
		delta, okText := content["text"].(string)
		if ctype != "text" || !okText {
			flushPending()
			c.emit(rawJSON)
			return
		}

		key := chunkKey{sessionID: sid, updateType: utype}
		if hasPending && curKey != key {
			flushPending()
		}
		if !hasPending {
			hasPending = true
			curKey = key
			template = obj
		}
		parts.WriteString(delta)
		charCount += utf8.RuneCountInString(delta)
		if charCount >= c.maxChars {
			flushPending()
		} else if timer == nil {
			timer = time.NewTimer(c.interval)
			timerC = timer.C
		}
	}

	for {
		select {
		case cmd := <-c.cmdCh:
			switch cmd.kind {
			case 0:
				handleRaw(cmd.raw)
			case 1:
				flushPending()
				if cmd.doneCh != nil {
					close(cmd.doneCh)
				}
			case 2:
				flushPending()
				if cmd.doneCh != nil {
					close(cmd.doneCh)
				}
				return
			}
		case <-timerC:
			timer = nil
			timerC = nil
			flushPending()
		}
	}
}
