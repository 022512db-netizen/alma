// Package weixin serves the WeChat (ilink bot) login routes: the QR login
// against ilinkai.weixin.qq.com and the credentials file the bot reads
// (electron/channels/weixin-bot.ts's login half). The bot itself — its
// getupdates loop and the bridge's WebSocket — lives in Node and is reached
// through the /__alma_go/weixin ops (electron/go-b95-bridge.ts).
// GET /api/weixin/status is the live bridge's in-memory status: Node's,
// unless the WeixinBot runs in Go (G13b, Service.Bot).
package weixin

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/authbase"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/qrpng"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "weixin"

const (
	apiBase       = "https://ilinkai.weixin.qq.com"
	qrFetchTimout = 15 * time.Second
	// get_qrcode_status is a long poll that holds the request for about 30s,
	// so its timeout must outlast that, and a timeout means "no scan yet".
	qrStatusTimeout = 45 * time.Second
)

// Op posts one op to Node's /__alma_go/weixin.
type Op func(ctx context.Context, body []byte) ([]byte, error)

// Service runs the QR login. Its state is the bot's login half
// (loginInProgress, qrUrl, qrToken, qrExpired).
type Service struct {
	// DataDir is app.getPath('userData'); the bot's files are in weixin-state.
	DataDir string
	Node    Op
	NodeUp  func() bool
	HTTP    *http.Client
	// PollInterval is the wait between status polls (2s).
	PollInterval time.Duration
	// Bot is the WeixinBot when it runs in Go (G13b,
	// weixinbridge.Service); nil while Node's WeixinBridge holds it. Node's
	// ops still run (they make Node's bridge object), but the bot's login
	// state is answered here.
	Bot Bot
	// Wake asks for the lazy Node child and waits for it (nil: no lazy
	// child). With the bot here, an idle Node is needed only once a scan is
	// confirmed: 'start' connects Node's bridge to the brain.
	Wake func(ctx context.Context) error
	// Idle reports a lazy Node child not asked for yet.
	Idle func() bool
	// Start (G45) is set when Go owns the bot's lifecycle and Node makes no
	// WeixinBridge: the login's 'start' is this, and no op reaches Node.
	Start func()

	mu         sync.Mutex
	inProgress bool
	qrURL      any
	qrToken    any
	qrExpired  bool
	gen        int
}

// Bot is the Go WeixinBot's side of the login ops.
type Bot interface {
	// Prepare is ensureBotForGo + isUserLoggedIn() && !isTokenStale().
	Prepare() bool
	// Adopt is adoptGoLogin.
	Adopt()
	// Logout is forgetLoginForGo; whether there was a bot.
	Logout() bool
	// Status is WeixinBridge.getStatus() (or the answer without a bridge).
	Status() *jsonx.Object
}

// Register adds the routes.
func (s *Service) Register(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/weixin/qrcode", Group, false, s.qrcode)
	r.Handle(http.MethodPost, "/api/weixin/logout", Group, true, s.logout)
	r.Handle(http.MethodGet, "/api/weixin/status", Group, false, s.status)
}

// GET /api/weixin/status: the bot's, when it is Go's.
func (s *Service) status(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if s.Bot == nil {
		return httpx.ErrDefer
	}
	httpx.JSON(w, r, http.StatusOK, s.Bot.Status())
	return nil
}

func (s *Service) stateDir() string { return filepath.Join(s.DataDir, "weixin-state") }

func (s *Service) up() bool { return s.Node != nil && (s.NodeUp == nil || s.NodeUp()) }

func (s *Service) op(ctx context.Context, name string) (*jsonx.Object, error) {
	if !s.up() {
		return nil, errors.New("Node is not running")
	}
	o := jsonx.NewObject()
	o.Set("op", name)
	data, err := s.Node(ctx, jsonx.Marshal(o))
	if err != nil {
		return nil, err
	}
	v, err := jsonx.Parse(data)
	if err != nil {
		return nil, err
	}
	ans, ok := jsonx.AsObject(v)
	if !ok {
		return nil, fmt.Errorf("weixin op %s: not an object", name)
	}
	return ans, nil
}

func (s *Service) interval() time.Duration {
	if s.PollInterval > 0 {
		return s.PollInterval
	}
	return 2 * time.Second
}

func (s *Service) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return http.DefaultClient
}

func randomWechatUIN() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	n := binary.LittleEndian.Uint32(b[:])
	return base64.StdEncoding.EncodeToString([]byte(strconv.FormatUint(uint64(n), 10)))
}

var errAborted = errors.New("This operation was aborted")

// apiGet is weixin-bot.ts's apiGet: the response's JSON, or "HTTP n: body".
func (s *Service) apiGet(url string, headers map[string]string, timeout time.Duration) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, authbase.URL(url), nil)
	if err != nil {
		return nil, errors.New("fetch failed")
	}
	req.Header.Set("X-WECHAT-UIN", randomWechatUIN())
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := s.client().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, errAborted
		}
		return nil, errors.New("fetch failed")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		if ctx.Err() != nil {
			return nil, errAborted
		}
		return nil, errors.New("terminated")
	}
	text := jsonx.DecodeUTF8(raw)
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, fmt.Errorf("HTTP %d: %s", res.StatusCode, text)
	}
	v, err := jsonx.Parse([]byte(text))
	if err != nil {
		return nil, fmt.Errorf("Unexpected token in JSON: %s", err)
	}
	return v, nil
}

// prop is resp.k, with JS's TypeError for a null or primitive response.
func prop(v any, k string) (any, bool, error) {
	if o, ok := jsonx.AsObject(v); ok {
		if !o.Has(k) {
			return nil, false, nil
		}
		return o.Val(k), true, nil
	}
	if v == nil {
		return nil, false, fmt.Errorf("Cannot read properties of null (reading '%s')", k)
	}
	return nil, false, nil
}

func fetchQR(s *Service) (any, error) {
	return s.apiGet(apiBase+"/ilink/bot/get_bot_qrcode?bot_type=3", nil, qrFetchTimout)
}

// retZero is `resp.ret === 0`.
func retZero(v any) bool {
	r, _, _ := prop(v, "ret")
	n, ok := r.(float64)
	return ok && n == 0
}

// startLogin is WeixinBot.startLogin: a fresh QR. It answers the login
// generation it started (0 when one was already in progress).
func (s *Service) startLogin() (int, error) {
	s.mu.Lock()
	if s.inProgress {
		s.mu.Unlock()
		return 0, nil
	}
	s.qrURL, s.qrToken, s.qrExpired, s.inProgress = nil, nil, false, true
	s.gen++
	gen := s.gen
	s.mu.Unlock()

	fail := func(err error) (int, error) {
		s.mu.Lock()
		if s.gen == gen {
			s.inProgress, s.qrExpired = false, true
		}
		s.mu.Unlock()
		log.Printf("[WeixinBot] QR fetch failed: %v", err)
		return 0, err
	}
	resp, err := fetchQR(s)
	if err != nil {
		return fail(err)
	}
	ret, has, err := prop(resp, "ret")
	if err != nil {
		return fail(err)
	}
	if n, ok := ret.(float64); !ok || n != 0 {
		shown := "undefined"
		if has {
			shown = jsonx.ToString(ret)
		}
		return fail(fmt.Errorf("QR fetch ret=%s", shown))
	}
	img, _, _ := prop(resp, "qrcode_img_content")
	tok, _, _ := prop(resp, "qrcode")
	s.mu.Lock()
	if s.gen == gen {
		s.qrURL, s.qrToken = img, tok
	}
	s.mu.Unlock()
	return gen, nil
}

// str is `x || ”` for a credentials field.
func str(v any, def string) any {
	if jsonx.Truthy(v) {
		return v
	}
	return def
}

func (s *Service) saveCredentials(creds *jsonx.Object) error {
	dir := s.stateDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	p := filepath.Join(dir, "credentials.json")
	if err := os.WriteFile(p, jsonx.MarshalIndent(creds, "  "), 0o600); err != nil {
		return err
	}
	_ = os.Chmod(p, 0o600)
	return nil
}

// poll is WeixinBot.pollLoginStatus: the status (wait on a timeout); a
// confirm saves the credentials, an expiry fetches a new QR.
func (s *Service) poll(gen int) (string, error) {
	s.mu.Lock()
	tok := s.qrToken
	s.mu.Unlock()
	if !jsonx.Truthy(tok) {
		return "", errors.New("No QR token")
	}
	resp, err := s.apiGet(apiBase+"/ilink/bot/get_qrcode_status?qrcode="+encodeURIComponent(jsonx.ToString(tok)),
		map[string]string{"iLink-App-ClientVersion": "1"}, qrStatusTimeout)
	if errors.Is(err, errAborted) {
		return "wait", nil
	}
	if err != nil {
		return "", err
	}
	st, _, err := prop(resp, "status")
	if err != nil {
		return "", err
	}
	status, _ := st.(string)
	switch status {
	case "confirmed":
		get := func(k string) any { v, _, _ := prop(resp, k); return v }
		creds := jsonx.NewObject()
		creds.Set("bot_token", str(get("bot_token"), ""))
		creds.Set("base_url", str(get("baseurl"), apiBase))
		creds.Set("bot_id", str(get("ilink_bot_id"), ""))
		creds.Set("user_id", str(get("ilink_user_id"), ""))
		if err := s.saveCredentials(creds); err != nil {
			return "", err
		}
		s.mu.Lock()
		if s.gen == gen {
			s.inProgress = false
		}
		s.mu.Unlock()
		log.Printf("[WeixinBot] Login confirmed, bot: %s", jsonx.ToString(creds.Val("bot_id")))
	case "expired":
		qr, err := fetchQR(s)
		s.mu.Lock()
		if s.gen == gen {
			if err != nil {
				s.qrExpired, s.inProgress = true, false
			} else if retZero(qr) {
				s.qrURL, _, _ = prop(qr, "qrcode_img_content")
				s.qrToken, _, _ = prop(qr, "qrcode")
			}
		}
		s.mu.Unlock()
	}
	return status, nil
}

func (s *Service) current(gen int) (inProgress, expired bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inProgress && s.gen == gen, s.qrExpired
}

// wait is WeixinBridge.waitForLoginAndStart: poll until the scan is
// confirmed, then the bot (in Node) takes up the login and its loop.
func (s *Service) wait(gen int) {
	failures := 0
	for {
		if in, _ := s.current(gen); !in {
			return
		}
		status, err := s.poll(gen)
		if err != nil {
			failures++
			if failures >= 3 {
				s.mu.Lock()
				if s.gen == gen {
					s.inProgress, s.qrExpired = false, true
				}
				s.mu.Unlock()
				log.Printf("[WeixinBot] waitForLoginAndStart error: %v", err)
				return
			}
			time.Sleep(s.interval())
			continue
		}
		failures = 0
		if status == "confirmed" {
			log.Printf("[WeixinBridge] Login confirmed, starting bot")
			if s.Start != nil && s.Bot != nil {
				s.Start()
				s.Bot.Adopt()
				return
			}
			if !s.up() && s.Wake != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				err := s.Wake(ctx)
				cancel()
				if err != nil {
					log.Printf("[WeixinBot] waitForLoginAndStart error: %v", err)
				}
			}
			if _, err := s.op(context.Background(), "start"); err != nil {
				log.Printf("[WeixinBot] waitForLoginAndStart error: %v", err)
			} else if s.Bot != nil {
				s.Bot.Adopt()
			}
			return
		}
		if _, expired := s.current(gen); status == "expired" && expired {
			log.Printf("[WeixinBridge] QR expired, giving up")
			return
		}
		time.Sleep(s.interval())
	}
}

func (s *Service) qrcode(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	o := jsonx.NewObject()
	var loggedIn bool
	if s.Bot != nil && (s.Start != nil || s.Idle != nil && s.Idle() && s.Wake != nil) {
		// The bot is Go's and Node idle: Node's 'prepare' would only make
		// its bridge object, which 'start' makes (after the wake) anyway.
		loggedIn = s.Bot.Prepare()
	} else {
		prep, err := s.op(r.Context(), "prepare")
		if err != nil {
			return httpx.ErrDefer
		}
		loggedIn = prep.Val("loggedIn") == true
		if s.Bot != nil {
			loggedIn = s.Bot.Prepare()
		}
	}
	if loggedIn {
		o.Set("qrcode", nil)
		o.Set("expired", false)
		o.Set("loggedIn", true)
		httpx.JSON(w, r, http.StatusOK, o)
		return nil
	}
	gen, err := s.startLogin()
	if err != nil {
		httpx.Error(w, r, http.StatusInternalServerError, err.Error())
		return nil
	}
	if gen != 0 {
		go s.wait(gen)
	}
	s.mu.Lock()
	qrURL, expired := s.qrURL, s.qrExpired
	s.mu.Unlock()
	if jsonx.Truthy(qrURL) {
		data, ok := qrpng.DataURL(jsonx.ToString(qrURL), 256, 2)
		if !ok {
			httpx.Error(w, r, http.StatusInternalServerError, "The amount of data is too big to be stored in a QR Code")
			return nil
		}
		o.Set("qrcode", data)
		o.Set("expired", false)
		o.Set("loggedIn", false)
		httpx.JSON(w, r, http.StatusOK, o)
		return nil
	}
	o.Set("qrcode", nil)
	o.Set("expired", expired)
	o.Set("loggedIn", false)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

func (s *Service) logout(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	o := jsonx.NewObject()
	o.Set("ok", true)
	var hadBot bool
	switch {
	case s.Start != nil && s.Bot != nil:
		hadBot = s.Bot.Logout() // G45: Node has no bridge
	case s.up():
		ans, err := s.op(r.Context(), "logout")
		if err != nil {
			httpx.Error(w, r, http.StatusInternalServerError, err.Error())
			return nil
		}
		hadBot = ans.Val("bot") == true
		if s.Bot != nil {
			hadBot = s.Bot.Logout()
		}
	case s.Bot != nil:
		// Node idle with the bot here: Node's bridge has no bot of its own
		// (getBotForGo is null), so the answer is the Go bot's, as above.
		hadBot = s.Bot.Logout()
	default:
		// No Node, no bridge: Node's logout is a no-op then.
		httpx.JSON(w, r, http.StatusOK, o)
		return nil
	}
	if hadBot {
		_ = os.Remove(filepath.Join(s.stateDir(), "credentials.json"))
		_ = os.Remove(filepath.Join(s.stateDir(), "cursor.json"))
		// The last message's context_token per user (WeixinBot's sends need it).
		_ = os.Remove(filepath.Join(s.stateDir(), "context-tokens.json"))
		s.mu.Lock()
		s.qrURL, s.qrToken = nil, nil
		s.mu.Unlock()
	}
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// encodeURIComponent is JS's.
func encodeURIComponent(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-_.!~*'()", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
