package app

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// ---- item 4: the agent's tab never keeps the previous environment ----

func x3TestWs(a *App, tabs ...*bpTab) *bpWs {
	w := &bpWs{tabs: append([]*bpTab(nil), tabs...)}
	if len(tabs) > 0 {
		w.active = tabs[0].id
	}
	return w
}

func TestX3AgentTabEnv(t *testing.T) {
	a := &App{}
	// The agent browsed in env "work"; the user is reading their own page.
	user := a.bpBlank("")
	user.url, user.origin = "https://user.example/", "user"
	ag := a.bpBlank("work")
	ag.url, ag.origin = "https://a.example/", "agent"
	w := x3TestWs(a, user, ag)
	w.agent = ag.id

	// The default environment: a new tab in the default env, behind the
	// user's page (origin openUrlForAgent; native reused ag in "work").
	got := a.x3OpenForAgent(w, "https://b.example/", true, "")
	if got == ag || got.envID != "" || got.origin != "agent" || got.url != "https://b.example/" {
		t.Fatalf("default env: got tab %s env %q (agent tab was %s)", got.id, got.envID, ag.id)
	}
	if w.active != user.id || w.agent != got.id || len(w.tabs) != 3 {
		t.Fatalf("active %s agent %s tabs %d", w.active, w.agent, len(w.tabs))
	}
	if ag.envID != "work" || ag.url != "https://a.example/" {
		t.Fatalf("the old agent tab was changed: %+v", ag)
	}

	// Nobody reading: the new tab comes to the front, in the env asked.
	got2 := a.x3OpenForAgent(w, "https://c.example/", false, "work")
	if got2 == got || got2.envID != "work" || w.active != got2.id {
		t.Fatalf("front: %+v active %s", got2, w.active)
	}

	// A blank active tab takes it, its env set to the one asked.
	blank := a.bpBlank("old")
	w2 := x3TestWs(a, blank)
	if g := a.x3OpenForAgent(w2, "https://d.example/", true, ""); g != blank || g.envID != "" || w2.agent != blank.id || w2.active != blank.id {
		t.Fatalf("blank active: %+v", g)
	}

	// Any blank tab takes it; behind a reading user it stays in back.
	b2 := a.bpBlank("old")
	w3 := x3TestWs(a, user, b2)
	if g := a.x3OpenForAgent(w3, "https://e.example/", true, "x"); g != b2 || g.envID != "x" || w3.active != user.id {
		t.Fatalf("blank behind: %+v active %s", g, w3.active)
	}

	// The active tab is the agent's (not the user's): not "reading", so
	// the new tab comes in front.
	ag2 := a.bpBlank("")
	ag2.url, ag2.origin = "https://f.example/", "agent"
	w4 := x3TestWs(a, ag2)
	w4.agent = ag2.id
	if g := a.x3OpenForAgent(w4, "https://g.example/", true, ""); g == ag2 || w4.active != g.id {
		t.Fatalf("agent active: %+v active %s", g, w4.active)
	}
	bpStatesMu.Lock()
	delete(bpStates, a)
	bpStatesMu.Unlock()
}

// ---- item 1: proxy settings ----

func TestX3ProxyOf(t *testing.T) {
	direct := mygo.Proxy{Mode: mygo.ProxyDirect}
	if runtime.GOOS == "windows" {
		direct = mygo.Proxy{Mode: mygo.ProxySystem}
	}
	cases := []struct {
		s    herdr.RemoteProxySettings
		want mygo.Proxy
	}{
		{herdr.RemoteProxySettings{}, direct},
		{herdr.RemoteProxySettings{Enabled: true, Type: "system"}, mygo.Proxy{Mode: mygo.ProxySystem}},
		{herdr.RemoteProxySettings{Enabled: true, Type: "http"}, direct},
		{herdr.RemoteProxySettings{Enabled: true, Type: "https", Host: "p", Port: 8080, Username: "u", Password: "pw"}, mygo.Proxy{Mode: mygo.ProxyFixed, Scheme: "http", Host: "p", Port: 8080, Username: "u", Password: "pw"}},
		{herdr.RemoteProxySettings{Enabled: true, Type: "socks5", Host: "s", Port: 1080}, mygo.Proxy{Mode: mygo.ProxyFixed, Scheme: "socks5", Host: "s", Port: 1080}},
	}
	for i, c := range cases {
		if got := x3ProxyOf(c.s); got != c.want {
			t.Errorf("%d: got %+v want %+v", i, got, c.want)
		}
	}
	s := herdr.RemoteProxySettings{Enabled: true, Type: "http", Host: "p", Port: 8080, Username: "u", Password: "pw"}
	if r := x3ProxyAnswer(s, mygo.AuthRequest{IsProxy: true}); r.Username != "u" || r.Password != "pw" {
		t.Errorf("proxy challenge: %+v", r)
	}
	if r := x3ProxyAnswer(s, mygo.AuthRequest{Host: "P", Port: 8080}); r.Username != "u" {
		t.Errorf("proxy host challenge: %+v", r)
	}
	if r := x3ProxyAnswer(s, mygo.AuthRequest{Host: "site.example", Port: 443}); r.Username != "" {
		t.Errorf("a site's challenge got the proxy's credentials")
	}
	s.Type = "system"
	if r := x3ProxyAnswer(s, mygo.AuthRequest{IsProxy: true}); r.Username != "" {
		t.Errorf("system proxy got credentials")
	}
}

// ---- item 5: the relay's custom CA ----

const x3TestPEM = `-----BEGIN CERTIFICATE-----
MIIBhTCCASugAwIBAgIQIRi6zePL6mKjOipn+dNuaTAKBggqhkjOPQQDAjASMRAw
DgYDVQQKEwdBY21lIENvMB4XDTE3MTAyMDE5NDMwNloXDTE4MTAyMDE5NDMwNlow
EjEQMA4GA1UEChMHQWNtZSBDbzBZMBMGByqGSM49AgEGCCqGSM49AwEHA0IABD0d
7VNhbWvZLWPuj/RtHFjvtJBEwOkhbN/BnnE8rnZR8+sbwnc/KhCk3FhnpHZnQz7B
5aETbbIgmuvewdjvSBSjYzBhMA4GA1UdDwEB/wQEAwICpDATBgNVHSUEDDAKBggr
BgEFBQcDATAPBgNVHRMBAf8EBTADAQH/MCkGA1UdEQQiMCCCDmxvY2FsaG9zdDo1
NDUzgg4xMjcuMC4wLjE6NTQ1MzAKBggqhkjOPQQDAgNIADBFAiEA2zpJEPQyz6/l
Wf86aX6PepsntZv2GYlA5UpabfT2EZICICpJ5h/iI+i341gBmLiAFQOyTDT+/wQc
6MF9+Yw1Yy0t
-----END CERTIFICATE-----
`

func TestX3CustomCA(t *testing.T) {
	env := map[string]string{"REQUESTS_CA_BUNDLE": "/r.pem", "NODE_EXTRA_CA_CERTS": "/n.pem"}
	get := func(k string) string { return env[k] }
	if p := x3ResolveCAPath("  ", get); p != "/r.pem" {
		t.Errorf("env order: %q", p)
	}
	if p := x3ResolveCAPath("/s.pem", get); p != "/s.pem" {
		t.Errorf("setting first: %q", p)
	}
	home, _ := os.UserHomeDir()
	if p := x3ResolveCAPath("~/ca.pem", get); p != filepath.Join(home, "ca.pem") {
		t.Errorf("tilde: %q", p)
	}
	dir := t.TempDir()
	good, bad := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "bad.pem")
	_ = os.WriteFile(good, []byte(x3TestPEM), 0o600)
	_ = os.WriteFile(bad, []byte("nope"), 0o600)
	if x3LoadCA(good) == nil {
		t.Errorf("a PEM bundle did not load")
	}
	if x3LoadCA(bad) != nil || x3LoadCA(filepath.Join(dir, "missing")) != nil {
		t.Errorf("a bad bundle loaded")
	}
	a := &App{}
	x3ProxyLast.Lock()
	x3ProxyLast.set = true // no re-apply to web views here
	x3ProxyLast.p = x3ProxyOf(fxNetProxyGet())
	x3ProxyLast.Unlock()
	a.x3NetChanged(json.RawMessage(`{"caCertPath":"` + filepath.ToSlash(good) + `"}`))
	if c := x3CustomTLS(); c == nil || c.RootCAs == nil {
		t.Errorf("the setting's CA is not used")
	}
	a.x3NetChanged(json.RawMessage(`{"caCertPath":"` + filepath.ToSlash(bad) + `"}`))
	if c := x3CustomTLS(); c != nil {
		t.Errorf("a bad CA should fall back to the default trust")
	}
	a.x3NetChanged(json.RawMessage(`{}`))
}

// ---- item 7: Electron's remembered hosts ----

type x3FakeSealer struct{ ok bool }

func (f x3FakeSealer) available() bool { return f.ok }
func (f x3FakeSealer) seal(s string) (string, error) {
	return "N:" + base64.StdEncoding.EncodeToString([]byte(s)), nil
}
func (f x3FakeSealer) unseal(s string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, "N:"))
	return string(b), err
}

// x3SealCBC seals as Electron's macOS safeStorage does.
func x3SealCBC(t *testing.T, key []byte, text string) string {
	pad := aes.BlockSize - len(text)%aes.BlockSize
	b := append([]byte(text), bytes.Repeat([]byte{byte(pad)}, pad)...)
	blk, _ := aes.NewCipher(key)
	cipher.NewCBCEncrypter(blk, bytes.Repeat([]byte{' '}, 16)).CryptBlocks(b, b)
	return base64.StdEncoding.EncodeToString(append([]byte("v10"), b...))
}

func TestX3ImportElectronHosts(t *testing.T) {
	native, electron := t.TempDir(), t.TempDir()
	link := "alma://connect?e2e=1&k=" + strings.Repeat("A", 43) + "&u=" + "https%3A%2F%2Frelay.example%2Fh%2Fabc"
	if _, ok := hoParsePairing(link); !ok {
		t.Fatalf("test link does not parse")
	}
	key := x3SSKey("secret", 1003)
	last := "2026-01-02T00:00:00.000Z"
	list := []map[string]any{
		{"id": "h1", "label": strings.Repeat("L", 80), "relayHost": "relay.example", "savedAt": "2026-01-01T00:00:00.000Z", "lastOpenedAt": last, "sealed": x3SealCBC(t, key, link)},
		{"id": "h2", "label": "dup", "relayHost": "relay.example", "savedAt": "2026-01-01T00:00:00.000Z", "sealed": x3SealCBC(t, key, link)},
		{"id": "h3", "label": "junk", "sealed": x3SealCBC(t, key, "not a link")},
		{"id": "h4", "label": "wrong key", "sealed": x3SealCBC(t, x3SSKey("other", 1003), link)},
	}
	b, _ := json.Marshal(list)
	_ = os.WriteFile(filepath.Join(electron, x3ElectronHostsFile), b, 0o600)
	s := &hoStore{path: filepath.Join(native, hoHostsFile), sealer: x3FakeSealer{ok: true}, now: time.Now}
	_ = s.save([]hoHost{{ID: "h2", Label: "mine", Sealed: "N:x", SavedAt: "2025-01-01T00:00:00.000Z"}})
	calls := 0
	unsealer := func(string) (func(string) (string, error), error) {
		calls++
		return x3SSBase64(func(b []byte) (string, error) { return x3SSOpenCBC(b, key, "v10") }), nil
	}
	if err := x3ImportElectronHosts(s, electron, unsealer); err != nil {
		t.Fatal(err)
	}
	hosts := s.load()
	if len(hosts) != 2 || hosts[0].ID != "h2" || hosts[0].Label != "mine" || hosts[1].ID != "h1" {
		t.Fatalf("hosts: %+v", hosts)
	}
	h := hosts[1]
	if len([]rune(h.Label)) > hoMaxLabel || h.LastOpenedAt == nil || *h.LastOpenedAt != last || h.RelayHost != "relay.example" {
		t.Fatalf("h1 kept: %+v", h)
	}
	if got, _ := s.sealer.unseal(h.Sealed); got != link {
		t.Fatalf("resealed link %q", got)
	}
	// Once: a second run does nothing, even with the native entry removed.
	_ = s.save(hosts[:1])
	if err := x3ImportElectronHosts(s, electron, unsealer); err != nil || calls != 1 || len(s.load()) != 1 {
		t.Fatalf("second run: err %v calls %d", err, calls)
	}

	// No native sealing: not marked, a later run tries again.
	native2 := t.TempDir()
	s2 := &hoStore{path: filepath.Join(native2, hoHostsFile), sealer: x3FakeSealer{}, now: time.Now}
	if err := x3ImportElectronHosts(s2, electron, unsealer); err == nil {
		t.Fatal("expected an error with no sealer")
	}
	if _, err := os.Stat(filepath.Join(native2, x3ImportedMark)); err == nil {
		t.Fatal("marked done without importing")
	}
	// The key can't be read: marked, nothing imported.
	s2.sealer = x3FakeSealer{ok: true}
	refuse := func(string) (func(string) (string, error), error) { return nil, errors.New("refused") }
	if err := x3ImportElectronHosts(s2, electron, refuse); err == nil || len(s2.load()) != 0 {
		t.Fatal("expected the refusal")
	}
	if err := x3ImportElectronHosts(s2, electron, unsealer); err != nil || len(s2.load()) != 0 {
		t.Fatal("a refused import ran again")
	}
}

func TestX3SafeStorageOpen(t *testing.T) {
	key := x3SSKey("peanuts", 1)
	enc, _ := base64.StdEncoding.DecodeString(x3SealCBC(t, key, "hello"))
	if s, err := x3SSOpenCBC(enc, key, "v10", "v11"); err != nil || s != "hello" {
		t.Fatalf("cbc: %q %v", s, err)
	}
	if _, err := x3SSOpenCBC(enc, key, "v11"); err == nil {
		t.Fatal("wrong prefix opened")
	}
	if _, err := x3SSOpenCBC(enc, x3SSKey("x", 1), "v10"); err == nil {
		t.Fatal("wrong key opened")
	}
	gk := make([]byte, 32)
	_, _ = rand.Read(gk)
	blk, _ := aes.NewCipher(gk)
	g, _ := cipher.NewGCM(blk)
	nonce := make([]byte, 12)
	_, _ = rand.Read(nonce)
	sealed := append(append([]byte("v10"), nonce...), g.Seal(nil, nonce, []byte("world"), nil)...)
	if s, err := x3SSOpenGCM(sealed, gk); err != nil || s != "world" {
		t.Fatalf("gcm: %q %v", s, err)
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := x3SSOpenGCM(sealed, gk); err == nil {
		t.Fatal("tampered gcm opened")
	}
}

// ---- item 2: element inspect ----

func TestX3PickMessage(t *testing.T) {
	el := bpPickEl{Kind: "element", Selector: "button.go", Tag: "button", Classes: []string{"go"}, Rect: &bpPickRect{X: 1, Y: 2, Width: 30, Height: 10}}
	el.x3 = x3PickExtra{
		cssRules:    []x3CSSRule{{Selector: "button", Source: "inline <style>", CSSText: "color: red;"}, {Selector: ".go", Source: "https://x.example/static/app.css:12", CSSText: "margin: 0;"}},
		inlineStyle: "top: 1px",
		cardShot:    "https://files.example/card.png",
	}
	msg := bpPickMessage([]bpPickEl{el}, "https://x.example/", "X")
	for _, want := range []string{
		"- matched CSS rules (cascade order, later rules win):",
		"  1. button — inline <style> { color: red; }",
		"  2. .go — https://x.example/static/app.css:12 { margin: 0; }",
		"- inline style: top: 1px",
		`"src":"app.css:12"`,
		`"sh":"https://files.example/card.png"`,
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q:\n%s", want, msg)
		}
	}
	reg := bpPickEl{Kind: "region", Rect: &bpPickRect{Width: 10, Height: 10}}
	reg.x3.regionShot = true
	if msg := bpPickMessage([]bpPickEl{reg}, "https://x.example/", "X"); !strings.Contains(msg, "a screenshot of exactly this region is attached") {
		t.Errorf("region line missing:\n%s", msg)
	}
	if _, sh := x3PickCard(&bpPickEl{x3: x3PickExtra{cardShot: "data:image/png;base64,AA"}}); sh != "" {
		t.Errorf("a data URL went into the card")
	}
}

func TestX3CropShot(t *testing.T) {
	// A 2x capture of a 100x50 CSS view: red left half, blue right.
	src := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			c := color.RGBA{255, 0, 0, 255}
			if x >= 100 {
				c = color.RGBA{0, 0, 255, 255}
			}
			src.Set(x, y, c)
		}
	}
	b := x3CropShot(src, 100, &bpPickRect{X: 50, Y: 0, Width: 50, Height: 50}, 1600)
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil || img.Bounds().Dx() != 100 || img.Bounds().Dy() != 100 {
		t.Fatalf("crop: %v %v", err, img)
	}
	if r, _, bl, _ := img.At(50, 50).RGBA(); r != 0 || bl == 0 {
		t.Errorf("crop took the wrong half")
	}
	b = x3CropShot(src, 100, &bpPickRect{X: 0, Y: 0, Width: 100, Height: 50}, 40)
	img, _ = png.Decode(bytes.NewReader(b))
	if img.Bounds().Dx() != 40 || img.Bounds().Dy() != 20 {
		t.Errorf("bounded: %v", img.Bounds())
	}
	if x3CropShot(src, 100, &bpPickRect{X: 500, Y: 0, Width: 10, Height: 10}, 40) != nil {
		t.Errorf("an off-view rect cropped")
	}
}

// ---- item 3: wide full-page tiles ----

func TestX3ShotTile(t *testing.T) {
	// A 300x100 page from 100x100 views at 2x, tiled across.
	dst := image.NewRGBA(image.Rect(0, 0, 300, 100))
	cols := []color.RGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}}
	for i, c := range cols {
		v := image.NewRGBA(image.Rect(0, 0, 200, 200))
		for y := 0; y < 200; y++ {
			for x := 0; x < 200; x++ {
				v.Set(x, y, c)
			}
		}
		x := float64(i * 100)
		x3ShotTile(dst, v, 100, 1, x, 0, x, 0, 100, 100, 300, 100)
	}
	for i, c := range cols {
		if got := dst.RGBAAt(i*100+50, 50); got != c {
			t.Errorf("tile %d: %v", i, got)
		}
	}
}
