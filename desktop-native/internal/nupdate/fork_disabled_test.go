package nupdate

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestOfficialUpdatesDisabled 验证自定义分支默认停用官方自动更新且支持私有更新源。
func TestOfficialUpdatesDisabled(t *testing.T) {
	t.Setenv("ALMA_ALLOW_OFFICIAL_UPDATES", "")
	t.Setenv("ALMA_UPDATE_URL", "")

	exe := filepath.Join(t.TempDir(), "Alma.app", "Contents", "MacOS", "Alma")
	if runtime.GOOS != "darwin" {
		exe = filepath.Join(t.TempDir(), "Alma", "Alma.exe")
	}
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}

	resOfficial := t.TempDir()
	rawOfficial := "provider: generic\nurl: 'https://updates.alma.now/'\nchannel: latest\nproduct: alma-native\n"
	if err := os.WriteFile(filepath.Join(resOfficial, ConfigFile), []byte(rawOfficial), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(resOfficial, exe, "0.4.3041")
	if err != nil {
		t.Fatal(err)
	}
	if !c.OfficialDisabled() || c.Enabled() {
		t.Fatalf("official feed should be disabled by default: %+v", c)
	}
	called := false
	u := &Updater{
		Config: c,
		Client: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			called = true
			return nil, context.Canceled
		})},
	}
	if _, err := u.Check(context.Background()); err == nil {
		t.Fatal("expected Check to refuse official feed")
	}
	if called {
		t.Fatal("official feed Check must not perform network requests")
	}

	resDisabled := t.TempDir()
	if err := os.WriteFile(filepath.Join(resDisabled, ConfigFile), []byte(ConfigText("", "latest")), 0o644); err != nil {
		t.Fatal(err)
	}
	c2, err := Load(resDisabled, exe, "0.4.3041")
	if err != nil {
		t.Fatal(err)
	}
	if !c2.Disabled || !c2.OfficialDisabled() || c2.Enabled() {
		t.Fatalf("empty ConfigText should write disabled config: %+v", c2)
	}

	t.Setenv("ALMA_UPDATE_URL", "https://updates.example.com/alma/")
	c3, err := Load(resDisabled, exe, "0.4.3041")
	if err != nil {
		t.Fatal(err)
	}
	if c3.OfficialDisabled() || !strings.HasPrefix(c3.FeedURL(), "https://updates.example.com/alma/") {
		t.Fatalf("custom update URL override should stay usable: %+v", c3)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
