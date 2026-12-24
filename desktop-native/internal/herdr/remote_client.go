package herdr

// RemoteClient is RelayE2EClient (shared/lib/relayE2E/client.ts): one
// encrypted socket to another computer's Alma, through the relay or
// LAN-direct, multiplexing every HTTP request and WebSocket over it.

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

const (
	rmtResponseAckStep     = 64 << 10
	rmtStreamBodyThreshold = 256 << 10
	rmtStreamBodyChunk     = 64 << 10
	rmtStreamBodyWindow    = 1 << 20
	rmtETagCacheMaxEntries = 64
	rmtETagCacheMaxBytes   = 16 << 20
	rmtETagEntryMaxBytes   = 2 << 20
)

// RemoteHostSilentError: the relay opened the socket but the host never
// answered the handshake — asleep, or off its network, before the relay
// noticed it gone.
const RemoteHostSilentError = "The computer didn't answer through the relay; it may be asleep or offline"

// RemoteHostOfflineError: the relay refused the socket because no computer
// is connected to it under this code. Starting alma-server alone doesn't
// connect it: it needs `alma-server pair`, and the desktop app needs Remote
// Access on (X: @shenggxhz). It names the relay that answered: the computer
// may be online on another one since it was added here, and only its new
// pairing link leads there (Discord: ianjoyce_).
func RemoteHostOfflineError(relayURL string) string {
	relay := relayURL
	if u, err := url.Parse(relayURL); err == nil && u.Host != "" {
		relay = u.Host
	}
	return "The computer isn't connected to " + relay + ". On it, turn on Remote Access in Alma, or run `alma-server status` (pair with `alma-server pair --token …`). If it uses another relay now, add it again with its new pairing link."
}

// The client's states (E2EClientState).
const (
	RemoteConnecting = "connecting"
	RemoteReady      = "ready"
	RemoteClosed     = "closed"
	RemoteError      = "error"
)

// RemoteClientOptions configures a RemoteClient.
type RemoteClientOptions struct {
	// ServerURL is the relay origin (https://…).
	ServerURL string
	Code      string
	// DirectURL dials this socket as is instead of the relay's routed
	// one: the host's LAN listener (ws://host:port/__alma_e2e__).
	DirectURL      string
	ConnectTimeout time.Duration
	// HelloTimeout, when set, is how long the host gets to answer the
	// handshake once the socket is open. Through the relay a silent host
	// is one the relay still holds a registration for while it sleeps or
	// lost its network: waiting out the whole ConnectTimeout for it only
	// makes the failure slower (Discord: pseudoyu).
	HelloTimeout time.Duration
	OnState      func(state, err string)
	// HTTPClient dials the socket (proxies); nil is the default.
	HTTPClient *http.Client
}

// RemoteClient is one encrypted tunnel.
type RemoteClient struct {
	opt RemoteClientOptions

	mu      sync.Mutex
	state   string
	conn    *websocket.Conn
	sess    *rmtSession
	rtt     time.Duration
	epoch   int
	counter int
	ready   chan struct{}
	lastErr string
	user    bool
	calls   map[string]*rmtCall
	socks   map[string]*RemoteSocket
	unacked int
	etag    *rmtETagCache

	wsem chan struct{}

	// heard is when the last frame from the host arrived (UnixNano).
	heard atomic.Int64
	// replays counts frames the replay window dropped (logged at 1, 2, 4…).
	replays atomic.Uint64
}

// NewRemoteClient returns a closed client; Connect dials it.
func NewRemoteClient(opt RemoteClientOptions) *RemoteClient {
	if opt.ConnectTimeout <= 0 {
		opt.ConnectTimeout = 20 * time.Second
	}
	return &RemoteClient{
		opt:   opt,
		state: RemoteClosed,
		calls: map[string]*rmtCall{},
		socks: map[string]*RemoteSocket{},
		etag:  newRmtETagCache(),
		wsem:  make(chan struct{}, 1),
	}
}

// URL is the socket the client dials.
func (c *RemoteClient) URL() string {
	if c.opt.DirectURL != "" {
		return c.opt.DirectURL
	}
	base := strings.TrimRight(c.opt.ServerURL, "/")
	if strings.HasPrefix(base, "http") {
		base = "ws" + strings.TrimPrefix(base, "http")
	}
	return base + "/c/" + RemoteRoutingToken(c.opt.Code) + "/__alma_e2e__"
}

// State is the client's state now.
func (c *RemoteClient) State() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// InFlight is the requests still waiting on the host; a route switch now
// would fail them.
func (c *RemoteClient) InFlight() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.calls)
}

func (c *RemoteClient) emit(state, err string) {
	if c.opt.OnState != nil {
		c.opt.OnState(state, err)
	}
}

// HeardSince is true when a frame from the host arrived at or after t:
// the host is alive even if one request through it has not come back yet.
func (c *RemoteClient) HeardSince(t time.Time) bool {
	return c.heard.Load() >= t.UnixNano()
}

// Connect dials and handshakes, or waits for the dial under way.
// RTT is the handshake's round trip to the host (hello to hello); zero
// before the client was ever ready.
func (c *RemoteClient) RTT() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rtt
}

func (c *RemoteClient) Connect(ctx context.Context) error {
	c.mu.Lock()
	switch c.state {
	case RemoteReady:
		c.mu.Unlock()
		return nil
	case RemoteConnecting:
	default:
		c.user = false
		c.state = RemoteConnecting
		c.ready = make(chan struct{})
		c.epoch++
		go c.dial(c.epoch)
		c.mu.Unlock()
		c.emit(RemoteConnecting, "")
		c.mu.Lock()
	}
	ready := c.ready
	c.mu.Unlock()
	select {
	case <-ready:
	case <-ctx.Done():
		return ctx.Err()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == RemoteReady {
		return nil
	}
	if c.lastErr != "" {
		return errors.New(c.lastErr)
	}
	return errors.New("E2E tunnel not connected")
}

// rmtDialCause is why a tunnel socket wasn't opened, short: the HTTP status
// the server answered, or the network's own error without Go's prefixes.
func rmtDialCause(resp *http.Response, err error) string {
	if resp != nil {
		return fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	cause := err.Error()
	if i := strings.LastIndex(cause, ": dial "); i >= 0 {
		cause = cause[i+2:]
	}
	cause = strings.TrimPrefix(cause, "failed to WebSocket dial: ")
	if len(cause) > 160 {
		cause = cause[:160] + "…"
	}
	return cause
}

func (c *RemoteClient) dial(epoch int) {
	ctx, cancel := context.WithTimeout(context.Background(), c.opt.ConnectTimeout)
	defer cancel()
	conn, resp, err := websocket.Dial(ctx, c.URL(), wsDialOptions(c.opt.HTTPClient))
	if err != nil {
		// The bare words said nothing a self-hosted relay's owner could act
		// on: say what refused the socket (X: @shenggxhz).
		msg := "Failed to open relay tunnel (" + rmtDialCause(resp, err) + ")"
		if ctx.Err() != nil {
			msg = "Encrypted relay connection timed out"
		} else if c.opt.DirectURL == "" && resp != nil && resp.StatusCode == http.StatusBadGateway {
			// Both relays answer 502 when no agent holds the code.
			msg = RemoteHostOfflineError(c.opt.ServerURL)
		}
		c.fail(epoch, msg)
		return
	}
	conn.SetReadLimit(256 << 20)
	hctx, hcancel := ctx, context.CancelFunc(func() {})
	if c.opt.HelloTimeout > 0 {
		hctx, hcancel = context.WithTimeout(ctx, c.opt.HelloTimeout)
	}
	sess, err := rmtInitiate(hctx, conn, c.opt.Code)
	timedOut := hctx.Err() != nil
	silent := timedOut && ctx.Err() == nil
	hcancel()
	if err != nil {
		msg := err.Error()
		if silent && c.opt.DirectURL == "" {
			msg = RemoteHostSilentError
		} else if timedOut {
			msg = "Encrypted relay connection timed out"
		} else if websocket.CloseStatus(err) != -1 || errors.Is(err, io.EOF) {
			msg = "Relay tunnel closed"
		}
		conn.CloseNow()
		c.fail(epoch, msg)
		return
	}
	c.mu.Lock()
	if epoch != c.epoch || c.state != RemoteConnecting {
		c.mu.Unlock()
		conn.CloseNow()
		return
	}
	c.conn, c.sess, c.state, c.lastErr = conn, sess, RemoteReady, ""
	c.unacked = 0
	c.rtt = sess.rtt
	close(c.ready)
	c.mu.Unlock()
	c.emit(RemoteReady, "")
	go c.readLoop(conn, sess, epoch)
}

func (c *RemoteClient) readLoop(conn *websocket.Conn, sess *rmtSession, epoch int) {
	for {
		typ, data, err := conn.Read(context.Background())
		if err != nil {
			c.closed(epoch, "Relay tunnel closed")
			return
		}
		if typ != websocket.MessageBinary {
			continue
		}
		f, err := sess.openFrame(data)
		if errors.Is(err, errRmtReplayed) {
			// The relay sent a frame again (or one a window old): drop it.
			if n := c.replays.Add(1); n&(n-1) == 0 {
				log.Printf("[herdr-remote] dropped a replayed or too-old E2E frame #%d (%d so far)", binary.BigEndian.Uint64(data[4:12]), n)
			}
			continue
		}
		if err != nil {
			c.fail(epoch, err.Error())
			conn.CloseNow()
			return
		}
		c.heard.Store(time.Now().UnixNano())
		c.onFrame(f)
	}
}

// fail is the session or the dial failing: state error, everything open
// on it fails.
func (c *RemoteClient) fail(epoch int, msg string) {
	c.mu.Lock()
	if epoch != c.epoch || c.state == RemoteError || c.state == RemoteClosed && c.user {
		c.mu.Unlock()
		return
	}
	c.state, c.lastErr = RemoteError, msg
	if c.ready != nil {
		select {
		case <-c.ready:
		default:
			close(c.ready)
		}
	}
	c.mu.Unlock()
	c.emit(RemoteError, msg)
	c.drop(msg)
}

// closed is the socket closing under the client.
func (c *RemoteClient) closed(epoch int, reason string) {
	c.mu.Lock()
	if epoch != c.epoch {
		c.mu.Unlock()
		return
	}
	emit := !c.user && c.state != RemoteError
	if emit {
		c.state, c.lastErr = RemoteClosed, reason
	}
	c.mu.Unlock()
	if emit {
		c.emit(RemoteClosed, "")
	}
	c.drop(reason)
}

// drop fails every pending call and closes every socket (handleClose).
func (c *RemoteClient) drop(reason string) {
	c.mu.Lock()
	calls, socks := c.calls, c.socks
	c.calls, c.socks = map[string]*rmtCall{}, map[string]*RemoteSocket{}
	c.mu.Unlock()
	for _, call := range calls {
		call.fail(errors.New(reason))
	}
	for _, s := range socks {
		s.closedBy(1006, reason)
	}
}

// DropSockets closes every socket on the tunnel, as if it had dropped, and
// leaves the requests to finish: a route switch moves the sockets onto the
// new road at once (their owners redial) while what is in flight drains.
func (c *RemoteClient) DropSockets(reason string) {
	c.mu.Lock()
	socks := c.socks
	c.socks = map[string]*RemoteSocket{}
	c.mu.Unlock()
	for _, s := range socks {
		s.closedBy(1006, reason)
	}
}

// rmtClientClosed is what a request on a client closed on purpose fails
// with.
const rmtClientClosed = "Client disconnected"

// Close closes the tunnel on purpose.
func (c *RemoteClient) Close() {
	c.mu.Lock()
	c.epoch++
	c.user = true
	was := c.state
	c.state = RemoteClosed
	conn := c.conn
	c.conn, c.sess = nil, nil
	c.unacked = 0
	if c.ready != nil {
		select {
		case <-c.ready:
		default:
			close(c.ready)
		}
	}
	if was != RemoteError {
		c.lastErr = rmtClientClosed
	}
	c.mu.Unlock()
	c.emit(RemoteClosed, "")
	c.drop(rmtClientClosed)
	if conn != nil {
		// Never block the caller (may be the UI thread on disconnect/quit)
		// waiting up to 5 s for an unreachable peer's close frame.
		go conn.Close(websocket.StatusNormalClosure, "")
	}
}

// send seals and writes one inner frame; frames go out in order.
func (c *RemoteClient) send(ctx context.Context, f rmtFrame) error {
	select {
	case c.wsem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-c.wsem }()
	c.mu.Lock()
	conn, sess := c.conn, c.sess
	c.mu.Unlock()
	if conn == nil || sess == nil {
		return errors.New("E2E tunnel not connected")
	}
	return conn.Write(ctx, websocket.MessageBinary, sess.sealFrame(f))
}

func (c *RemoteClient) sendLater(f rmtFrame) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = c.send(ctx, f)
	}()
}

func (c *RemoteClient) nextID(prefix string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.counter++
	return prefix + strconv.Itoa(c.counter)
}

// ---- HTTP ----

// RemoteResponse is one answer through the tunnel.
type RemoteResponse struct {
	Status int
	Header map[string]string
	// Body streams the answer; Close it.
	Body io.ReadCloser
}

type rmtHead struct {
	status int
	header map[string]string
	err    error
}

type rmtCall struct {
	head     chan rmtHead
	body     *rmtBody
	mu       sync.Mutex
	headSent bool
	credit   int
	creditCh chan struct{}
	upDone   chan struct{}
	upClosed bool
}

func (k *rmtCall) initUpload(window int) {
	k.mu.Lock()
	k.credit = window
	k.creditCh = make(chan struct{}, 1)
	k.upDone = make(chan struct{})
	k.mu.Unlock()
}

func (k *rmtCall) onHack(n int) {
	if n <= 0 {
		return
	}
	k.mu.Lock()
	k.credit += n
	ch := k.creditCh
	k.mu.Unlock()
	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (k *rmtCall) stopUpload() {
	k.mu.Lock()
	if k.upDone != nil && !k.upClosed {
		k.upClosed = true
		close(k.upDone)
	}
	k.mu.Unlock()
}

func (k *rmtCall) fail(err error) {
	k.mu.Lock()
	sent := k.headSent
	k.headSent = true
	if k.upDone != nil && !k.upClosed {
		k.upClosed = true
		close(k.upDone)
	}
	k.mu.Unlock()
	if !sent {
		k.head <- rmtHead{err: err}
	}
	k.body.end(err)
}

type rmtGzipReader struct {
	src io.ReadCloser
	gz  *gzip.Reader
	err error
}

func (g *rmtGzipReader) Read(p []byte) (int, error) {
	if g.err != nil {
		return 0, g.err
	}
	if g.gz == nil {
		r, err := gzip.NewReader(g.src)
		if err != nil {
			g.err = err
			return 0, err
		}
		g.gz = r
	}
	return g.gz.Read(p)
}

func (g *rmtGzipReader) Close() error {
	var err error
	if g.gz != nil {
		err = g.gz.Close()
	}
	if serr := g.src.Close(); err == nil {
		err = serr
	}
	return err
}

type rmtETagEntry struct {
	key    string
	etag   string
	header map[string]string
	body   []byte
	seq    uint64
}

type rmtETagCache struct {
	mu    sync.Mutex
	items map[string]*rmtETagEntry
	bytes int
	seq   uint64
}

func newRmtETagCache() *rmtETagCache {
	return &rmtETagCache{items: map[string]*rmtETagEntry{}}
}

func (ec *rmtETagCache) get(key string) *rmtETagEntry {
	ec.mu.Lock()
	defer ec.mu.Unlock()
	e := ec.items[key]
	if e != nil {
		ec.seq++
		e.seq = ec.seq
	}
	return e
}

func (ec *rmtETagCache) put(key, etag string, header map[string]string, body []byte) {
	if etag == "" || len(body) > rmtETagEntryMaxBytes {
		return
	}
	hdr := make(map[string]string, len(header))
	for k, v := range header {
		hdr[k] = v
	}
	cp := make([]byte, len(body))
	copy(cp, body)
	ec.mu.Lock()
	defer ec.mu.Unlock()
	if old := ec.items[key]; old != nil {
		ec.bytes -= len(old.body)
		delete(ec.items, key)
	}
	ec.seq++
	ec.items[key] = &rmtETagEntry{key: key, etag: etag, header: hdr, body: cp, seq: ec.seq}
	ec.bytes += len(cp)
	for len(ec.items) > rmtETagCacheMaxEntries || ec.bytes > rmtETagCacheMaxBytes {
		var victim *rmtETagEntry
		for _, it := range ec.items {
			if victim == nil || it.seq < victim.seq {
				victim = it
			}
		}
		if victim == nil {
			break
		}
		ec.bytes -= len(victim.body)
		delete(ec.items, victim.key)
	}
}

type rmtETagTee struct {
	src      io.ReadCloser
	buf      bytes.Buffer
	overflow bool
	done     bool
	onEOF    func([]byte)
}

func (t *rmtETagTee) Read(p []byte) (int, error) {
	n, err := t.src.Read(p)
	if n > 0 && !t.overflow {
		if t.buf.Len()+n > rmtETagEntryMaxBytes {
			t.overflow = true
			t.buf.Reset()
		} else {
			t.buf.Write(p[:n])
		}
	}
	if err == io.EOF && !t.done {
		t.done = true
		if !t.overflow && t.onEOF != nil {
			t.onEOF(t.buf.Bytes())
		}
	}
	return n, err
}

func (t *rmtETagTee) Close() error { return t.src.Close() }

func (c *RemoteClient) ackBytes(n int, flush bool) {
	c.mu.Lock()
	windowed := c.sess != nil && c.sess.windowed
	if !windowed {
		c.mu.Unlock()
		return
	}
	c.unacked += n
	send := 0
	if c.unacked > 0 && (flush || c.unacked >= rmtResponseAckStep) {
		send = c.unacked
		c.unacked = 0
	}
	c.mu.Unlock()
	if send > 0 {
		c.sendLater(rmtFrame{"t": "hrack", "n": send})
	}
}

func (c *RemoteClient) streamRequestBody(ctx context.Context, id string, call *rmtCall, body []byte) {
	offset := 0
	for offset < len(body) {
		call.mu.Lock()
		avail := call.credit
		ch := call.creditCh
		done := call.upDone
		call.mu.Unlock()
		if avail <= 0 {
			select {
			case <-ch:
				continue
			case <-done:
				return
			case <-ctx.Done():
				return
			}
		}
		n := min(rmtStreamBodyChunk, min(avail, len(body)-offset))
		call.mu.Lock()
		call.credit -= n
		call.mu.Unlock()
		chunk := body[offset : offset+n]
		if err := c.send(ctx, rmtFrame{"t": "hbody", "id": id, "b": chunk}); err != nil {
			return
		}
		offset += n
	}
	select {
	case <-call.upDone:
		return
	case <-ctx.Done():
		return
	default:
		_ = c.send(ctx, rmtFrame{"t": "hreqend", "id": id})
	}
}

// rmtBody is a response body fed by the read loop without blocking it.
type rmtBody struct {
	mu      sync.Mutex
	chunks  [][]byte
	done    bool
	err     error
	closed  bool
	wake    chan struct{}
	onClose func()
}

func newRmtBody() *rmtBody { return &rmtBody{wake: make(chan struct{}, 1)} }

func (b *rmtBody) signal() {
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

func (b *rmtBody) push(p []byte) {
	b.mu.Lock()
	if !b.done && !b.closed {
		b.chunks = append(b.chunks, p)
	}
	b.mu.Unlock()
	b.signal()
}

func (b *rmtBody) end(err error) {
	b.mu.Lock()
	if !b.done {
		b.done, b.err = true, err
	}
	b.mu.Unlock()
	b.signal()
}

func (b *rmtBody) Read(p []byte) (int, error) {
	for {
		b.mu.Lock()
		if b.closed {
			b.mu.Unlock()
			return 0, errors.New("body closed")
		}
		if len(b.chunks) > 0 {
			n := copy(p, b.chunks[0])
			if n == len(b.chunks[0]) {
				b.chunks[0] = nil
				b.chunks = b.chunks[1:]
			} else {
				b.chunks[0] = b.chunks[0][n:]
			}
			b.mu.Unlock()
			return n, nil
		}
		if b.done {
			err := b.err
			b.mu.Unlock()
			if err == nil {
				err = io.EOF
			}
			return 0, err
		}
		b.mu.Unlock()
		<-b.wake
	}
}

func (b *rmtBody) Close() error {
	b.mu.Lock()
	was := b.closed
	b.closed = true
	done := b.done
	fn := b.onClose
	b.mu.Unlock()
	b.signal()
	if !was && !done && fn != nil {
		fn()
	}
	return nil
}

// Fetch sends one request (hreq) and returns the head; the body streams.
// Cancelling ctx cancels the request on the host (hcancel).
func (c *RemoteClient) Fetch(ctx context.Context, method, path string, header map[string]string, body []byte) (*RemoteResponse, error) {
	if err := c.Connect(ctx); err != nil {
		return nil, err
	}
	method = strings.ToUpper(method)
	if method == "" {
		method = "GET"
	}
	id := c.nextID("h")
	call := &rmtCall{head: make(chan rmtHead, 1), body: newRmtBody()}
	forget := func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.calls[id] != call {
			return false
		}
		delete(c.calls, id)
		return true
	}
	cancel := func(err error) {
		if forget() {
			call.fail(err)
			c.sendLater(rmtFrame{"t": "hcancel", "id": id})
		}
	}
	call.body.onClose = func() { cancel(errors.New("body closed")) }
	c.mu.Lock()
	c.calls[id] = call
	streamed := c.sess != nil && c.sess.streamed
	c.mu.Unlock()
	h := map[string]string{}
	for k, v := range header {
		h[strings.ToLower(k)] = v
	}
	if h["accept-encoding"] == "" && h["x-alma-gzip"] == "" {
		h["x-alma-gzip"] = "1"
	}
	useETag := c.etag != nil && method == "GET" && path != "/__alma_lan__" &&
		h["if-none-match"] == "" && h["range"] == "" && h["authorization"] == "" &&
		os.Getenv("ALMA_NO_RELAY_ETAG") != "1"
	var cached *rmtETagEntry
	if useETag {
		h["x-alma-etag"] = "1"
		if cached = c.etag.get(path); cached != nil {
			h["if-none-match"] = cached.etag
		}
	}
	f := rmtFrame{"t": "hreq", "id": id, "method": method, "path": path, "headers": h}
	streamBody := false
	if body != nil && method != "GET" && method != "HEAD" {
		if streamed && len(body) > rmtStreamBodyThreshold {
			f["stream"] = true
			streamBody = true
			call.initUpload(rmtStreamBodyWindow)
		} else {
			f["b"] = body
		}
	}
	if err := c.send(ctx, f); err != nil {
		if forget() {
			call.fail(err)
		}
		return nil, err
	}
	if streamBody {
		go c.streamRequestBody(ctx, id, call, body)
	}
	stop := context.AfterFunc(ctx, func() { cancel(ctx.Err()) })
	var hd rmtHead
	select {
	case hd = <-call.head:
	case <-ctx.Done():
		cancel(ctx.Err())
		return nil, ctx.Err()
	}
	if hd.err != nil {
		stop()
		return nil, hd.err
	}
	if useETag && hd.status == 304 && cached != nil {
		stop()
		hdr := make(map[string]string, len(cached.header))
		for k, v := range cached.header {
			hdr[k] = v
		}
		if et := hd.header["etag"]; et != "" {
			hdr["etag"] = et
		}
		return &RemoteResponse{Status: 200, Header: hdr, Body: io.NopCloser(bytes.NewReader(cached.body))}, nil
	}
	res := &RemoteResponse{Status: hd.status, Header: hd.header, Body: call.body}
	if hd.status == 204 || hd.status == 304 {
		res.Body = io.NopCloser(strings.NewReader(""))
		return res, nil
	}
	if method != "HEAD" && strings.Contains(strings.ToLower(res.Header["content-encoding"]), "gzip") {
		delete(res.Header, "content-encoding")
		delete(res.Header, "content-length")
		res.Body = &rmtGzipReader{src: res.Body}
	}
	if useETag && hd.status == 200 {
		et := res.Header["etag"]
		ct := strings.ToLower(res.Header["content-type"])
		cc := strings.ToLower(res.Header["cache-control"])
		if et != "" && !strings.Contains(ct, "text/event-stream") && !strings.Contains(cc, "no-store") {
			hdrSnap := make(map[string]string, len(res.Header))
			for k, v := range res.Header {
				hdrSnap[k] = v
			}
			res.Body = &rmtETagTee{
				src: res.Body,
				onEOF: func(data []byte) {
					c.etag.put(path, et, hdrSnap, data)
				},
			}
		}
	}
	return res, nil
}

// ---- WebSocket ----

// RemoteSocketHandlers are a tunnelled socket's events; they run on the
// tunnel's reader and must not block.
type RemoteSocketHandlers struct {
	OnOpen    func()
	OnMessage func(text bool, data []byte)
	OnClose   func(code int, reason string)
}

// RemoteSocket is TunneledWebSocket: a WebSocket on the host, through the
// tunnel. Sends before it opens are queued.
type RemoteSocket struct {
	id string
	c  *RemoteClient
	h  RemoteSocketHandlers

	mu    sync.Mutex
	smu   sync.Mutex
	state int // 0 connecting, 1 open, 2 closing, 3 closed
	queue []rmtFrame
}

// OpenWebSocket opens path (with its query) on the host.
func (c *RemoteClient) OpenWebSocket(path string, h RemoteSocketHandlers) *RemoteSocket {
	s := &RemoteSocket{id: c.nextID("w"), c: c, h: h}
	c.mu.Lock()
	c.socks[s.id] = s
	c.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), c.opt.ConnectTimeout+5*time.Second)
		defer cancel()
		if err := c.Connect(ctx); err != nil {
			s.failed(err.Error())
			return
		}
		s.mu.Lock()
		gone := s.state >= 2
		s.mu.Unlock()
		if gone {
			c.mu.Lock()
			delete(c.socks, s.id)
			c.mu.Unlock()
			return
		}
		if err := c.send(ctx, rmtFrame{"t": "wopen", "id": s.id, "path": path}); err != nil {
			s.failed(err.Error())
		}
	}()
	return s
}

// Send sends a text or binary message; data is copied.
func (s *RemoteSocket) Send(text bool, data []byte) error {
	var f rmtFrame
	if text {
		f = rmtFrame{"t": "wmsg", "id": s.id, "s": string(data)}
	} else {
		f = rmtFrame{"t": "wmsg", "id": s.id, "b": append([]byte(nil), data...)}
	}
	s.smu.Lock()
	defer s.smu.Unlock()
	s.mu.Lock()
	switch s.state {
	case 0:
		s.queue = append(s.queue, f)
		s.mu.Unlock()
		return nil
	case 1:
		s.mu.Unlock()
		return s.c.send(context.Background(), f)
	}
	s.mu.Unlock()
	return errors.New("WebSocket is closed")
}

// Close closes the socket on the host too.
func (s *RemoteSocket) Close(code int, reason string) {
	s.mu.Lock()
	if s.state == 3 {
		s.mu.Unlock()
		return
	}
	s.state = 2
	s.mu.Unlock()
	f := rmtFrame{"t": "wclose", "id": s.id}
	if code != 0 {
		f["code"] = code
	}
	if reason != "" {
		f["reason"] = reason
	}
	s.c.sendLater(f)
	if code == 0 {
		code = 1000
	}
	s.closedBy(code, reason)
}

func (s *RemoteSocket) opened() {
	s.smu.Lock()
	defer s.smu.Unlock()
	s.mu.Lock()
	if s.state >= 2 {
		s.mu.Unlock()
		return
	}
	s.state = 1
	q := s.queue
	s.queue = nil
	s.mu.Unlock()
	if s.h.OnOpen != nil {
		s.h.OnOpen()
	}
	for _, f := range q {
		_ = s.c.send(context.Background(), f)
	}
}

func (s *RemoteSocket) failed(msg string) {
	s.c.mu.Lock()
	delete(s.c.socks, s.id)
	s.c.mu.Unlock()
	s.closedBy(1011, msg)
}

func (s *RemoteSocket) closedBy(code int, reason string) {
	s.mu.Lock()
	if s.state == 3 {
		s.mu.Unlock()
		return
	}
	s.state = 3
	s.queue = nil
	s.mu.Unlock()
	if s.h.OnClose != nil {
		s.h.OnClose(code, reason)
	}
}

// ---- Inner frames from the host ----

func rmtNum(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}

func rmtStr(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func (c *RemoteClient) onFrame(f rmtFrame) {
	id := rmtStr(f["id"])
	c.mu.Lock()
	call := c.calls[id]
	sock := c.socks[id]
	c.mu.Unlock()
	switch f["t"] {
	case "sync":
		c.sendLater(rmtFrame{"t": "synced"})
	case "hack":
		if call != nil {
			call.onHack(rmtNum(f["n"]))
		}
	case "hres":
		if call == nil {
			return
		}
		status := rmtNum(f["status"])
		if status == 0 {
			status = 200
		}
		h := map[string]string{}
		if m, ok := f["headers"].(map[string]any); ok {
			for k, v := range m {
				h[strings.ToLower(k)] = rmtStr(v)
			}
		}
		call.mu.Lock()
		sent := call.headSent
		call.headSent = true
		call.mu.Unlock()
		if !sent {
			call.head <- rmtHead{status: status, header: h}
		}
	case "hchunk":
		if b, ok := f["b"].([]byte); ok {
			c.ackBytes(len(b), false)
			if call != nil {
				call.body.push(b)
			}
		}
	case "hend":
		c.ackBytes(0, true)
		if call == nil {
			return
		}
		c.mu.Lock()
		delete(c.calls, id)
		c.mu.Unlock()
		call.stopUpload()
		call.body.end(nil)
	case "herr":
		c.ackBytes(0, true)
		if call == nil {
			return
		}
		c.mu.Lock()
		delete(c.calls, id)
		c.mu.Unlock()
		msg := rmtStr(f["message"])
		if msg == "" {
			msg = "Upstream error"
		}
		call.fail(errors.New(msg))
	case "wopened":
		if sock != nil {
			sock.opened()
		}
	case "werr":
		if sock != nil {
			msg := rmtStr(f["message"])
			if msg == "" {
				msg = "Desktop could not open the socket"
			}
			sock.failed(msg)
		}
	case "wmsg":
		if sock == nil || sock.h.OnMessage == nil {
			return
		}
		if s, ok := f["s"].(string); ok {
			sock.h.OnMessage(true, []byte(s))
		} else if b, ok := f["b"].([]byte); ok {
			sock.h.OnMessage(false, b)
		}
	case "wclose":
		if sock == nil {
			return
		}
		c.mu.Lock()
		delete(c.socks, id)
		c.mu.Unlock()
		code := rmtNum(f["code"])
		if code == 0 {
			code = 1000
		}
		sock.closedBy(code, rmtStr(f["reason"]))
	}
}
