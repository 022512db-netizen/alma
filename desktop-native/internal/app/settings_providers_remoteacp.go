package app

import (
	"net/url"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const provDefaultRemoteACPCommand = "remote-acp"

var (
	provRemoteURLKeys   = []string{"REMOTE_ACP_URL", "AGY_ACP_URL", "ALMA_REMOTE_ACP_URL"}
	provRemoteTokenKeys = []string{"REMOTE_ACP_TOKEN", "AGY_ACP_TOKEN", "ALMA_REMOTE_ACP_TOKEN"}
)

// provIsBuiltinRemoteACPCommand 判断命令是否指向 Alma 内置远程 ACP 客户端。
func provIsBuiltinRemoteACPCommand(cmd string) bool {
	base := strings.ToLower(strings.TrimSpace(filepath.Base(strings.ReplaceAll(cmd, `\`, "/"))))
	for _, ext := range []string{".exe", ".cmd", ".ps1"} {
		base = strings.TrimSuffix(base, ext)
	}
	switch base {
	case "remote-acp", "alma-remote-acp", "agy-remote", "agy-remote-acp", "__alma_remote_acp__":
		return true
	default:
		return false
	}
}

// provNormalizeRemoteACPURL 规范化远程 ACP 地址，仅接受有效 http/https 根地址。
func provNormalizeRemoteACPURL(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	u.Scheme = scheme
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return strings.TrimRight(u.String(), "/"), true
}

// provCleanRemoteACPToken 清洗远程 ACP 令牌并过滤占位值。
func provCleanRemoteACPToken(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "acp-provider") {
		return ""
	}
	return s
}

// provRemoteACPURL 按后端一致优先级读取供应商的远程 ACP 地址。
func provRemoteACPURL(prov *api.ProvConfig) string {
	if prov == nil {
		return ""
	}
	for _, k := range provRemoteURLKeys {
		if v := strings.TrimSpace(prov.AcpEnv[k]); v != "" {
			return v
		}
	}
	return strings.TrimSpace(prov.BaseURL)
}

// provRemoteACPToken 按后端一致优先级读取供应商的远程 ACP API Key。
func provRemoteACPToken(prov *api.ProvConfig) string {
	if prov == nil {
		return ""
	}
	for _, k := range provRemoteTokenKeys {
		if v := provCleanRemoteACPToken(prov.AcpEnv[k]); v != "" {
			return v
		}
	}
	return provCleanRemoteACPToken(prov.APIKey)
}

// provIsRemoteACP 判断 ACP 供应商当前是否为远程接入配置，与后端判定保持一致。
func provIsRemoteACP(prov *api.ProvConfig) bool {
	if prov == nil {
		return false
	}
	if provIsBuiltinRemoteACPCommand(prov.AcpCommand) {
		return true
	}
	cmd := strings.TrimSpace(prov.AcpCommand)
	if cmd != "" && !isAgyACP(cmd) {
		return false
	}
	_, ok := provNormalizeRemoteACPURL(provRemoteACPURL(prov))
	return ok
}

// provStripAcpEnvKeys 拷贝并移除指定的 ACP 环境变量键，结果为空时返回 nil。
func provStripAcpEnvKeys(env map[string]string, keys ...string) map[string]string {
	if len(env) == 0 {
		return nil
	}
	drop := make(map[string]bool, len(keys))
	for _, k := range keys {
		drop[k] = true
	}
	out := make(map[string]string, len(env))
	for k, v := range env {
		if !drop[k] {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// provRemoteACPPatchURL 构造保存远程 ACP 地址的更新载荷，并清理冲突的旧 URL 环境变量。
func provRemoteACPPatchURL(prov *api.ProvConfig, rawURL string) (map[string]any, string, map[string]string, string) {
	trimmed := strings.TrimSpace(rawURL)
	if norm, ok := provNormalizeRemoteACPURL(trimmed); ok {
		trimmed = norm
	}
	var baseVal any = trimmed
	if trimmed == "" {
		baseVal = nil
	}
	patch := map[string]any{"baseURL": baseVal}

	nextEnv := prov.AcpEnv
	hadEnvKey := false
	for _, k := range provRemoteURLKeys {
		if _, ok := prov.AcpEnv[k]; ok {
			hadEnvKey = true
			break
		}
	}
	if hadEnvKey {
		nextEnv = provStripAcpEnvKeys(prov.AcpEnv, provRemoteURLKeys...)
		var envVal any = nextEnv
		if len(nextEnv) == 0 {
			envVal = nil
		}
		patch["acpEnv"] = envVal
	}

	nextCmd := prov.AcpCommand
	if !provIsBuiltinRemoteACPCommand(nextCmd) {
		nextCmd = provDefaultRemoteACPCommand
		patch["acpCommand"] = nextCmd
		patch["acpArgs"] = []string{}
	}
	return patch, trimmed, nextEnv, nextCmd
}

// provRemoteACPPatchToken 构造保存远程 ACP API Key 的更新载荷，并清理冲突的旧 Token 环境变量。
func provRemoteACPPatchToken(prov *api.ProvConfig, rawToken string) (map[string]any, string, map[string]string, string) {
	clean := provCleanRemoteACPToken(rawToken)
	storedKey := clean
	if storedKey == "" {
		storedKey = "acp-provider"
	}
	patch := map[string]any{"apiKey": storedKey}

	nextEnv := prov.AcpEnv
	hadEnvKey := false
	for _, k := range provRemoteTokenKeys {
		if _, ok := prov.AcpEnv[k]; ok {
			hadEnvKey = true
			break
		}
	}
	if hadEnvKey {
		nextEnv = provStripAcpEnvKeys(prov.AcpEnv, provRemoteTokenKeys...)
		var envVal any = nextEnv
		if len(nextEnv) == 0 {
			envVal = nil
		}
		patch["acpEnv"] = envVal
	}

	nextCmd := prov.AcpCommand
	if !provIsBuiltinRemoteACPCommand(nextCmd) {
		nextCmd = provDefaultRemoteACPCommand
		patch["acpCommand"] = nextCmd
		patch["acpArgs"] = []string{}
	}
	return patch, storedKey, nextEnv, nextCmd
}

// provRemoteACPCreateBody 构造新建远程 ACP 服务商的请求载荷。
func provRemoteACPCreateBody(name, rawURL, rawToken string) map[string]any {
	normURL, ok := provNormalizeRemoteACPURL(rawURL)
	if !ok {
		normURL = strings.TrimRight(strings.TrimSpace(rawURL), "/")
	}
	return map[string]any{
		"name":       strings.TrimSpace(name),
		"type":       "acp",
		"apiKey":     strings.TrimSpace(rawToken),
		"baseURL":    normURL,
		"models":     []string{},
		"enabled":    true,
		"acpCommand": provDefaultRemoteACPCommand,
		"acpArgs":    []string{},
	}
}

// provACPDetailIsRemote 返回自定义 ACP 详情页当前应显示的接入模式。
func (st *provState) provACPDetailIsRemote(prov *api.ProvConfig) bool {
	if prov == nil {
		return false
	}
	if v, ok := st.acpRemoteMode[prov.ID]; ok {
		return v
	}
	return provIsRemoteACP(prov)
}

// provACPModeBar 渲染「远程地址 / 本地命令」分段切换控件。
func provACPModeBar(c *ui.Context, p *theme.Palette, key string, remote bool) (bool, bool) {
	changed := false
	next := remote
	ui.Row(c.Key(key)).Padding(2).Gap(2).Radius(radiusMd).Background(p.Muted.Alpha(0.6)).Children(func() {
		item := func(k, label string, active bool) bool {
			b := ui.ButtonBase(c.Key(k)).Grow(1).Height(26).Padding(0, sgListItemPad).Radius(radiusSm).
				AlignItems(ui.Center).Justify(ui.Center).Label(label).Cursor(ui.CursorPointer)
			fg := p.MutedForeground
			if active {
				b.Background(p.Background)
				fg = p.Foreground
			} else if b.Hovered() {
				b.Background(p.Background.Alpha(0.45))
				fg = p.Foreground
			}
			b.Transition(colorFade(hoverDuration)).Children(func() {
				ui.Text(c, label).FontSize(textXs).FontWeight(500).LineHeight(lhXs).TextColor(fg)
			})
			return b.Clicked()
		}
		if item("remote", provT("settings.providersUi.acpModeRemote"), remote) && !remote {
			next, changed = true, true
		}
		if item("local", provT("settings.providersUi.acpModeLocal"), !remote) && remote {
			next, changed = false, true
		}
	})
	return next, changed
}

// provRemoteACPFields 渲染远程 ACP 地址与 API Key 两个直观输入框。
func (a *App) provRemoteACPFields(c *ui.Context, p *theme.Palette, st *provState, prov *api.ProvConfig) {
	id := prov.ID
	curURL := provRemoteACPURL(prov)
	curToken := provRemoteACPToken(prov)

	provField(c, p, "remote-url", provT("settings.providersUi.remoteAcpUrl"), func() {
		a.provDebounced(c, p, st, "acp-remote-url-"+id, curURL, provT("settings.providersUi.remoteAcpUrlPlaceholder"), false, func(v string) {
			patch, nextURL, nextEnv, nextCmd := provRemoteACPPatchURL(prov, v)
			a.provPatch(st, id, patch, func(x *api.ProvConfig) {
				x.BaseURL = nextURL
				x.AcpEnv = nextEnv
				x.AcpCommand = nextCmd
				if _, hasArgs := patch["acpArgs"]; hasArgs {
					x.AcpArgs = []string{}
				}
			}, nil)
		})
		provHintText(c, p, provT("settings.providersUi.remoteAcpUrlHint")).Margin(sgTight, 0, 0, 0)
	})

	provField(c, p, "remote-apikey", provT("settings.providersUi.apiKey"), func() {
		ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
			show := st.showKey[id]
			in := a.provDebounced(c, p, st, "acp-remote-key-"+id, curToken, provT("settings.providersUi.enterApiKeyPlaceholder"), !show, func(v string) {
				patch, nextKey, nextEnv, nextCmd := provRemoteACPPatchToken(prov, v)
				a.provPatch(st, id, patch, func(x *api.ProvConfig) {
					x.APIKey = nextKey
					x.AcpEnv = nextEnv
					x.AcpCommand = nextCmd
					if _, hasArgs := patch["acpArgs"]; hasArgs {
						x.AcpArgs = []string{}
					}
				}, nil)
			})
			in.Grow(1).MinWidth(0)
			ux23Reveal(c.Key("eye"), p, &show, 26)
			st.showKey[id] = show
		})
		provHintText(c, p, provT("settings.providersUi.remoteAcpApiKeyHint")).Margin(sgTight, 0, 0, 0)
	})
}
