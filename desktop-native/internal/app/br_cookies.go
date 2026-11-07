package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Cookie bridges of electron/main.ts:
//
//   - syncAllCookiesToToolSessions / syncGoogleCookiesToToolSessions: when
//     a sign-in window (gw_web.go) closes, its cookies (the default
//     session's) are copied into the tool partition.
//   - xiaohongshu-export/import/clear-cookies (Settings > Web Search >
//     Cookie Management), through the clipboard like WebSearchSettings.tsx.
//
// Natively the "tool partition" is two places: the in-app browser's
// alma-browser session (bpSession(""), as persist:alma-browser is the
// sidebar browser's in Electron), and the server's tool cookie jar
// (/api/tool-cookies, server-patches/tool-cookies.patch), which headless
// WebFetch sends. The server half runs only when the route answers.

// brCkStore is a cookie store: mygo.Cookies, a Session's, or a test fake.
type brCkStore interface {
	List(f mygo.CookieFilter) ([]mygo.Cookie, error)
	Set(c mygo.Cookie) error
	Delete(c mygo.Cookie) error
}

const brCkXhsDomain = "xiaohongshu.com"

type brCkState struct {
	// Test hooks; nil means mygo.Cookies, bpSession("") and mygo.Clipboard.
	signIn, tool brCkStore
	writeClip    func(string) error
}

var (
	brCkStatesMu sync.Mutex
	brCkStates   = map[*App]*brCkState{}
)

func (a *App) brCk() *brCkState {
	brCkStatesMu.Lock()
	defer brCkStatesMu.Unlock()
	s := brCkStates[a]
	if s == nil {
		s = &brCkState{}
		brCkStates[a] = s
	}
	return s
}

// brCkStores returns the sign-in (default) and tool stores; UI thread
// (bpSession). Either is nil without web views.
func (a *App) brCkStores() (signIn, tool brCkStore) {
	s := a.brCk()
	signIn, tool = s.signIn, s.tool
	if mygo.WebViewAvailable() {
		if signIn == nil {
			signIn = mygo.Cookies
		}
		if tool == nil {
			tool = a.bpSession("").Cookies
		}
	}
	return signIn, tool
}

func (a *App) brCkWriteClipboard(text string) error {
	if f := a.brCk().writeClip; f != nil {
		return f(text)
	}
	return mygo.Clipboard.Write(transfer.TextData(text))
}

// brCkServer returns the client when the server has the jar route.
func (a *App) brCkServer(ctx context.Context) *api.Client {
	c := a.client
	if c == nil {
		return nil
	}
	if _, err := c.BrToolCookies(ctx, "capability.invalid"); err != nil {
		return nil
	}
	return c
}

// brCkToEditor is main.ts's export mapping (cookie-editor.com's format).
func brCkToEditor(c mygo.Cookie, exportSameSite bool) api.BrToolCookie {
	out := api.BrToolCookie{
		Domain: c.Domain, HostOnly: !strings.HasPrefix(c.Domain, "."), HTTPOnly: c.HTTPOnly,
		Name: c.Name, Path: c.Path, Secure: c.Secure, Session: c.Expires.IsZero(), Value: c.Value,
	}
	if out.Path == "" {
		out.Path = "/"
	}
	if !c.Expires.IsZero() {
		out.ExpirationDate = float64(c.Expires.Unix())
	}
	switch c.SameSite {
	case mygo.CookieSameSiteLax:
		out.SameSite = "lax"
	case mygo.CookieSameSiteStrict:
		out.SameSite = "strict"
	case mygo.CookieSameSiteNone:
		out.SameSite = "no_restriction"
	default:
		out.SameSite = "unspecified"
		if exportSameSite { // sameSite === 'unspecified' ? 'no_restriction'
			out.SameSite = "no_restriction"
		}
	}
	if exportSameSite {
		out.StoreID = "0"
	}
	return out
}

// brCkFromEditor is main.ts's import mapping. SameSite=None needs Secure in
// WebKit; an insecure no_restriction cookie falls back to the default.
func brCkFromEditor(c api.BrToolCookie) mygo.Cookie {
	out := mygo.Cookie{
		Name: c.Name, Value: c.Value, Domain: strings.ToLower(c.Domain), Path: c.Path,
		Secure: c.Secure, HTTPOnly: c.HTTPOnly,
	}
	if out.Path == "" {
		out.Path = "/"
	}
	if c.ExpirationDate > 0 {
		sec, frac := math.Modf(c.ExpirationDate)
		out.Expires = time.Unix(int64(sec), int64(frac*1e9)).Truncate(time.Second)
	}
	switch c.SameSite {
	case "lax":
		out.SameSite = mygo.CookieSameSiteLax
	case "strict":
		out.SameSite = mygo.CookieSameSiteStrict
	case "no_restriction":
		if c.Secure {
			out.SameSite = mygo.CookieSameSiteNone
		}
	}
	return out
}

func brCkKey(domain, path, name string) string {
	if path == "" {
		path = "/"
	}
	return strings.TrimPrefix(strings.ToLower(domain), ".") + "\x00" + path + "\x00" + name
}

// brCkSyncOnClose is the sign-in window's 'closed' handler (UI thread):
// Google's window copies google.com's cookies, the others every cookie.
func (a *App) brCkSyncOnClose(key string) {
	signIn, tool := a.brCkStores()
	domain := ""
	if key == "google" {
		domain = "google.com"
	}
	go a.brCkSync(signIn, tool, domain)
}

// brCkSync copies signIn's cookies into the tool stores; per-cookie
// errors are skipped, as in main.ts. It returns how many it read.
func (a *App) brCkSync(signIn, tool brCkStore, domain string) int {
	if signIn == nil {
		return 0
	}
	cookies, err := signIn.List(mygo.CookieFilter{Domain: domain})
	if err != nil || len(cookies) == 0 {
		return 0
	}
	if tool != nil {
		for _, c := range cookies {
			_ = tool.Set(c)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if srv := a.brCkServer(ctx); srv != nil {
		out := make([]api.BrToolCookie, 0, len(cookies))
		for _, c := range cookies {
			out = append(out, brCkToEditor(c, false))
		}
		_, _ = srv.BrSetToolCookies(ctx, out)
	}
	return len(cookies)
}

// brCkRun runs one cookie action off the UI thread with the buttons
// disabled, then shows its status line.
func (a *App) brCkRun(st *webSearchState, fn func(signIn, tool brCkStore) (webSearchStatus, string)) {
	if st.busy {
		return
	}
	signIn, tool := a.brCkStores()
	st.busy = true
	st.status, st.message = webSearchIdle, ""
	go func() {
		status, msg := fn(signIn, tool)
		a.update(func() {
			st.busy = false
			a.webSearchShow(st, status, msg)
		})
	}()
}

// brCkExport is handleExportCookies: the tool partition's Xiaohongshu
// cookies to the clipboard as cookie-editor JSON.
func (a *App) brCkExport(st *webSearchState) {
	a.brCkRun(st, func(_, tool brCkStore) (webSearchStatus, string) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		out := []api.BrToolCookie{}
		seen := map[string]bool{}
		if tool != nil {
			cookies, err := tool.List(mygo.CookieFilter{Domain: brCkXhsDomain})
			if err != nil {
				return webSearchError, "Error: " + err.Error()
			}
			for _, c := range cookies {
				seen[brCkKey(c.Domain, c.Path, c.Name)] = true
				out = append(out, brCkToEditor(c, true))
			}
		}
		if srv := a.brCkServer(ctx); srv != nil {
			cookies, err := srv.BrToolCookies(ctx, brCkXhsDomain)
			if err != nil {
				return webSearchError, "Error: " + err.Error()
			}
			for _, c := range cookies {
				if seen[brCkKey(c.Domain, c.Path, c.Name)] {
					continue
				}
				if c.SameSite == "" || c.SameSite == "unspecified" {
					c.SameSite = "no_restriction"
				}
				c.StoreID = "0"
				out = append(out, c)
			}
		}
		b, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return webSearchError, "Error: " + err.Error()
		}
		if err := a.brCkWriteClipboard(string(b)); err != nil {
			return webSearchError, "Error: " + err.Error()
		}
		return webSearchSuccess, i18n.T("settings.webSearch.cookieExportSuccess", "Exported {{count}} cookies to clipboard", "count", len(out))
	})
}

// brCkImport is handleImportCookies with the clipboard's text (read on
// the UI thread by the caller): into the sign-in and tool stores.
func (a *App) brCkImport(st *webSearchState, text string) {
	if strings.TrimSpace(text) == "" {
		a.webSearchShow(st, webSearchError, i18n.T("settings.webSearch.cookieImportEmpty", "No cookies found in clipboard. Copy cookies from Cookie-Editor first."))
		return
	}
	a.brCkRun(st, func(signIn, tool brCkStore) (webSearchStatus, string) {
		var raw any
		if err := json.Unmarshal([]byte(text), &raw); err != nil {
			return webSearchError, "SyntaxError: " + err.Error()
		}
		items, ok := raw.([]any)
		if !ok {
			return webSearchError, "Error: Invalid cookie format: expected an array"
		}
		var valid []api.BrToolCookie
		for _, it := range items {
			m, _ := it.(map[string]any)
			if m == nil {
				continue
			}
			name, _ := m["name"].(string)
			domain, _ := m["domain"].(string)
			v, hasValue := m["value"]
			if name == "" || !hasValue || domain == "" {
				continue // main.ts skips these
			}
			var c api.BrToolCookie
			b, _ := json.Marshal(m)
			if json.Unmarshal(b, &c) != nil {
				continue
			}
			if s, isStr := v.(string); isStr {
				c.Value = s
			} else {
				c.Value = fmt.Sprint(v)
			}
			valid = append(valid, c)
		}
		// fx_cookies.go: the first failed set aborts, as main.ts's awaited loop.
		count, stop, firstErr := fxCkImportSet(signIn, tool, valid)
		if stop >= 0 {
			valid = valid[:stop] // what the tool partition holds (the server jar)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if srv := a.brCkServer(ctx); srv != nil && len(valid) > 0 {
			n, err := srv.BrSetToolCookies(ctx, valid)
			if err != nil {
				return webSearchError, "Error: " + err.Error()
			}
			if signIn == nil && tool == nil {
				count = n
			}
		} else if signIn == nil && tool == nil {
			return webSearchError, i18n.T("settings.webSearch.cookieImportError", "Failed to import cookies")
		}
		if firstErr != nil {
			return webSearchError, "Error: " + firstErr.Error()
		}
		return webSearchSuccess, i18n.T("settings.webSearch.cookieImportSuccess", "Imported {{count}} cookies successfully", "count", count)
	})
}

// brCkClear is handleClearCookies: Xiaohongshu's cookies out of every
// store; the count adds the sign-in and tool partitions like main.ts.
func (a *App) brCkClear(st *webSearchState) {
	a.brCkRun(st, func(signIn, tool brCkStore) (webSearchStatus, string) {
		clearOne := func(s brCkStore) (int, error) {
			cookies, err := s.List(mygo.CookieFilter{Domain: brCkXhsDomain})
			if err != nil {
				return 0, err
			}
			for _, c := range cookies {
				if err := s.Delete(c); err != nil {
					return 0, err
				}
			}
			return len(cookies), nil
		}
		total, toolN := 0, 0
		if signIn != nil {
			n, err := clearOne(signIn)
			if err != nil {
				return webSearchError, "Error: " + err.Error()
			}
			total += n
		}
		if tool != nil {
			n, err := clearOne(tool)
			if err != nil {
				return webSearchError, "Error: " + err.Error()
			}
			toolN = n
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if srv := a.brCkServer(ctx); srv != nil {
			n, err := srv.BrClearToolCookies(ctx, brCkXhsDomain)
			if err != nil {
				return webSearchError, "Error: " + err.Error()
			}
			toolN = max(toolN, n) // one partition, kept in two places
		} else if signIn == nil && tool == nil {
			return webSearchError, i18n.T("settings.webSearch.cookieClearError", "Failed to clear cookies")
		}
		total += toolN
		return webSearchSuccess, i18n.T("settings.webSearch.cookieClearSuccess", "Cleared {{count}} cookies", "count", total)
	})
}
