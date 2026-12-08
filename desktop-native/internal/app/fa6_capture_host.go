package app

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// POST /api/window-capture (`alma capture`, and skills that want a shot of
// the app) for the native app. In Electron the server asks the main
// window's renderer to run the capture pipeline (WindowCaptureDialog's
// onCaptureRequest); headless it has no window, so the server forwards it
// (server-patches/fa6-window-capture-host.patch) to a loopback endpoint
// this file serves:
//
//	POST /capture {redact?, background?, padding?, shadow?} -> image/png | {error}
//	POST /keep-awake {blockers: {id: display}}  (fa6_power.go)
//
// It runs the dialog's own grab and composition (gwcap.go): the saved
// preferences are the base, the request's fields win, and redaction is on
// unless the request turns it off, as in origin.

const fa6CapTimeout = 20 * time.Second // HEADLESS_CAPTURE_TIMEOUT_MS

type fa6CapHost struct {
	once  sync.Once
	url   string
	token string
	err   error

	mu     sync.Mutex
	cancel context.CancelFunc
}

var fa6CapHosts sync.Map // *App -> *fa6CapHost

func (a *App) fa6Cap() *fa6CapHost {
	h, _ := fa6CapHosts.LoadOrStore(a, &fa6CapHost{})
	return h.(*fa6CapHost)
}

// fa6CaptureHostStart serves the endpoint (once) and keeps it registered
// with client's server (a restarted sidecar forgets it). Called on every
// backend connect.
func (a *App) fa6CaptureHostStart(client *api.Client) {
	a.fa6PowerStart(client) // fa6_power.go: powerMonitor, powerSaveBlocker
	h := a.fa6Cap()
	h.once.Do(func() { h.err = a.fa6CapServe(h) })
	if h.err != nil {
		log.Printf("capture host: %v", h.err)
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	h.mu.Lock()
	if h.cancel != nil {
		h.cancel()
	}
	h.cancel = cancel
	h.mu.Unlock()
	go func() {
		warned := false
		for {
			rctx, rcancel := context.WithTimeout(ctx, 10*time.Second)
			err := client.Fa6RegisterCaptureHost(rctx, h.url, h.token, fa6SessionEnv(runtime.GOOS, os.Getenv))
			rcancel()
			var ae *api.Error
			switch {
			case err == nil:
				warned = false
			case errors.As(err, &ae) && ae.Status == http.StatusNotFound:
				if !warned {
					log.Printf("capture host: the server has no %s (server-patches/fa6-window-capture-host.patch); `alma capture` fails", api.Fa6CaptureHostPath)
					warned = true
				}
			case ctx.Err() == nil:
				log.Printf("capture host: register: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(k2UpdEvery):
			}
		}
	}()
}

// fa6SessionKeys make up a Linux graphical session's environment
// (SESSION_ENV_KEYS in electron/screen-linux-session.ts).
var fa6SessionKeys = []string{
	"DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS",
	"XDG_SESSION_TYPE", "XDG_CURRENT_DESKTOP", "HYPRLAND_INSTANCE_SIGNATURE", "SWAYSOCK", "NIRI_SOCKET",
}

// fa6SessionEnv is the session this app runs in, sent with the capture
// host: a server started outside it (a service, ssh, the alma-server
// deploy) has no DISPLAY of its own, and the phone's remote screen said
// there was no X11 or Wayland display (X: @shenggxhz). Nil off Linux.
func fa6SessionEnv(goos string, getenv func(string) string) map[string]string {
	if goos != "linux" {
		return nil
	}
	out := map[string]string{}
	for _, k := range fa6SessionKeys {
		if v := getenv(k); v != "" {
			out[k] = v
		}
	}
	if out["DISPLAY"] == "" && out["WAYLAND_DISPLAY"] == "" {
		return nil
	}
	return out
}

func (a *App) fa6CapServe(h *fa6CapHost) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		ln.Close()
		return err
	}
	h.url = "http://" + ln.Addr().String()
	h.token = hex.EncodeToString(b)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /capture", func(w http.ResponseWriter, r *http.Request) {
		var req fa6CapRequest
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req)
		png, err := a.fa6Capture(r.Context(), fa6CapOptions(gwcLoadPrefs(), req))
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	})
	// powerSaveBlocker's started blockers, whole (fa6_power.go); a server
	// that (re)registers sends its own, maybe none.
	mux.HandleFunc("POST /keep-awake", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Blockers map[string]bool `json:"blockers"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
			return
		}
		a.fa6KeepAwakeSet(req.Blockers)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true}`))
	})
	// desktopCapturer.getSources for screen-live (sl_screen.go).
	mux.HandleFunc("GET /sources", slSources)
	// The phone's view of a Windows computer (sl_winscreen.go).
	slwRoutes(mux)
	// The privacy screen over the computer's monitors (sl_privacy.go).
	slpRoutes(mux)
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Alma-Capture-Token")), []byte(h.token)) != 1 {
				http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
				return
			}
			mux.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go srv.Serve(ln)
	go func() {
		<-a.ctx.Done()
		srv.Close()
		a.fa6KeepAwakeSet(nil)
		slpManager().close()
		fa6CapHosts.Delete(a)
	}()
	return nil
}

// fa6CapRequest is HeadlessCaptureOptions.
type fa6CapRequest struct {
	Redact     *bool    `json:"redact"`
	Background *string  `json:"background"`
	Padding    *float64 `json:"padding"`
	Shadow     *bool    `json:"shadow"`
}

// fa6CapOptions is onCaptureRequest's merge: the saved preferences, then
// the request (redaction on unless it says otherwise), normalized.
func fa6CapOptions(prefs gwcOptions, req fa6CapRequest) gwcOptions {
	o := prefs
	o.Redact = req.Redact == nil || *req.Redact
	if req.Padding != nil && !math.IsNaN(*req.Padding) && !math.IsInf(*req.Padding, 0) {
		o.Padding = min(gwcMaxPadding, max(gwcMinPadding, int(math.Floor(*req.Padding+0.5))))
	}
	if req.Shadow != nil {
		o.Shadow = *req.Shadow
	}
	if req.Background != nil && *req.Background != "" {
		switch v := *req.Background; {
		case v == "transparent" || v == "wallpaper":
			o.Background = gwcBackground{Kind: v}
		case gwcIsPreset(v):
			o.Background = gwcBackground{Kind: "preset", ID: v}
		default:
			o.Background = gwcBackground{Kind: "solid", Color: fa6CSSColor(v)}
		}
	}
	return o
}

// fa6Capture grabs the main window (gwcBegin) and composes the PNG.
func (a *App) fa6Capture(ctx context.Context, o gwcOptions) ([]byte, error) {
	type res struct {
		png []byte
		err error
	}
	ch := make(chan res, 1)
	a.update(func() {
		a.gwcBegin(o.Redact, func(raw *gwcRaw, err error) {
			if err != nil {
				ch <- res{err: err}
				return
			}
			go func() {
				opts := o
				var wall image.Image
				if opts.Background.Kind == "wallpaper" {
					if wall = gwcLoadWallpaper(); wall == nil {
						opts.Background = gwcDefaults().Background // as the dialog does
					}
				}
				img := gwcComposeAll(raw, nil, 0, opts, wall, false)
				if img == nil {
					ch <- res{err: errors.New("Window capture failed")}
					return
				}
				b, err := gwcEncodePNG(img)
				ch <- res{b, err}
			}()
		})
	})
	t := time.NewTimer(fa6CapTimeout)
	defer t.Stop()
	select {
	case r := <-ch:
		return r.png, r.err
	case <-t.C:
		return nil, errors.New("Timed out waiting for the window capture to complete")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// fa6CSSColor turns the CSS colours a caller is likely to pass (#hex,
// rgb()/rgba(), the basic and common named colours) into the #rrggbbaa
// the composer reads; anything else is passed on as it is.
func fa6CSSColor(s string) string {
	v := strings.ToLower(strings.TrimSpace(s))
	if strings.HasPrefix(v, "#") {
		return v
	}
	if hex, ok := fa6NamedColors[v]; ok {
		return hex
	}
	for _, fn := range []string{"rgba(", "rgb("} {
		if !strings.HasPrefix(v, fn) || !strings.HasSuffix(v, ")") {
			continue
		}
		parts := strings.FieldsFunc(v[len(fn):len(v)-1], func(r rune) bool { return r == ',' || r == ' ' || r == '/' })
		if len(parts) != 3 && len(parts) != 4 {
			return s
		}
		var c [4]uint8
		c[3] = 255
		for i, p := range parts {
			pct := strings.HasSuffix(p, "%")
			f, err := strconv.ParseFloat(strings.TrimSuffix(p, "%"), 64)
			if err != nil {
				return s
			}
			switch {
			case i == 3 && pct:
				f = f / 100 * 255
			case i == 3:
				f *= 255
			case pct:
				f = f / 100 * 255
			}
			c[i] = uint8(min(255, max(0, math.Round(f))))
		}
		return fmt.Sprintf("#%02x%02x%02x%02x", c[0], c[1], c[2], c[3])
	}
	return s
}

var fa6NamedColors = map[string]string{
	"black": "#000000", "white": "#ffffff", "red": "#ff0000", "green": "#008000", "blue": "#0000ff",
	"yellow": "#ffff00", "cyan": "#00ffff", "aqua": "#00ffff", "magenta": "#ff00ff", "fuchsia": "#ff00ff",
	"gray": "#808080", "grey": "#808080", "silver": "#c0c0c0", "maroon": "#800000", "olive": "#808000",
	"lime": "#00ff00", "teal": "#008080", "navy": "#000080", "purple": "#800080", "orange": "#ffa500",
	"pink": "#ffc0cb", "brown": "#a52a2a", "gold": "#ffd700", "indigo": "#4b0082", "violet": "#ee82ee",
	"coral": "#ff7f50", "salmon": "#fa8072", "beige": "#f5f5dc", "ivory": "#fffff0", "khaki": "#f0e68c",
	"lavender": "#e6e6fa", "crimson": "#dc143c", "tomato": "#ff6347", "turquoise": "#40e0d0",
	"skyblue": "#87ceeb", "steelblue": "#4682b4", "slategray": "#708090", "darkgray": "#a9a9a9",
	"lightgray": "#d3d3d3", "whitesmoke": "#f5f5f5", "darkslategray": "#2f4f4f", "midnightblue": "#191970",
	"royalblue": "#4169e1", "seagreen": "#2e8b57", "forestgreen": "#228b22", "chocolate": "#d2691e",
	"tan": "#d2b48c", "plum": "#dda0dd", "orchid": "#da70d6", "mintcream": "#f5fffa", "snow": "#fffafa",
}
