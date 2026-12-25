package server

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"

	"github.com/yetone/alma/server-go/internal/acphost"
	"github.com/yetone/alma/server-go/internal/acpsession"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/remoteacp"
)

// G398: POST /api/providers/:id/test for an ACP provider, run by the Go ACP
// host: a throwaway agent and one session, as testProvider's ACP branch.

// acpTestGo is providers' ACPTest hook: false while Node owns the ACP
// agents or where the provider is not one Go reads the same way.
func (s *Server) acpTestGo(ctx context.Context, db *sql.DB, row *jsonx.Object) (func() (int, error), bool) {
	host := s.ACP
	if host == nil {
		return nil, false
	}
	byID := func(ctx context.Context, id string) (*jsonx.Object, error) { return providers.ByID(ctx, db, id) }
	l, ok := acpTestLaunch(ctx, row, byID, acpPrepHost(), os.Getwd)
	if !ok {
		return nil, false
	}
	return func() (int, error) { return host.ProbeSession(context.WithoutCancel(ctx), l) }, true
}

// acpTestLaunch is testProvider's acpOptions: the resolved spawn from Node's
// cwd; Claude Code's and Codex's key from the linked provider (Codex:
// else ~/.codex/auth.json); another agent's configured or default auth
// method; codex-acp's auth names; the user's env over the API env.
func acpTestLaunch(ctx context.Context, p *jsonx.Object, linked func(context.Context, string) (*jsonx.Object, error), host acpsession.Host, getwd func() (string, error)) (acphost.ProbeLaunch, bool) {
	return acpLaunch(ctx, p, linked, host, getwd, false)
}

// acpLaunch is acpTestLaunch; withKey adds the env an agent reads a key
// pasted on the ACP provider from (the model discovery's, G442), the
// launcher and the npx cache purge.
func acpLaunch(ctx context.Context, p *jsonx.Object, linked func(context.Context, string) (*jsonx.Object, error), host acpsession.Host, getwd func() (string, error), withKey bool) (acphost.ProbeLaunch, bool) {
	var none acphost.ProbeLaunch
	acpCommand, ok := optString(p.Val("acpCommand"))
	if !ok {
		return none, false
	}
	args := []string{}
	switch a := p.Val("acpArgs").(type) {
	case nil:
	case []any:
		for _, x := range a {
			sx, ok := x.(string)
			if !ok {
				return none, false
			}
			args = append(args, sx)
		}
	default:
		return none, false
	}
	baseURL, ok := optString(p.Val("baseURL"))
	if !ok {
		return none, false
	}
	rawKey, ok := optString(p.Val("apiKey"))
	if !ok {
		return none, false
	}
	if remoteCfg, isRemote := remoteacp.ResolveProviderConfig(acpCommand, args, baseURL, rawKey, acpsession.AcpUserEnv(p.Val("acpEnv"))); isRemote {
		wd, err := getwd()
		if err != nil {
			return none, false
		}
		displayCmd := acpCommand
		if displayCmd == "" {
			displayCmd = "remote-acp"
		}
		mergedEnv := acpsession.WithAcpUserEnv(nil, p.Val("acpEnv"))
		if mergedEnv == nil {
			mergedEnv = map[string]*string{}
		}
		for k, v := range remoteacp.ConfigToEnv(remoteCfg) {
			mergedEnv[k] = v
		}
		return acphost.ProbeLaunch{
			AcpCommand: displayCmd,
			Command:    remoteacp.InternalCommand,
			Args:       []string{},
			Cwd:        wd,
			APIEnv:     mergedEnv,
			Launcher:   "local",
		}, true
	}
	if p.Val("acpCommand") == nil || acpCommand == "" {
		return none, false
	}
	var env map[string]*string
	auth := ""
	// linkedKey is the linked provider's key and base URL ("" key: none).
	linkedKey := func(id string) (key, base string, ok bool) {
		lp, err := linked(ctx, id)
		if err != nil {
			return "", "", false
		}
		if lp == nil || !jsonx.Truthy(lp.Val("apiKey")) {
			return "", "", true
		}
		if key, ok = lp.Val("apiKey").(string); !ok {
			return "", "", false
		}
		if base, ok = optString(lp.Val("baseURL")); !ok {
			return "", "", false
		}
		return key, base, true
	}
	linkedID, ok := optString(p.Val("acpApiProviderId"))
	if !ok {
		return none, false
	}
	switch acpCommand {
	case "claude-code-acp":
		if linkedID != "" {
			key, base, ok := linkedKey(linkedID)
			if !ok {
				return none, false
			}
			if key != "" {
				if base == "" {
					base = "https://api.anthropic.com"
				}
				env = map[string]*string{"ANTHROPIC_AUTH_TOKEN": &key, "ANTHROPIC_BASE_URL": &base}
			}
		}
	case "codex-acp":
		if linkedID != "" {
			key, base, ok := linkedKey(linkedID)
			if !ok {
				return none, false
			}
			if key != "" {
				if base == "" {
					base = "https://api.openai.com/v1"
				}
				auth = "openai-api-key"
				env = map[string]*string{"OPENAI_API_KEY": &key, "OPENAI_BASE_URL": &base}
			}
		} else if a, e, ok := codexAuthFile(filepath.Join(host.Home, ".codex", "auth.json")); !ok {
			return none, false
		} else if a != "" {
			auth, env = a, e
		}
	default:
		configured, ok := optString(p.Val("acpAuthMethodId"))
		if !ok {
			return none, false
		}
		auth = acpsession.AcpAuthMethodFor(acpCommand, configured)
	}
	if withKey {
		key, ok := optString(p.Val("apiKey"))
		if !ok {
			return none, false
		}
		if ke := acpsession.AcpAgentKeyEnv(acpCommand, key); ke != nil {
			next := map[string]*string{}
			for k, v := range env {
				next[k] = v
			}
			for k, v := range ke {
				next[k] = v
			}
			env = next
		}
	}
	launch := host.ResolveAcpLaunch(acpCommand, args)
	spawn := launch.SpawnableCommand
	wd, err := getwd()
	if err != nil {
		return none, false
	}
	l := acphost.ProbeLaunch{
		AcpCommand: acpCommand, Command: spawn.Command, Args: spawn.Args, Cwd: wd,
		AuthMethodID: acpsession.CodexAcpAuthMethodID(auth, spawn.Command, spawn.Args, nil),
		APIEnv:       acpsession.WithAcpUserEnv(env, p.Val("acpEnv")),
	}
	if withKey {
		l.Launcher, l.Purge = launch.Launcher, host.PurgeAcpNpxCache
	}
	return l, true
}

// codexAuthFile is testProvider's ~/.codex/auth.json read: the auth method
// and env for a key there ("" for none, a missing or unreadable file).
// ok false for a key that is not a string (Node would pass it on as is).
func codexAuthFile(path string) (string, map[string]*string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", nil, true
	}
	v, err := jsonx.Parse(b)
	if err != nil {
		return "", nil, true
	}
	o, isObj := jsonx.AsObject(v)
	if !isObj {
		return "", nil, true
	}
	env := map[string]*string{}
	for _, k := range []string{"OPENAI_API_KEY", "CODEX_API_KEY"} {
		if x := o.Val(k); jsonx.Truthy(x) {
			sx, ok := x.(string)
			if !ok {
				return "", nil, false
			}
			env[k] = &sx
		}
	}
	switch {
	case env["CODEX_API_KEY"] != nil:
		return "codex-api-key", env, true
	case env["OPENAI_API_KEY"] != nil:
		return "openai-api-key", env, true
	}
	return "", nil, true
}
