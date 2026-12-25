package remoteacp

import (
	"net/url"
	"strconv"
	"strings"
)

// InternalCommand 标识进程内直接由 Alma 托管的远程 ACP 伪命令。
const InternalCommand = "__alma_remote_acp__"

// 序列化远程 ACP 配置使用的标准环境变量名。
const (
	EnvURL           = "ALMA_REMOTE_ACP_URL"
	EnvToken         = "ALMA_REMOTE_ACP_TOKEN"
	EnvBridge        = "ALMA_REMOTE_ACP_BRIDGE"
	EnvAllowExec     = "ALMA_REMOTE_ACP_ALLOW_EXEC"
	EnvMachine       = "ALMA_REMOTE_ACP_MACHINE"
	EnvShell         = "ALMA_REMOTE_ACP_SHELL"
	EnvAutoApprove   = "ALMA_REMOTE_ACP_AUTO_APPROVE"
	EnvCoalesceMS    = "ALMA_REMOTE_ACP_COALESCE_MS"
	EnvFixedRoot     = "ALMA_REMOTE_ACP_FIXED_ROOT"
	EnvTargetMachine = "ALMA_REMOTE_ACP_TARGET_MACHINE"
	EnvProtocol      = "ALMA_REMOTE_ACP_PROTOCOL"
	EnvDefaultModel  = "ALMA_REMOTE_ACP_MODEL"
	EnvDefaultEffort = "ALMA_REMOTE_ACP_EFFORT"
	EnvRequireModel  = "ALMA_REMOTE_ACP_REQUIRE_MODEL"
)

const (
	defaultProtocol   = "agy-http-sse"
	defaultShell      = "auto"
	defaultCoalesceMS = 120
)

// Config 保存远程 ACP 客户端与内置本地工作区桥接所需的全部运行配置。
type Config struct {
	BaseURL              string
	Token                string
	Protocol             string
	BridgeEnabled        bool
	AllowExec            bool
	MachineName          string
	Shell                string
	AutoApprove          bool
	CoalesceMS           int
	FixedRoot            string
	TargetMachine        string
	DefaultModel         string
	DefaultEffort        string
	RequireModel         bool
	NativeActivity       bool
	AlmaAPIURL           string
	AlmaThreadID         string
	AlmaMessageID        string
	AlmaParentToolCallID string
	AlmaWorkspacePath    string
}

func defaultConfig() *Config {
	return &Config{
		Protocol:      defaultProtocol,
		BridgeEnabled: true,
		AllowExec:     true,
		Shell:         defaultShell,
		AutoApprove:   true,
		CoalesceMS:    defaultCoalesceMS,
	}
}

func normalizeCommandName(cmd string) string {
	s := strings.TrimSpace(cmd)
	if s == "" {
		return ""
	}
	if idx := strings.LastIndexAny(s, `/\`); idx >= 0 {
		s = s[idx+1:]
	}
	s = strings.ToLower(s)
	for _, ext := range []string{".exe", ".cmd", ".ps1"} {
		if strings.HasSuffix(s, ext) {
			s = strings.TrimSuffix(s, ext)
			break
		}
	}
	return s
}

// IsBuiltinRemoteCommand 判断命令名是否指向内置远程 ACP 客户端。
func IsBuiltinRemoteCommand(cmd string) bool {
	switch normalizeCommandName(cmd) {
	case "remote-acp", "alma-remote-acp", "agy-remote", "agy-remote-acp", InternalCommand:
		return true
	default:
		return false
	}
}

func isLegacyAgyCommand(cmd string) bool {
	switch normalizeCommandName(cmd) {
	case "agy", "agy-acp":
		return true
	default:
		return false
	}
}

func normalizeBaseURL(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	if u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	u.Scheme = scheme
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return strings.TrimRight(u.String(), "/"), true
}

func cleanToken(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" || strings.EqualFold(t, "acp-provider") {
		return ""
	}
	return t
}

func parseBoolFlag(raw string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func isTruthy(raw string) bool {
	return parseBoolFlag(raw, false)
}

func parseNonNegInt(raw string, fallback int) int {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fallback
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 {
		return fallback
	}
	return v
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func lookupMap(m map[string]string, keys ...string) (string, bool) {
	if len(m) == 0 {
		return "", false
	}
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s := strings.TrimSpace(v); s != "" {
				return s, true
			}
		}
	}
	return "", false
}

func applyArgsToConfig(cfg *Config, args []string) {
	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		if arg == "" {
			continue
		}
		name, val, hasEq := strings.Cut(arg, "=")
		nextVal := func() string {
			if hasEq {
				return strings.TrimSpace(val)
			}
			if i+1 < len(args) {
				i++
				return strings.TrimSpace(args[i])
			}
			return ""
		}
		switch name {
		case "--no-bridge":
			cfg.BridgeEnabled = false
		case "--no-exec":
			cfg.AllowExec = false
		case "--no-auto-approve":
			cfg.AutoApprove = false
		case "--shell":
			if v := nextVal(); v != "" {
				cfg.Shell = v
			}
		case "--bridge-name":
			if v := nextVal(); v != "" {
				cfg.MachineName = v
			}
		case "--bridge-root":
			if v := nextVal(); v != "" {
				cfg.FixedRoot = v
			}
		case "--target-machine":
			if v := nextVal(); v != "" {
				cfg.TargetMachine = v
			}
		case "--model":
			if v := nextVal(); v != "" {
				cfg.DefaultModel = v
			}
		case "--effort", "--thought":
			if v := nextVal(); v != "" {
				cfg.DefaultEffort = strings.ToLower(v)
			}
		}
	}
}

// ResolveProviderConfig 根据 Provider 参数与环境变量解析内置远程 ACP 配置。
func ResolveProviderConfig(acpCommand string, acpArgs []string, baseURL, apiKey string, acpEnv map[string]string) (*Config, bool) {
	cmdTrim := strings.TrimSpace(acpCommand)
	if cmdTrim != "" && !IsBuiltinRemoteCommand(cmdTrim) && !isLegacyAgyCommand(cmdTrim) {
		return nil, false
	}

	rawURL := ""
	for _, k := range []string{"REMOTE_ACP_URL", "AGY_ACP_URL", EnvURL} {
		if v := strings.TrimSpace(acpEnv[k]); v != "" {
			rawURL = v
			break
		}
	}
	if rawURL == "" {
		rawURL = strings.TrimSpace(baseURL)
	}
	normURL, ok := normalizeBaseURL(rawURL)
	if !ok {
		return nil, false
	}

	token := ""
	for _, k := range []string{"REMOTE_ACP_TOKEN", "AGY_ACP_TOKEN", EnvToken} {
		if t := cleanToken(acpEnv[k]); t != "" {
			token = t
			break
		}
	}
	if token == "" {
		token = cleanToken(apiKey)
	}
	if token == "" {
		return nil, false
	}

	cfg := defaultConfig()
	cfg.BaseURL = normURL
	cfg.Token = token
	applyArgsToConfig(cfg, acpArgs)

	if v, ok := lookupMap(acpEnv, EnvProtocol, "REMOTE_ACP_PROTOCOL"); ok {
		cfg.Protocol = v
	}
	if v, ok := lookupMap(acpEnv, EnvBridge, "REMOTE_ACP_BRIDGE"); ok {
		cfg.BridgeEnabled = parseBoolFlag(v, cfg.BridgeEnabled)
	} else if v, ok := lookupMap(acpEnv, "AGY_ACP_NO_BRIDGE"); ok && isTruthy(v) {
		cfg.BridgeEnabled = false
	}
	if v, ok := lookupMap(acpEnv, EnvAllowExec, "REMOTE_ACP_ALLOW_EXEC"); ok {
		cfg.AllowExec = parseBoolFlag(v, cfg.AllowExec)
	} else if v, ok := lookupMap(acpEnv, "AGY_BRIDGE_NO_EXEC"); ok && isTruthy(v) {
		cfg.AllowExec = false
	}
	if v, ok := lookupMap(acpEnv, EnvMachine, "REMOTE_ACP_MACHINE", "AGY_BRIDGE_NAME"); ok {
		cfg.MachineName = v
	}
	if v, ok := lookupMap(acpEnv, EnvShell, "REMOTE_ACP_SHELL", "AGY_BRIDGE_SHELL"); ok {
		cfg.Shell = v
	}
	if v, ok := lookupMap(acpEnv, EnvAutoApprove, "REMOTE_ACP_AUTO_APPROVE"); ok {
		cfg.AutoApprove = parseBoolFlag(v, cfg.AutoApprove)
	}
	if v, ok := lookupMap(acpEnv, EnvCoalesceMS, "REMOTE_ACP_COALESCE_MS", "AGY_STREAM_COALESCE_MS"); ok {
		cfg.CoalesceMS = parseNonNegInt(v, cfg.CoalesceMS)
	}
	if v, ok := lookupMap(acpEnv, EnvFixedRoot, "REMOTE_ACP_FIXED_ROOT", "AGY_BRIDGE_ROOT"); ok {
		cfg.FixedRoot = v
	}
	if v, ok := lookupMap(acpEnv, EnvTargetMachine, "REMOTE_ACP_TARGET_MACHINE", "AGY_TARGET_MACHINE"); ok {
		cfg.TargetMachine = v
	}
	if v, ok := lookupMap(acpEnv, EnvDefaultModel, "REMOTE_ACP_MODEL", "AGY_ACP_MODEL"); ok {
		cfg.DefaultModel = v
	}
	if v, ok := lookupMap(acpEnv, EnvDefaultEffort, "REMOTE_ACP_EFFORT", "AGY_ACP_EFFORT"); ok {
		cfg.DefaultEffort = strings.ToLower(v)
	}
	if v, ok := lookupMap(acpEnv, EnvRequireModel, "REMOTE_ACP_REQUIRE_MODEL"); ok {
		cfg.RequireModel = parseBoolFlag(v, cfg.RequireModel)
	}
	return cfg, true
}

func boolEnvStr(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func strPtr(s string) *string {
	return &s
}

// ConfigToEnv 将规范化配置序列化为 ALMA_REMOTE_ACP_* 环境变量映射。
func ConfigToEnv(cfg *Config) map[string]*string {
	if cfg == nil {
		return nil
	}
	protocol := firstNonEmpty(cfg.Protocol, defaultProtocol)
	shell := firstNonEmpty(cfg.Shell, defaultShell)
	coalesce := cfg.CoalesceMS
	if coalesce < 0 {
		coalesce = 0
	}
	out := map[string]*string{
		EnvURL:          strPtr(strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")),
		EnvToken:        strPtr(strings.TrimSpace(cfg.Token)),
		EnvProtocol:     strPtr(protocol),
		EnvBridge:       strPtr(boolEnvStr(cfg.BridgeEnabled)),
		EnvAllowExec:    strPtr(boolEnvStr(cfg.AllowExec)),
		EnvShell:        strPtr(shell),
		EnvAutoApprove:  strPtr(boolEnvStr(cfg.AutoApprove)),
		EnvCoalesceMS:   strPtr(strconv.Itoa(coalesce)),
		EnvRequireModel: strPtr(boolEnvStr(cfg.RequireModel)),
	}
	if s := strings.TrimSpace(cfg.MachineName); s != "" {
		out[EnvMachine] = strPtr(s)
	}
	if s := strings.TrimSpace(cfg.FixedRoot); s != "" {
		out[EnvFixedRoot] = strPtr(s)
	}
	if s := strings.TrimSpace(cfg.TargetMachine); s != "" {
		out[EnvTargetMachine] = strPtr(s)
	}
	if s := strings.TrimSpace(cfg.DefaultModel); s != "" {
		out[EnvDefaultModel] = strPtr(s)
	}
	if s := strings.ToLower(strings.TrimSpace(cfg.DefaultEffort)); s != "" {
		out[EnvDefaultEffort] = strPtr(s)
	}
	return out
}

func envLookup(env []string, keys ...string) (string, bool) {
	for _, want := range keys {
		for i := len(env) - 1; i >= 0; i-- {
			k, v, ok := strings.Cut(env[i], "=")
			if !ok {
				continue
			}
			if k == want {
				if s := strings.TrimSpace(v); s != "" {
					return s, true
				}
			}
		}
		for i := len(env) - 1; i >= 0; i-- {
			k, v, ok := strings.Cut(env[i], "=")
			if !ok {
				continue
			}
			if strings.EqualFold(k, want) {
				if s := strings.TrimSpace(v); s != "" {
					return s, true
				}
			}
		}
	}
	return "", false
}

func normalizeLocalAPIURL(raw, portRaw string) string {
	s := strings.TrimRight(strings.TrimSpace(raw), "/")
	if s != "" {
		return s
	}
	p := strings.TrimSpace(portRaw)
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
		return strings.TrimRight(p, "/")
	}
	if n, err := strconv.Atoi(p); err == nil && n > 0 && n <= 65535 {
		return "http://127.0.0.1:" + strconv.Itoa(n)
	}
	return ""
}

// ResolveConfigFromEnv 从进程环境变量列表解析远程 ACP 与 Alma 上下文配置。
func ResolveConfigFromEnv(env []string) (*Config, bool) {
	rawURL, _ := envLookup(env, EnvURL, "REMOTE_ACP_URL", "AGY_ACP_URL")
	normURL, ok := normalizeBaseURL(rawURL)
	if !ok {
		return nil, false
	}

	token := ""
	for _, k := range []string{EnvToken, "REMOTE_ACP_TOKEN", "AGY_ACP_TOKEN"} {
		if v, exists := envLookup(env, k); exists {
			if t := cleanToken(v); t != "" {
				token = t
				break
			}
		}
	}
	if token == "" {
		return nil, false
	}

	cfg := defaultConfig()
	cfg.BaseURL = normURL
	cfg.Token = token

	if v, ok := envLookup(env, EnvProtocol, "REMOTE_ACP_PROTOCOL"); ok {
		cfg.Protocol = v
	}
	if v, ok := envLookup(env, EnvBridge, "REMOTE_ACP_BRIDGE"); ok {
		cfg.BridgeEnabled = parseBoolFlag(v, cfg.BridgeEnabled)
	} else if v, ok := envLookup(env, "AGY_ACP_NO_BRIDGE"); ok && isTruthy(v) {
		cfg.BridgeEnabled = false
	}
	if v, ok := envLookup(env, EnvAllowExec, "REMOTE_ACP_ALLOW_EXEC"); ok {
		cfg.AllowExec = parseBoolFlag(v, cfg.AllowExec)
	} else if v, ok := envLookup(env, "AGY_BRIDGE_NO_EXEC"); ok && isTruthy(v) {
		cfg.AllowExec = false
	}
	if v, ok := envLookup(env, EnvMachine, "REMOTE_ACP_MACHINE", "AGY_BRIDGE_NAME"); ok {
		cfg.MachineName = v
	}
	if v, ok := envLookup(env, EnvShell, "REMOTE_ACP_SHELL", "AGY_BRIDGE_SHELL"); ok {
		cfg.Shell = v
	}
	if v, ok := envLookup(env, EnvAutoApprove, "REMOTE_ACP_AUTO_APPROVE"); ok {
		cfg.AutoApprove = parseBoolFlag(v, cfg.AutoApprove)
	}
	if v, ok := envLookup(env, EnvCoalesceMS, "REMOTE_ACP_COALESCE_MS", "AGY_STREAM_COALESCE_MS"); ok {
		cfg.CoalesceMS = parseNonNegInt(v, cfg.CoalesceMS)
	}
	if v, ok := envLookup(env, EnvFixedRoot, "REMOTE_ACP_FIXED_ROOT", "AGY_BRIDGE_ROOT"); ok {
		cfg.FixedRoot = v
	}
	if v, ok := envLookup(env, EnvTargetMachine, "REMOTE_ACP_TARGET_MACHINE", "AGY_TARGET_MACHINE"); ok {
		cfg.TargetMachine = v
	}
	if v, ok := envLookup(env, EnvDefaultModel, "REMOTE_ACP_MODEL", "AGY_ACP_MODEL"); ok {
		cfg.DefaultModel = v
	}
	if v, ok := envLookup(env, EnvDefaultEffort, "REMOTE_ACP_EFFORT", "AGY_ACP_EFFORT"); ok {
		cfg.DefaultEffort = strings.ToLower(v)
	}
	if v, ok := envLookup(env, EnvRequireModel, "REMOTE_ACP_REQUIRE_MODEL"); ok {
		cfg.RequireModel = parseBoolFlag(v, cfg.RequireModel)
	}

	if v, ok := envLookup(env, "ALMA_THREAD_ID"); ok {
		cfg.AlmaThreadID = v
		cfg.NativeActivity = true
	}
	if v, ok := envLookup(env, "ALMA_MESSAGE_ID"); ok {
		cfg.AlmaMessageID = v
	}
	if v, ok := envLookup(env, "ALMA_PARENT_TOOL_CALL_ID"); ok {
		cfg.AlmaParentToolCallID = v
	}
	if v, ok := envLookup(env, "ALMA_WORKSPACE_PATH"); ok {
		cfg.AlmaWorkspacePath = v
	}
	apiRaw, _ := envLookup(env, "ALMA_API_URL")
	portRaw, _ := envLookup(env, "ALMA_API_PORT", "ALMA_PORT")
	cfg.AlmaAPIURL = normalizeLocalAPIURL(apiRaw, portRaw)
	return cfg, true
}
