// Package health is GET /api/health: {status, timestamp, name}, where name
// is the "Device name" setting or else this computer's name
// (electron/mobile-identity.ts macDisplayName).
package health

import (
	"context"
	"database/sql"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Group is the route group's kill-switch name.
const Group = "health"

const maxDeviceNameLength = 60

// Service answers /api/health.
type Service struct {
	DB    func() *sql.DB // nil until the database is open
	Ready func() bool    // the Node server is up

	mu        sync.Mutex
	auto      string
	stamp     string // app_settings.updated_at the cached custom name is from
	custom    string
	hasCustom bool
}

// Invalidate drops the cached names (after a settings write; Node re-reads
// the computer name then too).
func (s *Service) Invalidate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.auto, s.stamp, s.hasCustom = "", "", false
}

// Get is GET /api/health.
func (s *Service) Get(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if s.Ready != nil && !s.Ready() {
		o := jsonx.NewObject()
		o.Set("status", "starting")
		httpx.JSON(w, r, http.StatusServiceUnavailable, o)
		return nil
	}
	o := jsonx.NewObject()
	o.Set("status", "ok")
	o.Set("timestamp", time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
	o.Set("name", s.name(r.Context()))
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

func (s *Service) name(ctx context.Context) string {
	if c, ok := s.customName(ctx); ok {
		return c
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.auto == "" {
		s.auto = autoDeviceName()
	}
	return s.auto
}

// customName reads settings.deviceName, re-parsing the row only when its
// updated_at moved.
func (s *Service) customName(ctx context.Context) (string, bool) {
	if s.DB == nil {
		return "", false
	}
	db := s.DB()
	if db == nil {
		return "", false
	}
	var stamp string
	if err := db.QueryRowContext(ctx, `SELECT updated_at FROM app_settings WHERE id = 'default'`).Scan(&stamp); err != nil {
		return "", false
	}
	s.mu.Lock()
	if stamp == s.stamp {
		c, ok := s.custom, s.hasCustom
		s.mu.Unlock()
		return c, ok
	}
	s.mu.Unlock()
	var raw string
	if err := db.QueryRowContext(ctx, `SELECT settings_data FROM app_settings WHERE id = 'default'`).Scan(&raw); err != nil {
		return "", false
	}
	custom := ""
	if v, err := jsonx.Parse([]byte(raw)); err == nil {
		if o, ok := jsonx.AsObject(v); ok {
			custom = ResolveDeviceName(o.Val("deviceName"), "")
		}
	}
	s.mu.Lock()
	s.stamp, s.custom, s.hasCustom = stamp, custom, custom != ""
	s.mu.Unlock()
	return custom, custom != ""
}

// ResolveDeviceName ports resolveDeviceName: whitespace runs collapsed,
// trimmed, cut to 60 UTF-16 units, trimmed again; auto when nothing is left.
func ResolveDeviceName(custom any, auto string) string {
	str, ok := custom.(string)
	if !ok {
		return auto
	}
	var b strings.Builder
	space := false
	for _, r := range str {
		if jsonx.IsJSSpace(r) {
			if !space {
				b.WriteByte(' ')
			}
			space = true
			continue
		}
		space = false
		b.WriteRune(r)
	}
	t := jsonx.TrimJS(b.String())
	if u := utf16.Encode([]rune(t)); len(u) > maxDeviceNameLength {
		u = u[:maxDeviceNameLength]
		// A pair cut in half is a lone surrogate, which the JSON writer
		// turns into U+FFFD.
		if utf16.IsSurrogate(rune(u[len(u)-1])) {
			u[len(u)-1] = 0xFFFD
		}
		t = jsonx.TrimJS(string(utf16.Decode(u)))
	}
	if t == "" {
		return auto
	}
	return t
}

var localSuffix = regexp.MustCompile(`(?i)\.(local|lan)$`)

func autoDeviceName() string {
	name := ""
	if runtime.GOOS == "darwin" {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		out, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--get", "ComputerName").Output()
		cancel()
		if err == nil {
			name = jsonx.TrimJS(string(out))
		}
	}
	if name == "" {
		h, _ := os.Hostname()
		name = localSuffix.ReplaceAllString(h, "")
	}
	return name
}
