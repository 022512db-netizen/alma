package server

import (
	"context"
	"runtime"
	"testing"

	"github.com/yetone/alma/server-go/internal/acpsession"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G442: the discovery's launch is the test's plus the key pasted on the
// ACP provider in the agent's own env, the launcher and the npx purge.
func TestG442ACPLaunchKey(t *testing.T) {
	acpsession.ClearAcpProbeCaches()
	t.Cleanup(acpsession.ClearAcpProbeCaches)
	home, bin := t.TempDir(), t.TempDir()
	host := acpsession.Host{GOOS: runtime.GOOS, Home: home, Getenv: func(k string) string {
		if k == "PATH" || k == "Path" {
			return bin
		}
		return ""
	}}
	v, err := jsonx.Parse([]byte(`{"id":"p","type":"acp","acpCommand":"dsh","apiKey":" sk-test-d ","acpEnv":{"X_T":"1"}}`))
	if err != nil {
		t.Fatal(err)
	}
	row, _ := jsonx.AsObject(v)
	byID := func(context.Context, string) (*jsonx.Object, error) { return nil, nil }
	wd := func() (string, error) { return "/srv-cwd", nil }
	ctx := context.Background()

	l, ok := acpLaunch(ctx, row, byID, host, wd, true)
	if !ok || l.APIEnv["DEEPSEEK_API_KEY"] == nil || *l.APIEnv["DEEPSEEK_API_KEY"] != "sk-test-d" || l.APIEnv["X_T"] == nil || l.Purge == nil {
		t.Fatalf("discovery launch: %v %+v", ok, l)
	}
	l, ok = acpTestLaunch(ctx, row, byID, host, wd)
	if !ok || l.APIEnv["DEEPSEEK_API_KEY"] != nil || l.Purge != nil {
		t.Fatalf("test launch: %v %+v", ok, l)
	}
	row.Set("apiKey", 7)
	if _, ok := acpLaunch(ctx, row, byID, host, wd, true); ok {
		t.Error("a non-string key launched")
	}
}
