package main

import (
	"encoding/base64"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// x4MachO is a minimal 64-bit Mach-O executable header (no load commands).
func x4MachO() string {
	b := make([]byte, 32)
	binary.LittleEndian.PutUint32(b[0:], 0xfeedfacf)
	binary.LittleEndian.PutUint32(b[4:], 0x0100000c) // arm64
	binary.LittleEndian.PutUint32(b[12:], 2)         // MH_EXECUTE
	return string(b)
}

func TestX4MacCode(t *testing.T) {
	dir := t.TempDir()
	x4Write(t, filepath.Join(dir, "alma-server/runtime/node"), x4MachO())
	x4Write(t, filepath.Join(dir, "alma-server/resources/CalTool.app/Contents/Info.plist"), "<plist/>")
	x4Write(t, filepath.Join(dir, "alma-server/resources/CalTool.app/Contents/MacOS/CalTool"), x4MachO())
	x4Write(t, filepath.Join(dir, "alma-server/resources/Empty.app/Contents/Info.plist"), "<plist/>")
	x4Write(t, filepath.Join(dir, "alma-server/lib/server.mjs"), "export {}")
	x4Write(t, filepath.Join(dir, "alma-server/lib/.hidden/x"), x4MachO())
	os.MkdirAll(filepath.Join(dir, "alma-server/caltool"), 0o755)
	if err := os.Symlink("../resources/CalTool.app", filepath.Join(dir, "alma-server/caltool/CalTool.app")); err != nil {
		t.Fatal(err)
	}
	got, err := x4MacCode(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"alma-server/resources/CalTool.app",
		"alma-server/resources/CalTool.app/Contents/MacOS/CalTool",
		"alma-server/runtime/node",
	}
	if !slices.Equal(got, want) {
		t.Errorf("code %q, want %q", got, want)
	}

	p := &packer{goos: "darwin", goarch: "arm64", proj: t.TempDir()}
	res := filepath.Join(p.proj, "resources", "darwin-arm64")
	if err := os.MkdirAll(filepath.Dir(res), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, res); err != nil {
		t.Fatal(err)
	}
	cfg := map[string]any{"macos": map[string]any{
		"entitlements":       "/e.plist",
		"helperEntitlements": map[string]string{"alma-server/runtime/node": "/node.plist"},
		"infoPlist":          map[string]any{},
	}}
	if err := p.x4Config(cfg); err != nil {
		t.Fatal(err)
	}
	mac := cfg["macos"].(map[string]any)
	h := mac["helperEntitlements"].(map[string]string)
	if len(h) != 3 || h["alma-server/runtime/node"] != "/node.plist" || h["alma-server/resources/CalTool.app"] != "/e.plist" {
		t.Errorf("helperEntitlements %v", h)
	}
	if !strings.Contains(mac["infoPlist"].(map[string]any)["NSLocalNetworkUsageDescription"].(string), "relay") {
		t.Error("no NSLocalNetworkUsageDescription")
	}
}

func TestX4SignToolArgs(t *testing.T) {
	got := strings.Join(x4SignToolArgs(true, "sha1", "c.pfx", "pw", "a.exe", ""), " ")
	if got != "sign /t http://timestamp.digicert.com /f c.pfx /fd sha1 /d Alma /p pw /debug a.exe" {
		t.Errorf("sha1 %q", got)
	}
	got = strings.Join(x4SignToolArgs(true, "sha256", "c.pfx", "", "a.exe", ""), " ")
	if got != "sign /tr http://timestamp.digicert.com /f c.pfx /fd sha256 /td sha256 /d Alma /as /debug a.exe" {
		t.Errorf("sha256 %q", got)
	}
	got = strings.Join(x4SignToolArgs(false, "sha256", "c.pfx", "pw", "a.exe", "a.out"), " ")
	if got != "sign -ts http://timestamp.digicert.com -pkcs12 c.pfx -h sha256 -n Alma -nest -pass pw -in a.exe -out a.out" {
		t.Errorf("osslsigncode %q", got)
	}
}

func TestX4SignPrepare(t *testing.T) {
	for _, k := range []string{"WIN_CSC_LINK", "CSC_LINK", "ALMA_WIN_SIGN_COMMAND", "APPLE_API_KEY", "APPLE_ID", "APPLE_KEYCHAIN_PROFILE", "ALMA_SKIP_NOTARIZE"} {
		t.Setenv(k, "")
	}
	p := &packer{goos: "darwin", goarch: "arm64", wt: t.TempDir()}
	p.x4.requireSigning = true
	if err := p.x4SignPrepare(); err == nil || !strings.Contains(err.Error(), "ALMA_MAC_SIGN_IDENTITY") {
		t.Errorf("darwin unsigned: %v", err)
	}
	p.goos = "windows"
	if err := p.x4SignPrepare(); err == nil || !strings.Contains(err.Error(), "WIN_CSC_LINK") {
		t.Errorf("windows unsigned: %v", err)
	}
	p.x4.requireSigning = false
	if err := p.x4SignPrepare(); err != nil || p.x4.winSignCommand != "" {
		t.Errorf("windows unsigned, not required: %v %q", err, p.x4.winSignCommand)
	}

	// A dry run signs nothing, whatever is set.
	p = &packer{goos: "darwin", goarch: "arm64", wt: t.TempDir(), identity: "Developer ID Application: X"}
	p.x4.signDryRun, p.x4.requireSigning = true, true
	if err := p.x4SignPrepare(); err != nil || p.identity != "" {
		t.Errorf("dry run: %v %q", err, p.identity)
	}
	t.Setenv("ALMA_WIN_SIGN_COMMAND", "secret-sign %1")
	cfg := map[string]any{"windows": map[string]any{"signCommand": "secret-sign %1"}}
	p.goos = "windows"
	if err := p.x4Config(cfg); err != nil || cfg["windows"] != nil {
		t.Errorf("dry run kept the sign command: %v", cfg)
	}
}

func TestX4CertFile(t *testing.T) {
	dir := t.TempDir()
	pfx := strings.Repeat("\x30\x82cert", 40)
	got, err := x4CertFile(base64.StdEncoding.EncodeToString([]byte(pfx)), dir)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(got); string(b) != pfx {
		t.Error("base64 certificate")
	}
	if st, _ := os.Stat(got); st.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("certificate mode %v", st.Mode())
	}
	if same, err := x4CertFile("file://"+got, dir); err != nil || same != got {
		t.Errorf("path %q %v", same, err)
	}
	if _, err := x4CertFile("https://x/c.pfx", dir); err == nil {
		t.Error("URL taken")
	}
	if _, err := x4CertFile("not a cert", dir); err == nil {
		t.Error("junk taken")
	}
}

// TestX4WinSignReal signs a Windows executable with a throwaway
// self-signed certificate, both passes, and reads the signatures back:
// with signtool on Windows, osslsigncode elsewhere. Only with
// X4_SIGNTOOL=1 (it needs the tool and the DigiCert timestamp server).
func TestX4WinSignReal(t *testing.T) {
	if os.Getenv("X4_SIGNTOOL") != "1" {
		t.Skip("X4_SIGNTOOL=1")
	}
	if _, err := x4SignTool(); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	pfx := filepath.Join(dir, "test.pfx")
	openssl := `C:\Program Files\Git\mingw64\bin\openssl.exe`
	if _, err := os.Stat(openssl); err != nil {
		if openssl, err = exec.LookPath("openssl"); err != nil {
			t.Skip("needs openssl to make the throwaway certificate")
		}
	}
	key, crt := filepath.Join(dir, "k.pem"), filepath.Join(dir, "c.pem")
	for _, args := range [][]string{
		{"req", "-x509", "-newkey", "rsa:2048", "-keyout", key, "-out", crt, "-days", "2", "-nodes", "-subj", "/CN=x4 throwaway", "-addext", "extendedKeyUsage=codeSigning"},
		{"pkcs12", "-export", "-out", pfx, "-inkey", key, "-in", crt, "-passout", "pass:x4pw"},
	} {
		if out, err := exec.Command(openssl, args...).CombinedOutput(); err != nil {
			t.Fatalf("openssl %s: %v\n%s", args[0], err, out)
		}
	}
	exe := filepath.Join(dir, "Alma.exe")
	if runtime.GOOS == "windows" {
		self, _ := os.Executable()
		b, err := os.ReadFile(self)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exe, b, 0o755); err != nil {
			t.Fatal(err)
		}
	} else {
		x4Write(t, filepath.Join(dir, "hello", "main.go"), "package main\n\nfunc main() {}\n")
		x4Write(t, filepath.Join(dir, "hello", "go.mod"), "module hello\n")
		cmd := exec.Command("go", "build", "-o", exe, ".")
		cmd.Dir = filepath.Join(dir, "hello")
		cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go build: %v\n%s", err, out)
		}
	}
	t.Setenv("ALMA_X4_WIN_CERT", pfx)
	t.Setenv("WIN_CSC_KEY_PASSWORD", "x4pw")
	if err := x4WinSign(exe); err != nil {
		t.Fatal(err)
	}
	tool, _ := x4SignTool()
	var out []byte
	if runtime.GOOS == "windows" {
		out, _ = exec.Command(tool, "verify", "/pa", "/all", "/v", exe).CombinedOutput()
	} else {
		out, _ = exec.Command(tool, "verify", "-in", exe).CombinedOutput()
	}
	t.Logf("%s", out)
	s := strings.ToLower(string(out))
	if !strings.Contains(s, "x4 throwaway") || !strings.Contains(s, "sha256") || !strings.Contains(s, "sha1") {
		t.Errorf("want sha1 and sha256 signatures by the throwaway certificate")
	}
	if runtime.GOOS != "windows" && !strings.Contains(s, "number of verified signatures: 2") {
		t.Errorf("want two signatures, the sha256 one nested")
	}
}
