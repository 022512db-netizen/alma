// Package updatehost is the Go port of the native-app half of the update
// group (electron/update-native-host.ts and the /api/update/* routes in
// electron/server.ts). The native desktop app registers its loopback
// updater with POST /api/update/native-host; while it is registered,
// status/check/download/install are forwarded to it and its answer is
// passed through.
//
// Go owns the registration: it validates and keeps the host itself, and
// forwards the four operations. With no host, the operations defer to
// Node, whose own registry is then empty too, so Node answers from its
// headless auto-updater fallback exactly as before.
//
// A registration whose URL Go does not parse exactly as WHATWG URL does
// (anything but http://127.0.0.1, http://[::1] or http://localhost with an
// optional port and plain path) defers to Node, and from then on Go leaves
// the whole group to Node for the life of the process, so there is only
// ever one registry.
package updatehost

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "update"

// TokenHeader carries the token to the native app.
const TokenHeader = "X-Alma-Update-Token"

// SourceHeader tells the native app who asked for an install ("phone").
const SourceHeader = "X-Alma-Update-Source"

var timeouts = map[string]time.Duration{
	"status":   10 * time.Second,
	"check":    90 * time.Second,
	"download": 60 * time.Minute, // origin's download answers when it is done
	"install":  10 * time.Second,
}

type host struct{ url, token string }

// Service holds the registration.
type Service struct {
	// Client reaches the native app (nil: a direct client, no proxy, as
	// Node's dispatcher bypasses proxies for loopback hosts).
	Client *http.Client

	// Idle (G22) answers GET /api/update/status with no host while the
	// lazy Node child is idle: what Node's auto-updater fallback would
	// (HeadlessAppInfo). ok=false (Node not idle, the version unknown)
	// defers as before.
	Idle func() (*jsonx.Object, bool)

	// FromPhone reports whether a request came through a paired phone's
	// tunnel (mobilerelay.FromPhone). An install it asked for goes to the
	// native app with SourceHeader: phone, which restarts without asking
	// at the desktop: the phone asked its user, and nobody may be at the
	// computer. Nil: nothing is a phone's.
	FromPhone func(r *http.Request) bool

	mu        sync.Mutex
	host      *host
	nodeOwned bool // a registration went to Node: the group is Node's
}

// Register adds the routes.
func (s *Service) Register(r *router.Registry) {
	r.Handle(http.MethodPost, "/api/update/native-host", Group, true, s.register)
	r.Handle(http.MethodGet, "/api/update/status", Group, false, s.forward("status"))
	r.Handle(http.MethodPost, "/api/update/check", Group, false, s.forward("check"))
	r.Handle(http.MethodPost, "/api/update/download", Group, false, s.forward("download"))
	r.Handle(http.MethodPost, "/api/update/install", Group, false, s.forward("install"))
}

// isLoopback is isLoopbackAddress on the socket's peer address.
func isLoopback(remoteAddr string) bool {
	h, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return false
	}
	return h == "127.0.0.1" || h == "::1" || h == "::ffff:127.0.0.1"
}

// plainURL is the subset of URLs whose WHATWG parse Go is sure of: an http
// loopback origin with a decimal port in range and a path of unreserved
// characters.
var plainURL = regexp.MustCompile(`^http://(?:127\.0\.0\.1|\[::1\]|localhost)(?::([0-9]{1,5}))?(/[A-Za-z0-9._~/-]*)?$`)

func jsLength(s string) int { return len(utf16.Encode([]rune(s))) }

func (s *Service) register(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.nodeOwned {
		return httpx.ErrDefer
	}
	if !isLoopback(r.RemoteAddr) {
		httpx.Error(w, r, 403, "loopback only")
		return nil
	}
	in, ok := httpx.JSONBody(r, body, over)
	if !ok {
		s.nodeOwned = true
		return httpx.ErrDefer
	}
	u, uok := in.Val("url").(string)
	tok, tok2 := in.Val("token").(string)
	if !uok || !tok2 || !utf8.ValidString(tok) || jsLength(tok) < 16 {
		httpx.Error(w, r, 400, "url and token (16+ characters) are required")
		return nil
	}
	m := plainURL.FindStringSubmatch(u)
	if m != nil && m[1] != "" {
		if p, _ := strconv.Atoi(m[1]); p > 65535 {
			m = nil
		}
	}
	if m == nil {
		// Node may accept it (then its registry holds the host) or reject
		// it; either way the group is Node's from here on.
		s.nodeOwned = true
		s.host = nil
		return httpx.ErrDefer
	}
	s.host = &host{url: strings.TrimRight(u, "/"), token: tok}
	out := jsonx.NewObject()
	out.Set("success", true)
	httpx.JSON(w, r, 200, out)
	return nil
}

func (s *Service) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
}

// forward is forwardToUpdateNativeHost plus the route's passthrough.
func (s *Service) forward(op string) router.Handler {
	return func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			return httpx.ErrDefer // HEAD
		}
		s.mu.Lock()
		h, nodeOwned := s.host, s.nodeOwned
		s.mu.Unlock()
		if nodeOwned || h == nil {
			return s.noHost(w, r, op, nodeOwned)
		}
		source := ""
		if op == "install" && s.FromPhone != nil && s.FromPhone(r) {
			source = "phone"
		}
		status, v, err := s.call(r.Context(), h, op, source)
		if err != nil {
			if r.Context().Err() != nil {
				return nil // the caller left; Node's answer would go nowhere too
			}
			if errors.Is(err, context.DeadlineExceeded) {
				out := jsonx.NewObject()
				if op == "download" {
					out.Set("success", false)
					out.Set("error", "Update host timed out")
				} else {
					out.Set("status", "error")
					out.Set("message", "Update host timed out")
				}
				httpx.JSON(w, r, 504, out)
				return nil
			}
			s.mu.Lock()
			if s.host == h {
				s.host = nil
			}
			s.mu.Unlock()
			// Node has no host either: its auto-updater answers.
			return s.noHost(w, r, op, false)
		}
		httpx.JSON(w, r, status, v)
		return nil
	}
}

func (s *Service) call(ctx context.Context, h *host, op, source string) (int, any, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, timeouts[op], context.DeadlineExceeded)
	defer cancel()
	method := http.MethodPost
	if op == "status" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, h.url+"/"+op, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set(TokenHeader, h.token)
	if source != "" {
		req.Header.Set(SourceHeader, source)
	}
	res, err := s.client().Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return 0, nil, err
	}
	// res.json(): UTF-8 decode (dropping a BOM), then JSON.parse.
	b = bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF"))
	v, err := jsonx.Parse([]byte(jsonx.DecodeUTF8(b)))
	if err != nil {
		return 0, nil, err // JSON.parse throws: the host is dropped
	}
	return res.StatusCode, v, nil
}

// noHost is the routes' fallback with no native host: Node's auto-updater,
// or while Node is idle, its answer from here — status (G22), and check
// and download where auto-update is unsupported (G23): Node's
// checkForUpdatesManually and downloadUpdate return before touching the
// updater then. A supported updater's check or download, and install (a
// native dialog), are Node's.
func (s *Service) noHost(w http.ResponseWriter, r *http.Request, op string, nodeOwned bool) error {
	if nodeOwned || s.Idle == nil || op == "install" {
		return httpx.ErrDefer
	}
	v, ok := s.Idle()
	switch {
	case !ok:
	case op == "status":
		httpx.JSON(w, r, 200, v)
		return nil
	case v.Val("autoUpdateSupported") == false:
		out := jsonx.NewObject()
		if op == "check" {
			out.Set("status", "unsupported")
			out.Set("message", unsupportedMessage)
		} else {
			out.Set("success", false)
			out.Set("error", unsupportedMessage)
		}
		if _, seen := idleLogged.LoadOrStore(op, true); !seen {
			log.Printf("[update-g23] %s with no host answered in Go (Node idle, auto-update unsupported)", op)
		}
		httpx.JSON(w, r, 200, out)
		return nil
	}
	return httpx.ErrDefer
}

var idleLogged sync.Map

// unsupportedMessage is auto-updater.ts UNSUPPORTED_MESSAGE.
const unsupportedMessage = "Auto-update is only available for distribution builds."

// HeadlessAppInfo is getAppInfo() in the headless server before any check:
// {name, version, autoUpdateSupported, autoUpdateStatus} with the initial
// status ({status:'idle'}, or 'unsupported' with its detail).
func HeadlessAppInfo(version string, supported bool) *jsonx.Object {
	st := jsonx.NewObject()
	if supported {
		st.Set("status", "idle")
	} else {
		st.Set("status", "unsupported")
		st.Set("detail", unsupportedMessage)
	}
	out := jsonx.NewObject()
	out.Set("name", "alma")
	out.Set("version", version)
	out.Set("autoUpdateSupported", supported)
	out.Set("autoUpdateStatus", st)
	return out
}
