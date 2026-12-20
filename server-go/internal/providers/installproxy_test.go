package providers

import (
	"context"
	"errors"
	"testing"
)

// Discord: JoeyBase: with no proxy in Settings → Network, an installer
// follows the system's.
func TestInstallProxyURL(t *testing.T) {
	ctx := context.Background()
	sys := func(_ context.Context, target string) (string, error) {
		if target != "https://chatgpt.com/codex/install.sh" {
			t.Errorf("target = %q", target)
		}
		return "http://127.0.0.1:7890", nil
	}
	if got := InstallProxyURL(ctx, nil, "https://chatgpt.com/codex/install.sh", sys); got != "http://127.0.0.1:7890" {
		t.Errorf("system = %q", got)
	}
	fail := func(context.Context, string) (string, error) { return "", errors.New("no") }
	if got := InstallProxyURL(ctx, nil, "https://chatgpt.com/codex/install.sh", fail); got != "" {
		t.Errorf("failed lookup = %q", got)
	}
	if got := InstallProxyURL(ctx, nil, "https://chatgpt.com/codex/install.sh", nil); got != "" {
		t.Errorf("none = %q", got)
	}
	p := proxySettings{Enabled: true, Type: "socks5", Host: "127.0.0.1", Port: 7891, Username: "a", Password: "b c"}
	if got := proxySettingsURI(p); got != "socks5://a:b%20c@127.0.0.1:7891" {
		t.Errorf("settings = %q", got)
	}
	if got := proxySettingsURI(proxySettings{Enabled: true, Type: "http", Host: "::1", Port: 8080}); got != "http://[::1]:8080" {
		t.Errorf("v6 = %q", got)
	}
}
