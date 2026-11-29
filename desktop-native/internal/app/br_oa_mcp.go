package app

// MCP remote OAuth (window.mcpOAuth), natively: the add dialog's Authorize
// row (MCPAddServerDialog) and MCPOAuthBadge on installed remote servers.
//
// Electron's main process runs the MCP SDK's auth() (discovery, dynamic
// client registration, PKCE) and waits on the server's loopback
// /mcp/oauth/callback. The native app asks the alma-server to run that same
// flow (POST /api/mcp-servers/:id/oauth/start, server-patches/
// oauth-signin.patch), opens the authorization URL it gets back in the
// system browser, and polls the flow until the callback lands. The tokens
// are stored by the server (db.saveMCPOAuthToken), as in Electron.

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

var (
	// brOaMCPPoll is how often a pending flow is polled; brOaMCPWait caps
	// it (startOAuth's own timeout is 5 minutes).
	brOaMCPPoll = 500 * time.Millisecond
	brOaMCPWait = 6 * time.Minute
)

var errBrOaNoServer = errors.New("MCP OAuth needs a newer Alma server (oauth sign-in routes)")

// brOaMCPRun runs one authorization of server id against serverURL and
// returns its outcome (off the UI goroutine).
func brOaMCPRun(ctx context.Context, client *api.Client, id, serverURL string) error {
	f, err := client.BrOaMCPStart(ctx, id, serverURL)
	if api.BrOaMissing(err) {
		return errBrOaNoServer
	}
	if err != nil {
		return err
	}
	if f.Status == "redirect" && f.AuthURL != "" {
		brOaOpenBrowser(f.AuthURL)
		deadline := time.Now().Add(brOaMCPWait)
		for f.Status != "done" {
			if time.Now().After(deadline) {
				_ = client.BrOaMCPCancel(context.Background(), id)
				return errors.New("Authorization timed out")
			}
			select {
			case <-ctx.Done():
				_ = client.BrOaMCPCancel(context.Background(), id)
				return ctx.Err()
			case <-time.After(brOaMCPPoll):
			}
			if f, err = client.BrOaMCPFlowState(ctx, id); err != nil {
				if ctx.Err() != nil {
					continue
				}
				return err
			}
			if f.Status == "idle" {
				return errors.New("Authorization failed")
			}
		}
	}
	if !f.Success {
		if f.Error == "" {
			return errors.New("Authorization failed")
		}
		return errors.New(f.Error)
	}
	return nil
}

// ---- the add dialog ----

type brOaMCForm struct {
	url         string
	oauth       bool
	authorizing bool
	completed   bool
	gen         int
	cancel      context.CancelFunc
}

var brOaMCForms = map[*mcForm]*brOaMCForm{}

func brOaMCFormState(f *mcForm) *brOaMCForm {
	s := brOaMCForms[f]
	if s == nil {
		s = &brOaMCForm{url: f.url, oauth: f.oauth}
		brOaMCForms[f] = s
	}
	// Reset OAuth state when the URL changes or OAuth is turned off.
	if s.url != f.url || s.oauth != f.oauth {
		s.url, s.oauth = f.url, f.oauth
		s.completed, s.authorizing = false, false
		s.gen++
		if s.cancel != nil {
			s.cancel()
			s.cancel = nil
		}
	}
	return s
}

// brOaMCPCompleted is the add dialog's oauthCompleted, for mcValid.
func brOaMCPCompleted(f *mcForm) bool {
	s := brOaMCForms[f]
	return s != nil && s.completed && s.url == f.url && s.oauth == f.oauth
}

// brOaMCPAuthorize is the add dialog's handleAuthorize.
func (a *App) brOaMCPAuthorize(f *mcForm) {
	u := strings.TrimSpace(f.url)
	if u == "" || a.client == nil {
		return
	}
	s := brOaMCFormState(f)
	if s.cancel != nil {
		s.cancel()
	}
	s.authorizing, f.err = true, ""
	s.gen++
	gen := s.gen
	ctx, cancel := context.WithCancel(a.ctx)
	s.cancel = cancel
	client := a.client
	go func() {
		err := brOaMCPRun(ctx, client, "pending:"+u, u)
		a.update(func() {
			if s.gen != gen {
				return
			}
			s.authorizing, s.cancel = false, nil
			if err != nil {
				f.err = err.Error()
				if f.err == "" {
					f.err = g4T("settings.mcp.oauth.error", "Auth Error")
				}
				return
			}
			s.completed, f.err = true, ""
		})
	}()
}

// brOaMCPAddRow is the Authorize row under the Requires OAuth toggle.
func (a *App) brOaMCPAddRow(c *ui.Context, p *theme.Palette, f *mcForm) {
	s := brOaMCFormState(f)
	if !f.oauth {
		return
	}
	T := g4T
	ui.Row(c.Key("br-oa-mc-auth")).Margin(sgStep6, 0, 0, 0).Padding(sgStep8).Radius(8.125).Border(1, p.Border).Background(p.Background).
		Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(sgStep6).Children(func() {
		if s.completed {
			ui.Row(c).Gap(sgStep6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, brOaICircleCheck).Size(14, 14).TextColor(spEmerald600)
				g4Text(c, T("settings.mcp.oauth.authorized", "Authorized"), textXs, 13, 500, spEmerald600)
			})
		} else {
			g4Xs(c, T("settings.mcp.oauth.notAuthorizedYet", "Not authorized yet"), p.MutedForeground)
		}
		v, icon, label := btnPrimary, brOaIShield, T("settings.mcp.oauth.authorize", "Authorize")
		switch {
		case s.authorizing:
			icon, label = brOaILoaderCircle, T("settings.mcp.oauth.authorizing", "Authorizing...")
		case s.completed:
			v, label = btnOutline, T("settings.mcp.oauth.reauthorize", "Re-authorize")
		}
		if brOaSmallBtn(c.Key("go"), p, v, icon, s.authorizing, label, strings.TrimSpace(f.url) == "" || s.authorizing, 22.75).Clicked() {
			a.brOaMCPAuthorize(f)
		}
	})
}

// brOaSmallBtn is Button size=sm with a text-xs label at height h.
func brOaSmallBtn(c *ui.Context, p *theme.Palette, v btnVariant, icon *ui.SVG, spin bool, label string, disabled bool, h float32) ui.Element {
	b := ui.ButtonBase(c).Height(h).Padding(0, sgStep6).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).Gap(sgStep4).
		Label(label).Disabled(disabled).Shrink(0)
	hov := b.Hovered() && !disabled
	fg := p.Foreground
	switch v {
	case btnPrimary:
		bg := p.Primary
		if hov {
			bg = p.Primary.Alpha(0.9)
		}
		b.Background(bg).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
		fg = p.PrimaryForeground
	default:
		outlineSurface(b, p)
	}
	// m3: disabled:opacity-50 is Disabled's own half alpha (mygo ownAlpha); an Opacity here dimmed it twice
	b.Transition(colorFade(hoverDuration))
	return b.Children(func() {
		if icon != nil {
			if spin {
				provSpinner(c, b, icon, 9.75, fg)
			} else {
				ui.Icon(c, icon).Size(9.75, 9.75).Shrink(0).TextColor(fg)
			}
		}
		g4Text(c, label, textXs, 13, 500, fg).MaxLines(1)
	})
}

// ---- MCPOAuthBadge ----

type brOaMCBadge struct {
	loading     bool
	status      *api.BrOaMCPStatus
	authorizing bool
	err         string
	missing     bool
}

type brOaMCKey struct {
	st *mcState
	id string
}

var brOaMCBadges = map[brOaMCKey]*brOaMCBadge{}

var brOaAuthHeaders = map[string]bool{"authorization": true, "x-api-key": true, "api-key": true, "x-auth-token": true}

// brOaStaticAuth is hasStaticAuthHeader.
func brOaStaticAuth(h map[string]string) bool {
	for k, v := range h {
		if brOaAuthHeaders[strings.ToLower(strings.TrimSpace(k))] && strings.TrimSpace(v) != "" && !strings.Contains(v, "${") {
			return true
		}
	}
	return false
}

func (a *App) brOaMCStatus(b *brOaMCBadge, id string) {
	if a.client == nil {
		b.loading = false
		return
	}
	client, ctx := a.client, a.ctx
	go func() {
		s, err := client.BrOaMCPStatus(ctx, id)
		a.update(func() {
			b.loading = false
			if err != nil {
				if api.BrOaMissing(err) {
					b.missing = true
					return
				}
				b.err = err.Error()
				return
			}
			b.status = &s
		})
	}()
}

// brOaMCStart is useMCPOAuth's startAuth.
func (a *App) brOaMCStart(b *brOaMCBadge, id, serverURL string) {
	if a.client == nil || serverURL == "" || b.authorizing {
		return
	}
	b.authorizing, b.err = true, ""
	client, ctx := a.client, a.ctx
	go func() {
		err := brOaMCPRun(ctx, client, id, serverURL)
		a.update(func() {
			b.authorizing = false
			if err != nil {
				b.err = err.Error()
				return
			}
			a.brOaMCStatus(b, id)
		})
	}()
}

// brOaMCPBadge is MCPOAuthBadge, beside an installed remote server's name.
func (a *App) brOaMCPBadge(c *ui.Context, p *theme.Palette, st *mcState, s api.MCServer) {
	if !s.Config.IsRemote() || s.Config.URL == "" {
		return
	}
	k := brOaMCKey{st, s.ID}
	b := brOaMCBadges[k]
	if b == nil {
		b = &brOaMCBadge{loading: true}
		brOaMCBadges[k] = b
		a.brOaMCStatus(b, s.ID)
	}
	if b.missing {
		return
	}
	authed := b.status != nil && b.status.IsAuthorized
	if brOaStaticAuth(s.Config.Headers) && !authed {
		return
	}
	T := g4T
	c = c.Key("br-oa-badge")
	switch {
	case b.loading:
		o := mcOutline(p, T("settings.mcp.oauth.checking", "Checking..."), brOaILoaderCircle, 12)
		o.fg, o.spin = p.MutedForeground, true
		mcBadge(c, o)
	case b.authorizing:
		o := mcSecondary(p, T("settings.mcp.oauth.authorizing", "Authorizing..."), brOaILoaderCircle, 12)
		o.spin = true
		mcBadge(c, o)
	case b.err != "":
		ui.Row(c).Gap(sgChipGap).AlignItems(ui.Center).Children(func() {
			mcBadge(c, mcB{fg: ui.Hex("#ffffff"), bg: p.Destructive, label: T("settings.mcp.oauth.error", "Auth Error"), icon: brOaIShieldX, isz: 12}).Tooltip(b.err)
			if brOaSmallBtn(c.Key("retry"), p, btnOutline, brOaILogIn, false, T("settings.mcp.oauth.retry", "Retry"), false, 19.5).Clicked() {
				a.brOaMCStart(b, s.ID, s.Config.URL)
			}
		})
	case authed && !b.status.NeedsReauth:
		tip := T("settings.mcp.oauth.authorizedHint", "OAuth authorization is active")
		if b.status.ExpiresAt > 0 {
			when := fxSysDateTime(time.UnixMilli(int64(b.status.ExpiresAt)).Local())
			tip += "\n" + T("settings.mcp.oauth.expiresAt", "Expires: {{date}}", "date", when)
		}
		if b.status.Scope != "" {
			tip += "\n" + T("settings.mcp.oauth.scope", "Scope") + ": " + b.status.Scope
		}
		mcBadge(c, mcGreen(p, T("settings.mcp.oauth.authorized", "Authorized"), brOaIShieldCheck)).Tooltip(tip)
	case b.status != nil && b.status.NeedsReauth:
		ui.Row(c).Gap(sgChipGap).AlignItems(ui.Center).Children(func() {
			mcBadge(c, mcB{fg: brOaAmber600.Alpha(0.8), border: brOaAmber600.Alpha(0.3), label: T("settings.mcp.oauth.needsReauth", "Needs Re-auth"), icon: brOaIShieldAlert, isz: 12}).
				Tooltip(T("settings.mcp.oauth.needsReauthHint", "OAuth token expired or invalid"))
			if brOaSmallBtn(c.Key("reauth"), p, btnOutline, brOaILogIn, false, T("settings.mcp.oauth.reauthorize", "Re-authorize"), false, 19.5).Clicked() {
				a.brOaMCStart(b, s.ID, s.Config.URL)
			}
		})
	default:
		if brOaSmallBtn(c.Key("authorize"), p, btnOutline, brOaIShield, false, T("settings.mcp.oauth.authorize", "Authorize"), false, 19.5).Clicked() {
			a.brOaMCStart(b, s.ID, s.Config.URL)
		}
	}
}
