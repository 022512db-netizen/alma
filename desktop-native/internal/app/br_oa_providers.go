package app

// GithubCopilotSettings and ClaudeSubscriptionSettings, natively.
//
// Electron runs both sign-ins in its main process (copilot-service.ts,
// claude-subscription-service.ts) behind window.copilot and
// window.claudeSubscription. The native app runs the OAuth HTTP itself (the
// GitHub device flow, the Claude PKCE code exchange) and hands the
// resulting tokens to the alma-server, which stores them exactly where
// Electron's services do (server-patches/oauth-signin.patch adds the
// routes). A server without those routes keeps the old read-only card.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func brOaEnv(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// The OAuth endpoints, overridable (ALMA_BR_OA_* or the vars) so tests
// run against a fake server.
var (
	brOaGitHubDeviceURL = brOaEnv("ALMA_BR_OA_GITHUB_DEVICE_URL", "https://github.com/login/device/code")
	brOaGitHubTokenURL  = brOaEnv("ALMA_BR_OA_GITHUB_TOKEN_URL", "https://github.com/login/oauth/access_token")
	brOaGitHubUserURL   = brOaEnv("ALMA_BR_OA_GITHUB_USER_URL", "https://api.github.com/user")
	brOaCopilotClientID = "Iv1.b507a08c87ecfe98"

	brOaClaudeAuthorizeURL = brOaEnv("ALMA_BR_OA_CLAUDE_AUTHORIZE_URL", "https://claude.ai/oauth/authorize")
	brOaClaudeTokenURL     = brOaEnv("ALMA_BR_OA_CLAUDE_TOKEN_URL", "https://platform.claude.com/v1/oauth/token")
	brOaClaudeRedirectURI  = "https://console.anthropic.com/oauth/code/callback"
	brOaClaudeClientID     = "9d1c250a-e61b-44d9-88ed-5944d1962f5e"
	brOaClaudeScope        = "org:create_api_key user:profile user:inference"
	// claude-subscription-service's CLI_VERSION_FLOOR; Electron raises it to
	// an installed Claude Code's version when that is newer.
	brOaClaudeUA = "claude-cli/2.1.280 (external, cli)"

	// getCopilotToken's polling: the first wait, the cap, the attempts.
	brOaCopilotPollDelay = 5 * time.Second
	brOaCopilotPollMax   = 16 * time.Second
	brOaCopilotPollTries = 12

	brOaHTTP = &http.Client{Timeout: 30 * time.Second}

	// brOaOpenBrowser opens an authorization page (shell.openExternal).
	brOaOpenBrowser = openExternal
	// brOaFetchModels is the parent's fetchProviderModels after a sign-in.
	brOaFetchModels = func(a *App, st *provState, id string) { a.provFetchModels(st, id) }
	// brOaClaudeExtras is getUserProfile + getQuota.
	brOaClaudeExtras = func(ctx context.Context, c *api.Client) (string, *api.BrOaClaudeQuota) {
		email, _ := c.BrOaClaudeProfile(ctx)
		q, err := c.BrOaClaudeQuotaGet(ctx)
		if err != nil {
			return email, nil
		}
		return email, &q
	}
)

// ---- state ----

type brOaCop struct {
	checking   bool
	capMissing bool
	authed     bool
	accounts   []api.BrOaCopilotAccount
	linked     *api.BrOaCopilotAccount
	picker     bool
	step       string // "" | getting_code | waiting_auth | getting_token | error
	deviceCode string
	userCode   string
	verifyURI  string
	copied     bool
	copiedSeq  int
	err        string
	cancel     context.CancelFunc
	gen        int
}

type brOaCl struct {
	checking     bool
	capMissing   bool
	authed       bool
	step         string // idle | waiting_for_code | submitting | success | error
	code         string
	verifier     string
	err          string
	email        string
	quota        *api.BrOaClaudeQuota
	loadingQuota bool
	quotaFor     bool
	focus        bool
}

type brOaKey struct {
	st *provState
	id string
}

// Per provider card; the card's component remounts (fresh state) when
// another provider is opened, as the TSX's does.
var (
	brOaCops    = map[brOaKey]*brOaCop{}
	brOaCls     = map[brOaKey]*brOaCl{}
	brOaShowing = map[*provState]string{}
)

// brOaProviderAuth replaces provOAuthStub for the copilot and
// claude-subscription types.
func (a *App) brOaProviderAuth(c *ui.Context, p *theme.Palette, st *provState, prov *api.ProvConfig, typ string) {
	k := brOaKey{st, prov.ID}
	if brOaShowing[st] != prov.ID {
		brOaShowing[st] = prov.ID
		if s := brOaCops[k]; s != nil && s.cancel != nil {
			s.cancel()
		}
		delete(brOaCops, k)
		delete(brOaCls, k)
	}
	if typ == "copilot" {
		s := brOaCops[k]
		if s == nil {
			s = &brOaCop{checking: true}
			brOaCops[k] = s
			a.brOaCopCheck(st, s, prov.ID, prov.APIKey != "", prov.CopilotAccountID)
		}
		if s.capMissing {
			a.brOaLegacy(c, p, st, prov, typ)
			return
		}
		a.brOaCopView(c.Key("br-oa-cop"), p, st, s, prov)
		return
	}
	s := brOaCls[k]
	if s == nil {
		s = &brOaCl{checking: true, step: "idle"}
		brOaCls[k] = s
		a.brOaClCheck(st, s, prov.ID, prov.APIKey != "")
	}
	if s.capMissing {
		a.brOaLegacy(c, p, st, prov, typ)
		return
	}
	a.brOaClView(c.Key("br-oa-cl"), p, st, s, prov)
}

// brOaLegacy is the old card, for a server without the sign-in routes.
func (a *App) brOaLegacy(c *ui.Context, p *theme.Palette, st *provState, prov *api.ProvConfig, typ string) {
	ui.Column(c.Key("br-oa-legacy")).Gap(sgIconX).Children(func() {
		a.provOAuthStub(c, p, st, prov, typ)
		provHintText(c, p, "Signing in needs a newer Alma server (oauth sign-in routes).")
	})
}

// ---- shared widgets ----

var (
	brOaRed600   = ui.Hex("#e7000b")
	brOaRed400   = ui.Hex("#ff6467")
	brOaOrange   = ui.Hex("#ff6900")
	brOaOrange4  = ui.Hex("#ff8904")
	brOaOrange6  = ui.Hex("#f54900")
	brOaYellow   = ui.Hex("#f0b100")
	brOaRed500   = ui.Hex("#fb2c36")
	brOaEmerald5 = ui.Hex("#00bc7d")
	brOaGreen600 = ui.Hex("#00a63e")
	brOaEmerald4 = ui.Hex("#00d492")
	brOaAmber600 = ui.Hex("#e17100")
)

// brOaBtn is Button with a leading icon at height h (h-9 = 29.25, sm =
// 26), full-width when full.
func brOaBtn(c *ui.Context, p *theme.Palette, v btnVariant, icon *ui.SVG, spin bool, label string, disabled bool, h float32, full bool) ui.Element {
	b := ui.ButtonBase(c).Height(h).Padding(0, sgStackY).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).Gap(sgIconX).
		Label(label).Disabled(disabled).Shrink(0)
	if h < 29 {
		b.Padding(0, sgListItemPad)
	}
	if full {
		b.Grow(1)
	}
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
	case btnOutline, btnOutlineSm:
		outlineSurface(b, p)
	case btnGhost:
		if hov {
			b.Background(p.Muted.Alpha(0.5))
		}
	}
	// m3: disabled:opacity-50 is Disabled's own half alpha (mygo ownAlpha); an Opacity here dimmed it twice
	b.Transition(colorFade(hoverDuration))
	return b.Children(func() {
		if icon != nil {
			if spin {
				provSpinner(c, b, icon, 13, fg)
			} else {
				ui.Icon(c, icon).Size(13, 13).Shrink(0).TextColor(fg)
			}
		}
		if label != "" {
			ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(fg).MaxLines(1)
		}
	})
}

// brOaFullRow lays one full-width button out.
func brOaFullRow(c *ui.Context, fn func()) {
	ui.Row(c).Children(fn)
}

// brOaBox is "rounded-lg border p-4" (+ bg-muted/30 when muted).
func brOaBox(c *ui.Context, p *theme.Palette, muted bool, gap float32, fn func()) ui.Element {
	b := ui.Column(c).Padding(sgStackY).Gap(gap).Radius(swCardRadius).Border(1, p.Border)
	if muted {
		b.Background(p.Muted.Alpha(0.3)).Border(1, p.Border.Alpha(0.5))
	}
	return b.Children(fn)
}

// brOaInfo is the "rounded-lg border p-4 bg-muted/30" intro card.
func brOaInfo(c *ui.Context, p *theme.Palette, icon *ui.SVG, iconCol ui.Color, title, desc string) {
	ui.Column(c.Key("info")).Padding(sgStackY).Radius(swCardRadius).Border(1, p.Border).Background(p.Muted.Alpha(0.3)).Children(func() {
		ui.Row(c).Gap(sgCardListGap).AlignItems(ui.Start).Children(func() {
			ui.Icon(c, icon).Size(16.25, 16.25).TextColor(iconCol).Margin(sgChipPadY, 0, 0, 0).Shrink(0)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, title).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).Wrap()
				ui.Text(c, desc).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Wrap().Margin(sgTextY, 0, 0, 0)
			})
		})
	})
}

// brOaErrBox is the red error panel.
func brOaErrBox(c *ui.Context, p *theme.Palette, msg string) {
	border, bg, fg := ui.Hex("#ffc9c9"), ui.Hex("#fef2f2"), brOaRed600
	if p.Dark {
		border, bg, fg = ui.Hex("#9f0712"), ui.Hex("#460809").Alpha(0.3), brOaRed400
	}
	ui.Column(c.Key("err")).Padding(sgStackY).Radius(swCardRadius).Border(1, border).Background(bg).Children(func() {
		ui.Text(c, msg).FontSize(textSm).LineHeight(lhSm).TextColor(fg).Wrap()
	})
}

// brOaLoading is a centered spinner + text line.
func brOaLoading(c *ui.Context, p *theme.Palette, key, text string, big bool) {
	py, sz, fs, lh := float32(13), float32(16.25), float32(textSm), float32(lhSm)
	if big {
		py, sz, fs = 26, 19.5, 13
		lh = 19.5 / 13
	}
	r := ui.Row(c.Key(key)).Padding(py, 0).Justify(ui.Center).AlignItems(ui.Center)
	r.Children(func() {
		provSpinner(c, r, brOaILoaderCircle, sz, p.MutedForeground)
		ui.Text(c, text).FontSize(fs).LineHeight(lh).TextColor(p.MutedForeground).Margin(0, 0, 0, sgIconX)
	})
}

// brOaAvatar is Avatar: the GitHub image, with its User fallback.
func brOaAvatar(c *ui.Context, p *theme.Palette, size float32, url string) {
	if a2Avatar(c, url, size) { // a2_avatar.go
		return
	}
	ui.Box(c).Size(size, size).Radius(999).Background(p.Muted).Justify(ui.Center).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Icon(c, brOaIUser).Size(size/2, size/2).TextColor(p.Foreground)
	})
}

// brOaAuthedBadge is the secondary "Authenticated" badge with its check.
func brOaAuthedBadge(c *ui.Context, p *theme.Palette, s string) {
	chk := spEmerald600
	if p.Dark {
		chk = brOaEmerald4
	}
	ui.Row(c).Padding(sgChipPadY, sgInlineX).Radius(999).AlignItems(ui.Center).Gap(sgTextY).Background(p.Secondary).Shrink(0).Children(func() {
		ui.Icon(c, brOaICheck).Size(9.75, 9.75).TextColor(chk)
		g4Text(c, s, textXs, 13, 500, p.SecondaryFg).MaxLines(1)
	})
}

// ---- GitHub Copilot ----

func brOaCopT(key, fallback string, args ...any) string {
	return i18n.T("settings.copilot."+key, fallback, args...)
}

// brOaCopLinked is the parent's onAuthSuccess(accountId).
func (a *App) brOaCopLinked(st *provState, id, account string) {
	a.provPatch(st, id, map[string]any{"apiKey": "copilot-oauth-token", "copilotAccountId": account},
		func(x *api.ProvConfig) { x.APIKey, x.CopilotAccountID = "copilot-oauth-token", account }, nil)
	brOaFetchModels(a, st, id)
}

// brOaCopLogout is the parent's onLogout.
func (a *App) brOaCopLogout(st *provState, id string) {
	a.provPatch(st, id, map[string]any{"apiKey": "", "copilotAccountId": nil},
		func(x *api.ProvConfig) { x.APIKey, x.CopilotAccountID = "", "" }, nil)
}

func (a *App) brOaCopCheck(st *provState, s *brOaCop, id string, initial bool, linkedID string) {
	if a.client == nil {
		s.checking = false
		return
	}
	client, ctx := a.client, a.ctx
	go func() {
		authed, accs, err := client.BrOaCopilotAccounts(ctx)
		a.update(func() {
			s.checking = false
			if api.BrOaMissing(err) {
				s.capMissing = true
				return
			}
			if err != nil {
				return
			}
			s.authed = authed
			if !authed {
				return
			}
			s.accounts = accs
			if linkedID != "" {
				for i := range accs {
					if accs[i].ID == linkedID {
						acc := accs[i]
						s.linked = &acc
					}
				}
				if !initial {
					a.brOaCopLinked(st, id, linkedID)
				}
			} else if len(accs) > 0 {
				acc := accs[0]
				s.linked = &acc
				if !initial {
					a.brOaCopLinked(st, id, acc.ID)
				}
			}
		})
	}()
}

func (a *App) brOaCopReload(s *brOaCop, then func([]api.BrOaCopilotAccount)) {
	if a.client == nil {
		return
	}
	client, ctx := a.client, a.ctx
	go func() {
		_, accs, err := client.BrOaCopilotAccounts(ctx)
		a.update(func() {
			if err == nil {
				s.accounts = accs
			}
			if then != nil {
				then(s.accounts)
			}
		})
	}()
}

type brOaDeviceCode struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

func brOaGitHubPost(ctx context.Context, u string, body any, out any) error {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("accept", "application/json")
	req.Header.Set("content-type", "application/json")
	req.Header.Set("editor-version", "vscode/1.104.1")
	req.Header.Set("editor-plugin-version", "copilot-chat/0.26.7")
	req.Header.Set("user-agent", "GitHubCopilotChat/0.26.7")
	resp, err := brOaHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%s: %d", u, resp.StatusCode)
	}
	return json.Unmarshal(data, out)
}

// brOaCopDeviceCode is copilotService.getAuthMessage.
func brOaCopDeviceCode(ctx context.Context) (brOaDeviceCode, error) {
	var d brOaDeviceCode
	err := brOaGitHubPost(ctx, brOaGitHubDeviceURL, map[string]any{"client_id": brOaCopilotClientID, "scope": "read:user"}, &d)
	if err == nil && d.DeviceCode == "" {
		err = errors.New(brOaCopT("failedGetDeviceCode", "Failed to get device code"))
	}
	return d, err
}

// brOaCopPoll is copilotService.getCopilotToken: up to 12 attempts, each
// after a wait that starts at 5s and doubles (to 16s) while pending.
func brOaCopPoll(ctx context.Context, deviceCode string) (string, error) {
	delay := brOaCopilotPollDelay
	for i := 0; i < brOaCopilotPollTries; i++ {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(delay):
		}
		var r struct {
			AccessToken string `json:"access_token"`
			Error       string `json:"error"`
			Desc        string `json:"error_description"`
		}
		if err := brOaGitHubPost(ctx, brOaGitHubTokenURL, map[string]any{
			"client_id":   brOaCopilotClientID,
			"device_code": deviceCode,
			"grant_type":  "urn:ietf:params:oauth:grant-type:device_code",
		}, &r); err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			continue
		}
		if r.AccessToken != "" {
			return r.AccessToken, nil
		}
		switch r.Error {
		case "authorization_pending", "slow_down":
			delay = min(delay*2, brOaCopilotPollMax)
			continue
		case "expired_token":
			return "", errors.New("Authorization request expired. Please try again.")
		case "access_denied":
			return "", errors.New("Authorization was denied by the user.")
		case "":
			continue
		}
		d := r.Desc
		if d == "" {
			d = r.Error
		}
		return "", errors.New("Authorization error: " + d)
	}
	return "", errors.New("Authorization timed out. Please try again.")
}

// brOaCopUser is copilotService's GitHub user lookup.
func brOaCopUser(ctx context.Context, token string) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, brOaGitHubUserURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("authorization", "token "+token)
	req.Header.Set("accept", "application/json")
	req.Header.Set("user-agent", "GitHubCopilotChat/0.26.7")
	resp, err := brOaHTTP.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return "", "", fmt.Errorf("GitHub user: %d", resp.StatusCode)
	}
	var u struct {
		Login     string `json:"login"`
		AvatarURL string `json:"avatar_url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&u); err != nil {
		return "", "", err
	}
	return u.Login, u.AvatarURL, nil
}

// brOaCopStart is handleStartAddAccount.
func (a *App) brOaCopStart(s *brOaCop) {
	if s.cancel != nil {
		s.cancel()
	}
	s.step, s.err, s.picker = "getting_code", "", false
	s.gen++
	gen := s.gen
	ctx, cancel := context.WithCancel(a.ctx)
	s.cancel = cancel
	go func() {
		d, err := brOaCopDeviceCode(ctx)
		a.update(func() {
			if s.gen != gen {
				return
			}
			if err != nil {
				s.err = err.Error()
				if s.err == "" {
					s.err = brOaCopT("failedStartAuth", "Failed to start authentication")
				}
				s.step = "error"
				return
			}
			s.deviceCode, s.userCode, s.verifyURI = d.DeviceCode, d.UserCode, d.VerificationURI
			s.step = "waiting_auth"
		})
	}()
}

// brOaCopComplete is handleCompleteAuth.
func (a *App) brOaCopComplete(st *provState, s *brOaCop, id string) {
	if s.deviceCode == "" || a.client == nil {
		return
	}
	s.step, s.err = "getting_token", ""
	s.gen++
	gen := s.gen
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	s.cancel = cancel
	client, dc := a.client, s.deviceCode
	go func() {
		var acc api.BrOaCopilotAccount
		token, err := brOaCopPoll(ctx, dc)
		if err == nil {
			var login, avatar string
			login, avatar, err = brOaCopUser(ctx, token)
			if err == nil {
				acc, err = client.BrOaCopilotSave(ctx, token, login, avatar)
				if err == nil && acc.ID == "" {
					err = errors.New(brOaCopT("failedSaveToken", "Failed to save token"))
				}
			}
		}
		a.update(func() {
			if s.gen != gen {
				return
			}
			if err != nil {
				s.err = err.Error()
				s.step = "error"
				return
			}
			s.linked, s.authed, s.step = &acc, true, ""
			a.brOaCopReload(s, nil)
			a.brOaCopLinked(st, id, acc.ID)
		})
	}()
}

// brOaCopCancel is handleCancelAddAccount (it also stops the polling).
func (s *brOaCop) brOaCopCancel() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.gen++
	s.step, s.err, s.deviceCode, s.userCode, s.verifyURI = "", "", "", "", ""
}

func (a *App) brOaCopPick(st *provState, s *brOaCop, id string, acc api.BrOaCopilotAccount) {
	s.linked, s.authed, s.picker = &acc, true, false
	s.brOaCopCancel()
	a.brOaCopLinked(st, id, acc.ID)
}

func (a *App) brOaCopDoLogout(st *provState, s *brOaCop, id string) {
	s.authed, s.linked = false, nil
	s.brOaCopCancel()
	a.brOaCopLogout(st, id)
}

func (a *App) brOaCopRemove(st *provState, s *brOaCop, id, accID string) {
	if a.client == nil {
		return
	}
	client, ctx := a.client, a.ctx
	go func() {
		err := client.BrOaCopilotRemove(ctx, accID)
		a.update(func() {
			if err != nil {
				return
			}
			a.brOaCopReload(s, func(remaining []api.BrOaCopilotAccount) {
				if s.linked == nil || s.linked.ID != accID {
					return
				}
				if len(remaining) > 0 {
					acc := remaining[0]
					s.linked = &acc
					a.brOaCopLinked(st, id, acc.ID)
				} else {
					a.brOaCopDoLogout(st, s, id)
				}
			})
		})
	}()
}

// brOaCopFlow is renderOAuthFlow.
func (a *App) brOaCopFlow(c *ui.Context, p *theme.Palette, st *provState, s *brOaCop, id string) {
	if s.step == "" {
		return
	}
	ui.Column(c.Key("flow")).Gap(sgStackY).Children(func() {
		ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
			t := brOaCopT("connectAccount", "Connect GitHub account")
			if s.authed {
				t = brOaCopT("addAnotherAccount", "Add another GitHub account")
			}
			ui.Text(c, t).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
			if brOaBtn(c.Key("cancel-x"), p, btnGhost, brOaIX, false, "", false, 26, false).Label(i18n.T("common.cancel", "Cancel")).Clicked() {
				s.brOaCopCancel()
			}
		})
		switch s.step {
		case "getting_code":
			brOaLoading(c, p, "getting", brOaCopT("gettingCode", "Getting authorization code..."), false)
		case "waiting_auth":
			ui.Column(c.Key("steps")).Gap(sgStackY).Children(func() {
				brOaBox(c.Key("s1"), p, false, 9.75, func() {
					brOaStepHead(c, p, brOaCopT("step1", "Step 1: Copy this code"), brOaCopT("requiredBadge", "Required"))
					ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Grow(1).Padding(sgListItemPad, sgStackY).Radius(8.125).Background(p.Muted).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
							// tracking-widest: 0.1em between the glyphs.
							ui.Row(c.Key("code")).Gap(sgChipPadY).Label(s.userCode).Children(func() {
								for i, r := range s.userCode {
									ui.Text(c.Key(i), string(r)).Font(theme.FontMono).FontSize(14.625).FontWeight(700).LineHeight(19.5 / 14.625).TextColor(p.Foreground)
								}
							})
						})
						icon, col := brOaICopy, p.Foreground
						if s.copied {
							icon, col = brOaICheck, brOaGreen600
						}
						b := ui.ButtonBase(c.Key("copy")).Size(29.25, 29.25).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).Label(brOaCopT("copyCode", "Copy code"))
						outlineSurface(b, p)
						b.Transition(colorFade(hoverDuration)).Children(func() {
							ui.Icon(c, icon).Size(13, 13).TextColor(col)
						})
						if b.Clicked() {
							c.WriteClipboard(s.userCode)
							s.copied = true
							s.copiedSeq++
							seq := s.copiedSeq
							go func() {
								time.Sleep(2 * time.Second)
								a.update(func() {
									if s.copiedSeq == seq {
										s.copied = false
									}
								})
							}()
						}
					})
				})
				brOaBox(c.Key("s2"), p, false, 9.75, func() {
					brOaStepHead(c, p, brOaCopT("step2", "Step 2: Open GitHub & paste the code"), brOaCopT("requiredBadge", "Required"))
					brOaFullRow(c, func() {
						if brOaBtn(c.Key("open"), p, btnOutline, brOaIExternalLink, false, brOaCopT("openVerificationPage", "Open GitHub Verification Page"), false, 29.25, true).Clicked() && s.verifyURI != "" {
							brOaOpenBrowser(s.verifyURI)
						}
					})
				})
				brOaBox(c.Key("s3"), p, false, 9.75, func() {
					brOaStepHead(c, p, brOaCopT("step3", "Step 3: Click here after authorizing"), brOaCopT("finalStepBadge", "Final step"))
					brOaFullRow(c, func() {
						if brOaBtn(c.Key("done"), p, btnPrimary, nil, false, brOaCopT("authorizedButton", "I've Authorized on GitHub"), false, 29.25, true).Clicked() {
							a.brOaCopComplete(st, s, id)
						}
					})
				})
			})
		case "getting_token":
			brOaLoading(c, p, "token", brOaCopT("completingAuth", "Completing authorization..."), false)
		case "error":
			ui.Column(c.Key("error")).Gap(sgCardListGap).Children(func() {
				msg := s.err
				if msg == "" {
					msg = brOaCopT("authError", "Authentication failed")
				}
				brOaErrBox(c, p, msg)
				ui.Row(c).Gap(sgIconX).Children(func() {
					if brOaBtn(c.Key("retry"), p, btnOutline, nil, false, brOaCopT("tryAgain", "Try Again"), false, 29.25, true).Clicked() {
						a.brOaCopStart(s)
					}
					if brOaBtn(c.Key("cancel"), p, btnOutline, nil, false, i18n.T("common.cancel", "Cancel"), false, 29.25, true).Clicked() {
						s.brOaCopCancel()
					}
				})
			})
		}
	})
}

func brOaStepHead(c *ui.Context, p *theme.Palette, title, badge string) {
	ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(sgIconX).Children(func() {
		ui.Text(c, title).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).Shrink(1)
		provOutlineBadge(c, p, badge)
	})
}

func (a *App) brOaCopAccountRow(c *ui.Context, p *theme.Palette, acc api.BrOaCopilotAccount, active, picker bool, onPick, onRemove func()) {
	row := ui.ButtonBase(c).Padding(sgListItemPad).Gap(sgCardListGap).Radius(8.125).AlignItems(ui.Center).Label("@" + acc.Username)
	hov := row.Hovered()
	switch {
	case picker && active:
		row.Border(1, p.Primary.Alpha(0.5)).Background(p.Primary.Alpha(0.05))
	case hov:
		row.Border(1, p.Border.Alpha(0.5)).Background(p.Muted.Alpha(0.5))
	default:
		row.Border(1, p.Border.Alpha(0.5))
	}
	row.Transition(colorFade(hoverDuration)).Children(func() {
		brOaAvatar(c, p, 26, acc.Avatar)
		ui.Text(c, "@"+acc.Username).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).Grow(1).Shrink(1).MinWidth(0).MaxLines(1).Ellipsis("…")
		if picker {
			if active {
				provBadge(c, p, brOaCopT("active", "Active"), false)
			}
			rb := ui.ButtonBase(c.Key("rm")).Height(22.75).Padding(0, sgIconX).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).Label(brOaCopT("removeAccount", "Remove account"))
			col := p.MutedForeground
			if rb.Hovered() {
				col = p.Destructive
				rb.Background(p.Muted.Alpha(0.5))
			}
			rb.Children(func() { ui.Icon(c, brOaILogOut).Size(9.75, 9.75).TextColor(col) })
			if rb.Clicked() {
				onRemove()
				return
			}
		} else {
			brOaBtn(c.Key("use"), p, btnOutline, nil, false, brOaCopT("use", "Use"), false, 26, false)
		}
	})
	if row.Clicked() {
		onPick()
	}
}

func (a *App) brOaCopView(c *ui.Context, p *theme.Palette, st *provState, s *brOaCop, prov *api.ProvConfig) {
	id := prov.ID
	if s.checking {
		brOaLoading(c, p, "checking", brOaCopT("checkingAuth", "Checking authentication status..."), true)
		return
	}
	if s.authed && s.linked != nil {
		ui.Column(c.Key("authed")).Gap(sgStackY).Children(func() {
			brOaBox(c.Key("card"), p, true, 9.75, func() {
				ui.Row(c).Gap(sgCardListGap).AlignItems(ui.Center).Children(func() {
					brOaAvatar(c, p, 32.5, s.linked.Avatar)
					ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						brOaAuthedBadge(c, p, brOaCopT("authenticated", "Authenticated"))
						ui.Text(c, brOaCopT("signedInAs", "Signed in as @{{username}}", "username", s.linked.Username)).FontSize(textSm).LineHeight(lhSm).
							TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…").Margin(sgTextY, 0, 0, 0)
					})
				})
				ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
					if len(s.accounts) > 1 && brOaBtn(c.Key("switch"), p, btnOutline, brOaIUsers, false, brOaCopT("switch", "Switch"), false, 26, false).Clicked() {
						s.picker = !s.picker
					}
					if s.step == "" && brOaBtn(c.Key("add"), p, btnOutline, brOaIPlus, false, brOaCopT("addAccount", "Add Account"), false, 26, false).Clicked() {
						a.brOaCopStart(s)
					}
					if brOaBtn(c.Key("disconnect"), p, btnOutline, brOaILogOut, false, brOaCopT("disconnect", "Disconnect"), false, 26, false).Clicked() {
						a.brOaCopDoLogout(st, s, id)
					}
				})
			})
			if s.picker {
				brOaBox(c.Key("picker"), p, false, 9.75, func() {
					ui.Text(c, brOaCopT("switchAccount", "Switch account")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
					ui.Column(c).Gap(sgIconX).Children(func() {
						for _, acc := range s.accounts {
							acc := acc
							a.brOaCopAccountRow(c.Key("acc-"+acc.ID), p, acc, s.linked.ID == acc.ID, true,
								func() { a.brOaCopPick(st, s, id, acc) },
								func() { a.brOaCopRemove(st, s, id, acc.ID) })
						}
					})
				})
			}
			a.brOaCopFlow(c, p, st, s, id)
			foot := brOaCopT("connectedFooter", "Your GitHub Copilot subscription is connected.")
			if len(s.accounts) > 1 {
				foot += " " + brOaCopT("accountsAvailable", "{{count}} accounts available.", "count", len(s.accounts))
			}
			ui.Text(c.Key("foot"), foot).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Wrap()
		})
		return
	}
	ui.Column(c.Key("unauthed")).Gap(sgStackY).Children(func() {
		brOaInfo(c, p, brOaIGithub, p.MutedForeground, brOaCopT("authTitle", "Sign in with GitHub"), brOaCopT("authDesc", ""))
		if len(s.accounts) > 0 && s.step == "" {
			brOaBox(c.Key("existing"), p, false, 9.75, func() {
				ui.Text(c, brOaCopT("useExistingAccount", "Use an existing account")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
				ui.Column(c).Gap(sgIconX).Children(func() {
					for _, acc := range s.accounts {
						acc := acc
						a.brOaCopAccountRow(c.Key("acc-"+acc.ID), p, acc, false, false, func() { a.brOaCopPick(st, s, id, acc) }, nil)
					}
				})
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Grow(1).Height(1).Background(p.Border)
					ui.Text(c, strings.ToUpper(brOaCopT("or", "or"))).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Margin(0, sgIconX)
					ui.Box(c).Grow(1).Height(1).Background(p.Border)
				})
			})
		}
		if s.step != "" {
			a.brOaCopFlow(c, p, st, s, id)
			return
		}
		label := brOaCopT("connectAccountTitle", "Connect GitHub Account")
		if len(s.accounts) > 0 {
			label = brOaCopT("connectAnotherAccountTitle", "Connect Another Account")
		}
		brOaFullRow(c, func() {
			if brOaBtn(c.Key("connect"), p, btnPrimary, brOaIGithub, false, label, false, 29.25, true).Clicked() {
				a.brOaCopStart(s)
			}
		})
	})
}

// ---- Claude Subscription ----

func brOaClT(key, fallback string, args ...any) string {
	return i18n.T("settings.claudeSubscription."+key, fallback, args...)
}

func (a *App) brOaClLinked(st *provState, id string) {
	a.provPatch(st, id, map[string]any{"apiKey": "claude-subscription-oauth-token"},
		func(x *api.ProvConfig) { x.APIKey = "claude-subscription-oauth-token" }, nil)
	brOaFetchModels(a, st, id)
}

func (a *App) brOaClCheck(st *provState, s *brOaCl, id string, initial bool) {
	if a.client == nil {
		s.checking = false
		return
	}
	client, ctx := a.client, a.ctx
	go func() {
		authed, valid, err := client.BrOaClaudeStatus(ctx)
		a.update(func() {
			s.checking = false
			if api.BrOaMissing(err) {
				s.capMissing = true
				return
			}
			if err != nil {
				return
			}
			// The route already tried refreshTokens on an expired token.
			s.authed = authed && valid
			if s.authed {
				s.step = "success"
				if !initial {
					a.brOaClLinked(st, id)
				}
			}
		})
	}()
}

func (a *App) brOaClFetchExtras(s *brOaCl) {
	if a.client == nil || s.loadingQuota {
		return
	}
	s.loadingQuota = true
	client, ctx := a.client, a.ctx
	go func() {
		email, q := brOaClaudeExtras(ctx, client)
		a.update(func() {
			s.loadingQuota = false
			if email != "" {
				s.email = email
			}
			if q != nil {
				s.quota = q
			}
		})
	}()
}

func brOaB64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// brOaClAuthorizeURL is startAuthorization's URL (state = verifier).
func brOaClAuthorizeURL(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	q := []string{
		"code=true",
		"client_id=" + url.QueryEscape(brOaClaudeClientID),
		"response_type=code",
		"redirect_uri=" + url.QueryEscape(brOaClaudeRedirectURI),
		"scope=" + url.QueryEscape(brOaClaudeScope),
		"code_challenge=" + brOaB64(sum[:]),
		"code_challenge_method=S256",
		"state=" + verifier,
	}
	return brOaClaudeAuthorizeURL + "?" + strings.Join(q, "&")
}

// brOaClStart is handleStartAuth: a fresh verifier, the browser opened.
func (a *App) brOaClStart(s *brOaCl) {
	s.step, s.err, s.code = "waiting_for_code", "", ""
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		s.err, s.step = brOaClT("failedStartAuth", "Failed to start authorization"), "error"
		return
	}
	s.verifier = brOaB64(buf[:])
	s.focus = true
	brOaOpenBrowser(brOaClAuthorizeURL(s.verifier))
}

// brOaClExchange is exchangeCodeForTokens.
func brOaClExchange(ctx context.Context, full, verifier string) (api.BrOaClaudeTokens, error) {
	var t api.BrOaClaudeTokens
	code, state, _ := strings.Cut(full, "#")
	if state == "" {
		state = verifier
	}
	if i := strings.IndexByte(state, '#'); i >= 0 {
		state = state[:i]
	}
	b, _ := json.Marshal(map[string]any{
		"code": code, "state": state, "grant_type": "authorization_code",
		"client_id": brOaClaudeClientID, "redirect_uri": brOaClaudeRedirectURI, "code_verifier": verifier,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, brOaClaudeTokenURL, bytes.NewReader(b))
	if err != nil {
		return t, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", brOaClaudeUA)
	resp, err := brOaHTTP.Do(req)
	if err != nil {
		return t, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return t, fmt.Errorf("Failed to exchange code for tokens: %d", resp.StatusCode)
	}
	var d struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
		TokenType    string `json:"token_type"`
		Scope        string `json:"scope"`
		Account      struct {
			UUID string `json:"uuid"`
		} `json:"account"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&d); err != nil {
		return t, err
	}
	if d.AccessToken == "" {
		return t, errors.New(brOaClT("failedGetTokens", "Failed to get tokens"))
	}
	return api.BrOaClaudeTokens{
		AccessToken: d.AccessToken, RefreshToken: d.RefreshToken, ExpiresIn: d.ExpiresIn,
		ExpiresAt: time.Now().UnixMilli() + d.ExpiresIn*1000, TokenType: d.TokenType,
		Scope: d.Scope, AccountUUID: d.Account.UUID,
	}, nil
}

// brOaClSubmit is handleSubmitCode.
func (a *App) brOaClSubmit(st *provState, s *brOaCl, id string) {
	code := strings.TrimSpace(s.code)
	if code == "" || a.client == nil || s.step == "submitting" {
		return
	}
	s.step, s.err = "submitting", ""
	client, ctx, verifier := a.client, a.ctx, s.verifier
	go func() {
		var err error
		if verifier == "" {
			err = errors.New("No code verifier available. Please start authorization first.")
		} else {
			var t api.BrOaClaudeTokens
			t, err = brOaClExchange(ctx, code, verifier)
			if err == nil {
				err = client.BrOaClaudeSave(ctx, t)
			}
		}
		a.update(func() {
			if s.step != "submitting" {
				return // cancelled meanwhile
			}
			if err != nil {
				s.err = err.Error()
				if s.err == "" {
					s.err = brOaClT("failedCompleteAuth", "Failed to complete authorization")
				}
				s.step = "error"
				return
			}
			s.authed, s.step, s.code, s.verifier = true, "success", "", ""
			s.quotaFor = false
			a.brOaClLinked(st, id)
		})
	}()
}

func (a *App) brOaClLogout(st *provState, s *brOaCl, id string) {
	if a.client == nil {
		return
	}
	client, ctx := a.client, a.ctx
	go func() {
		err := client.BrOaClaudeLogout(ctx)
		a.update(func() {
			if err != nil {
				return
			}
			s.authed, s.step, s.email, s.quota, s.quotaFor = false, "idle", "", nil, false
			a.provPatch(st, id, map[string]any{"apiKey": ""}, func(x *api.ProvConfig) { x.APIKey = "" }, nil)
		})
	}()
}

// brOaResetTime is formatResetTime.
func brOaResetTime(iso string, now time.Time) string {
	if iso == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339Nano, iso)
	if err != nil {
		return iso
	}
	t, now = t.Local(), now.Local()
	ts := fxSysTime(t) // fx_locale.go: the system locale, as `undefined`
	y, m, d := t.Date()
	ny, nm, nd := now.Date()
	ty, tm, td := now.AddDate(0, 0, 1).Date()
	switch {
	case y == ny && m == nm && d == nd:
		return ts
	case y == ty && m == tm && d == td:
		return brOaClT("tomorrowAt", "tomorrow {{time}}", "time", ts)
	}
	return fxSysMonthDay(t) + ", " + ts
}

func brOaQuotaColor(used float64) ui.Color {
	switch {
	case used >= 90:
		return brOaRed500
	case used >= 70:
		return brOaYellow
	}
	return brOaEmerald5
}

func brOaPct(v float64) string {
	if v == float64(int64(v)) {
		return fmt.Sprintf("%d%%", int64(v))
	}
	return fmt.Sprintf("%g%%", v)
}

func (a *App) brOaClView(c *ui.Context, p *theme.Palette, st *provState, s *brOaCl, prov *api.ProvConfig) {
	id := prov.ID
	if s.checking {
		brOaLoading(c, p, "checking", brOaClT("checkingAuth", "Checking authentication status..."), true)
		return
	}
	if s.authed && s.step == "success" {
		if !s.quotaFor {
			s.quotaFor = true
			a.brOaClFetchExtras(s)
		}
		ui.Column(c.Key("authed")).Gap(sgStackY).Children(func() {
			ui.Row(c.Key("card")).Padding(sgStackY).Gap(sgStackY).AlignItems(ui.Center).Radius(swCardRadius).
				Border(1, p.Border.Alpha(0.5)).Background(p.Muted.Alpha(0.3)).Children(func() {
				ui.Row(c).Gap(sgCardListGap).AlignItems(ui.Center).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					ui.Box(c).Size(32.5, 32.5).Radius(999).Shrink(0).Justify(ui.Center).AlignItems(ui.Center).
						Gradient(brOaOrange4, brOaOrange6, 135).Children(func() {
						ui.Icon(c, brOaISparkles).Size(16.25, 16.25).TextColor(ui.Hex("#ffffff"))
					})
					ui.Column(c).Shrink(1).MinWidth(0).Children(func() {
						ui.Row(c).Children(func() { brOaAuthedBadge(c, p, brOaClT("authenticated", "Authenticated")) })
						who := s.email
						if who == "" {
							who = brOaClT("connectedFallback", "Claude Pro/Max subscription connected")
						}
						ui.Text(c, who).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…").Margin(sgTextY, 0, 0, 0)
					})
				})
				if brOaBtn(c.Key("logout"), p, btnOutline, brOaILogOut, false, brOaClT("logout", "Logout"), false, 26, false).Clicked() {
					a.brOaClLogout(st, s, id)
				}
			})
			brOaBox(c.Key("quota"), p, false, 9.75, func() {
				ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
					ui.Text(c, brOaClT("usageQuota", "Usage Quota")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
					rb := ui.ButtonBase(c.Key("refresh")).Size(22.75, 22.75).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).
						Label(i18n.T("common.refresh", "Refresh")).Disabled(s.loadingQuota)
					if rb.Hovered() && !s.loadingQuota {
						rb.Background(p.Muted.Alpha(0.5))
					}
					if s.loadingQuota {
						rb.Opacity(0.5)
					}
					rb.Children(func() {
						if s.loadingQuota {
							provSpinner(c, rb, brOaIRefreshCw, 11.375, p.Foreground)
						} else {
							ui.Icon(c, brOaIRefreshCw).Size(11.375, 11.375).TextColor(p.Foreground)
						}
					})
					if rb.Clicked() {
						a.brOaClFetchExtras(s)
					}
				})
				q := s.quota
				switch {
				case s.loadingQuota && q == nil:
					r := ui.Row(c.Key("qload")).Padding(sgIconX, 0).Gap(sgIconX).AlignItems(ui.Center)
					r.Children(func() {
						provSpinner(c, r, brOaILoaderCircle, 13, p.MutedForeground)
						ui.Text(c, brOaClT("loadingQuota", "Loading quota...")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
					})
				case q != nil && (q.FiveHour != nil || q.SevenDay != nil):
					ui.Column(c.Key("rows")).Gap(sgCardListGap).Children(func() {
						rows := []struct {
							label string
							w     *api.BrOaClaudeQuotaWindow
						}{
							{brOaClT("fiveHour", "5-hour"), q.FiveHour},
							{brOaClT("sevenDay", "7-day"), q.SevenDay},
							{brOaClT("opusSevenDay", "Opus 7-day"), q.SevenDayOpus},
							{brOaClT("sonnetSevenDay", "Sonnet 7-day"), q.SevenDaySonnet},
						}
						for i, r := range rows {
							if r.w == nil {
								continue
							}
							w := r.w
							ui.Column(c.Key(fmt.Sprint("q", i))).Gap(sgTight).Children(func() {
								ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
									ui.Text(c, r.label).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
									ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
										ui.Text(c, brOaPct(w.Utilization)).FontSize(textXs).FontWeight(500).LineHeight(lhXs).TextColor(p.Foreground)
										if w.ResetsAt != "" {
											ui.Text(c, brOaClT("resetsAt", "resets {{time}}", "time", brOaResetTime(w.ResetsAt, time.Now()))).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
										}
									})
								})
								frac := float32(max(0, min(100, w.Utilization)) / 100)
								ui.Row(c).Height(6.5).Radius(999).Background(p.Primary.Alpha(0.2)).Clip().Children(func() {
									ui.Box(c).Height(6.5).Grow(frac).Background(brOaQuotaColor(w.Utilization))
									ui.Box(c).Height(6.5).Grow(1 - frac)
								})
							})
						}
					})
				default:
					ui.Text(c.Key("qfail"), brOaClT("quotaLoadFailed", "Unable to load quota information")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Padding(sgTextY, 0)
				}
			})
		})
		return
	}
	ui.Column(c.Key("flow")).Gap(sgStackY).Children(func() {
		brOaInfo(c, p, brOaISparkles, brOaOrange, brOaClT("authTitle", "Sign in with Claude"), brOaClT("authDesc", ""))
		switch s.step {
		case "idle":
			brOaFullRow(c, func() {
				if brOaBtn(c.Key("connect"), p, btnPrimary, brOaISparkles, false, brOaClT("connectButton", "Connect Claude Pro/Max"), false, 29.25, true).Clicked() {
					a.brOaClStart(s)
				}
			})
		case "waiting_for_code", "submitting":
			sub := s.step == "submitting"
			ui.Column(c.Key("code")).Gap(sgStackY).Children(func() {
				brOaBox(c.Key("box"), p, false, 9.75, func() {
					brOaStepHead(c, p, brOaClT("enterCode", "Enter Authorization Code"), brOaClT("stepBadge", "Step 2 of 2"))
					ui.Text(c, brOaClT("enterCodeDesc", "")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Wrap()
					ui.Row(c).Gap(sgIconX).Children(func() {
						in := provInput(c.Key("code-in"), p, &s.code, brOaClT("codePlaceholder", "Paste authorization code here...")).Grow(1).Shrink(1).MinWidth(0)
						if s.focus {
							s.focus = false
							in.AutoFocus()
						}
						if sub {
							in.Opacity(0.5).Disabled(true) // disabled={step === 'submitting'}
						}
						if in.Submitted() && strings.TrimSpace(s.code) != "" {
							a.brOaClSubmit(st, s, prov.ID)
						}
						var icon *ui.SVG
						label := i18n.T("common.submit", "Submit")
						if sub {
							icon, label = brOaILoaderCircle, ""
						}
						if brOaBtn(c.Key("submit"), p, btnPrimary, icon, sub, label, strings.TrimSpace(s.code) == "" || sub, 29.25, false).Label(i18n.T("common.submit", "Submit")).Clicked() {
							a.brOaClSubmit(st, s, prov.ID)
						}
					})
				})
				brOaFullRow(c, func() {
					if brOaBtn(c.Key("cancel"), p, btnGhost, brOaIX, false, i18n.T("common.cancel", "Cancel"), sub, 29.25, true).Clicked() {
						s.step, s.code, s.verifier, s.err = "idle", "", "", ""
					}
				})
			})
		case "error":
			ui.Column(c.Key("error")).Gap(sgCardListGap).Children(func() {
				msg := s.err
				if msg == "" {
					msg = brOaClT("authError", "Authentication failed")
				}
				brOaErrBox(c, p, msg)
				brOaFullRow(c, func() {
					if brOaBtn(c.Key("retry"), p, btnOutline, nil, false, brOaClT("tryAgain", "Try Again"), false, 29.25, true).Clicked() {
						s.step, s.err, s.code, s.verifier = "idle", "", "", ""
					}
				})
			})
		}
	})
}
