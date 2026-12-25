package server

import (
	"context"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/acpsession"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/remoteacp"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestRemoteACPLaunchAndCommandsConfig(t *testing.T) {
	acpsession.ClearAcpProbeCaches()
	t.Cleanup(acpsession.ClearAcpProbeCaches)
	home, wsDir := t.TempDir(), t.TempDir()
	host := acpsession.Host{GOOS: runtime.GOOS, Home: home, Getenv: func(string) string { return "" }}
	wd := func() (string, error) { return "/srv-cwd", nil }
	ctx := context.Background()
	parseObj := func(s string) *jsonx.Object {
		t.Helper()
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		return o
	}
	byID := func(context.Context, string) (*jsonx.Object, error) { return nil, nil }

	for _, tc := range []struct {
		name     string
		raw      string
		wantDisp string
		wantURL  string
		wantTok  string
	}{
		{
			name:     "empty command",
			raw:      `{"acpCommand":"","baseURL":"https://r1.example.test/","apiKey":"tok-1","acpEnv":{"EXTRA":"v"}}`,
			wantDisp: "remote-acp",
			wantURL:  "https://r1.example.test",
			wantTok:  "tok-1",
		},
		{
			name:     "builtin command",
			raw:      `{"acpCommand":"remote-acp","acpEnv":{"REMOTE_ACP_URL":"https://r2.example.test","REMOTE_ACP_TOKEN":"tok-2"}}`,
			wantDisp: "remote-acp",
			wantURL:  "https://r2.example.test",
			wantTok:  "tok-2",
		},
		{
			name:     "agy with remote env",
			raw:      `{"acpCommand":"agy","acpEnv":{"AGY_ACP_URL":"https://r3.example.test","AGY_ACP_TOKEN":"tok-3"}}`,
			wantDisp: "agy",
			wantURL:  "https://r3.example.test",
			wantTok:  "tok-3",
		},
	} {
		for _, withKey := range []bool{false, true} {
			l, ok := acpLaunch(ctx, parseObj(tc.raw), byID, host, wd, withKey)
			if !ok {
				t.Fatalf("%s (withKey=%v): expected ok", tc.name, withKey)
			}
			if l.AcpCommand != tc.wantDisp || l.Command != remoteacp.InternalCommand || len(l.Args) != 0 || l.Launcher != "local" {
				t.Fatalf("%s (withKey=%v): unexpected launch %+v", tc.name, withKey, l)
			}
			if l.APIEnv[remoteacp.EnvURL] == nil || *l.APIEnv[remoteacp.EnvURL] != tc.wantURL ||
				l.APIEnv[remoteacp.EnvToken] == nil || *l.APIEnv[remoteacp.EnvToken] != tc.wantTok {
				t.Fatalf("%s (withKey=%v): unexpected env", tc.name, withKey)
			}
		}
	}

	schema := strings.Replace(g279c2bSchema, `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, fast_mode INTEGER);`,
		`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, enable_artifacts INTEGER, artifact_workspace_id TEXT, workspace_id TEXT);`, 1)
	db := routetest.DB(t, schema)
	for _, q := range []string{
		`INSERT INTO workspaces VALUES ('w1', '` + wsDir + `', NULL, NULL, 0, NULL)`,
		`INSERT INTO chat_threads VALUES ('t1', 0, NULL, 'w1')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	mcp := func(context.Context, string) (*acpsession.MCPServer, error) { return nil, nil }

	pRemote := parseObj(`{"acpCommand":"","baseURL":"https://cmd.example.test","apiKey":"tok-cmd","acpAuthMethodId":"ignored"}`)
	cfg, ok := acpCommandsConfig(ctx, db, "t1", pRemote, mcp, host, wd)
	if !ok || cfg.Command != remoteacp.InternalCommand || len(cfg.Args) != 0 || cfg.AuthMethodID != "" || cfg.Cwd != wsDir {
		t.Fatalf("commands remote cfg: ok=%v cfg=%+v", ok, cfg)
	}
	if cfg.APIProviderEnv[remoteacp.EnvURL] == nil || *cfg.APIProviderEnv[remoteacp.EnvURL] != "https://cmd.example.test" {
		t.Fatalf("commands remote env missing url")
	}

	pLegacy := parseObj(`{"acpCommand":"python3","acpArgs":["-B","-u","/opt/agy_acp_v11.py"],"acpAuthMethodId":"ignored"}`)
	cfgLegacy, ok := acpCommandsConfig(ctx, db, "t1", pLegacy, mcp, host, wd)
	if !ok || cfgLegacy.AuthMethodID != "" || cfgLegacy.Command == remoteacp.InternalCommand {
		t.Fatalf("commands legacy cfg: ok=%v cfg=%+v", ok, cfgLegacy)
	}
}
