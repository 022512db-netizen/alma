package herdr

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// Discord: JoeyBase: Codex's installer timed out on chatgpt.com from an
// Alma started from Finder while chat, through the system proxy, worked.
// The installer is fetched through the proxy and the script is handed it.
func TestRunInstallerThroughProxy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX scripts")
	}
	var asked []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.String()) // a proxy is asked for the absolute URL
		if r.URL.Host != "installer.invalid" {
			w.WriteHeader(502)
			return
		}
		w.Write([]byte("echo \"proxy=$HTTPS_PROXY all=$ALL_PROXY no=$NO_PROXY\"\n"))
	}))
	defer proxy.Close()
	InstallProxy = func(_ context.Context, target string) string {
		if target != "http://installer.invalid/install.sh" {
			t.Errorf("target = %q", target)
		}
		return proxy.URL
	}
	defer func() { InstallProxy = nil }()

	spec := InstallerSpec{Name: "Test", Script: "http://installer.invalid/install.sh", Shell: "sh", Env: installEnv(t), Dir: t.TempDir()}
	out, err := RunInstaller(context.Background(), spec, func(InstallerProgress) {})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(asked, []string{"http://installer.invalid/install.sh"}) {
		t.Errorf("asked = %q", asked)
	}
	want := "proxy=" + proxy.URL + " all=" + proxy.URL + " no=localhost,127.0.0.1,::1"
	if !strings.Contains(out, want) || !strings.Contains(out, "# proxy "+proxy.URL) {
		t.Errorf("log = %q, want %q", out, want)
	}
}

func TestWithProxyEnv(t *testing.T) {
	base := []string{"PATH=/bin"}
	if got := withProxyEnv(base, ""); !slices.Equal(got, base) {
		t.Errorf("none = %q", got)
	}
	got := withProxyEnv(base, "socks5://127.0.0.1:7891")
	if !slices.Contains(got, "https_proxy=socks5h://127.0.0.1:7891") || !slices.Contains(got, "ALL_PROXY=socks5h://127.0.0.1:7891") {
		t.Errorf("socks = %q", got)
	}
	own := []string{"PATH=/bin", "HTTPS_PROXY=http://corp:3128"}
	if got := withProxyEnv(own, "http://127.0.0.1:7890"); !slices.Equal(got, own) {
		t.Errorf("own proxy kept = %q", got)
	}
	keepNo := withProxyEnv([]string{"NO_PROXY=.corp"}, "http://127.0.0.1:7890")
	if !slices.Contains(keepNo, "NO_PROXY=.corp") || slices.Contains(keepNo, "no_proxy=localhost,127.0.0.1,::1") {
		t.Errorf("no_proxy = %q", keepNo)
	}
	if s := proxyShown("http://u:secret@127.0.0.1:7890"); s != "http://127.0.0.1:7890" {
		t.Errorf("shown = %q", s)
	}
}
