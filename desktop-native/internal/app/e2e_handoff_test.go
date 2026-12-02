//go:build e2e

package app

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

const hoE2ECode = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func hoE2ELink(relay, code string) string {
	return "alma://connect?u=" + hoQueryEscape(relay) + "&k=" + code + "&e2e=1"
}

// hoE2ESealer stands in for the keychain.
type hoE2ESealer struct{ off bool }

func (s hoE2ESealer) available() bool { return !s.off }
func (s hoE2ESealer) seal(t string) (string, error) {
	return "t:" + base64.StdEncoding.EncodeToString([]byte(t)), nil
}
func (s hoE2ESealer) unseal(v string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(v, "t:"))
	return string(b), err
}

// TestE2EHandoffPairing: parseRemoteHandoffPairing / remoteHandoffHash,
// the saved-host store's rules, the content rules and the scheme handler.
func TestE2EHandoffPairing(t *testing.T) {
	code := "abcdefghijklmnopqrstuvwxyzABCDEFGHIJ0123-_Z"
	cases := []struct {
		link, origin string
	}{
		{hoE2ELink("https://relay.alma.now/", code), "https://relay.alma.now"},
		{hoE2ELink("https://Relay.Example.com:443/r//", code), "https://relay.example.com/r"},
		{hoE2ELink("http://127.0.0.1:8787", code), "http://127.0.0.1:8787"},
		{hoE2ELink("http://[::1]:8787", code), "http://[::1]:8787"},
		{"  " + hoE2ELink("https://relay.alma.now", code) + "\n", "https://relay.alma.now"},
		{hoE2ELink("http://relay.alma.now", code), ""},           // http off loopback
		{hoE2ELink("https://u:p@relay.alma.now", code), ""},      // credentials
		{hoE2ELink("https://relay.alma.now/?x=1", code), ""},     // search
		{hoE2ELink("https://relay.alma.now/#h", code), ""},       // hash
		{hoE2ELink("https://relay.alma.now", code[:42]), ""},     // short key
		{hoE2ELink("https://relay.alma.now", code[:42]+"!"), ""}, // bad char
		{strings.Replace(hoE2ELink("https://relay.alma.now", code), "e2e=1", "e2e=0", 1), ""},
		{strings.Replace(hoE2ELink("https://relay.alma.now", code), "alma://connect", "alma://pair", 1), ""},
		{strings.Replace(hoE2ELink("https://relay.alma.now", code), "alma:", "https:", 1), ""},
		{"not a link", ""},
	}
	for _, tc := range cases {
		p, ok := hoParsePairing(tc.link)
		if ok != (tc.origin != "") || p.relayOrigin != tc.origin {
			t.Errorf("parse %q = %+v %v, want %q", tc.link, p, ok, tc.origin)
		}
		if ok && p.code != code {
			t.Errorf("code %q", p.code)
		}
	}
	if h := hoHash(hoPairing{relayOrigin: "https://relay.alma.now/r~x", code: code}); h != "connect?u=https%3A%2F%2Frelay.alma.now%2Fr%7Ex&k="+code+"&e2e=1" {
		t.Errorf("hash %q", h)
	}

	// Store.
	dir := t.TempDir()
	now := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	s := &hoStore{path: filepath.Join(dir, hoHostsFile), sealer: hoE2ESealer{}, now: func() time.Time { return now }}
	if _, err := s.remember("nope", ""); err == nil || err.Error() != "Not an end-to-end encrypted Alma pairing link." {
		t.Errorf("remember bad link: %v", err)
	}
	a1 := hoE2ELink("https://relay.alma.now", code)
	h1, err := s.remember(a1, "  "+strings.Repeat("é", 70)+" ")
	if err != nil || len([]rune(h1.Label)) != 60 || h1.RelayHost != "relay.alma.now" || len(h1.ID) != 16 || h1.Sealed != "" {
		t.Fatalf("remember: %+v %v", h1, err)
	}
	now = now.Add(time.Hour)
	b1 := hoE2ELink("https://relay.example.com", strings.Repeat("B", 43))
	if h, _ := s.remember(b1, ""); h.Label != "relay.example.com" {
		t.Errorf("default label %q", h.Label)
	}
	// Same code again: one entry, label and savedAt kept.
	now = now.Add(time.Hour)
	if h, _ := s.remember(a1, ""); h.Label != h1.Label || h.SavedAt != h1.SavedAt || *h.LastOpenedAt != hoStamp(now) {
		t.Errorf("refresh: %+v", h)
	}
	l := s.list()
	if len(l) != 2 || l[0].ID != h1.ID || l[0].Sealed != "" {
		t.Fatalf("list: %+v", l)
	}
	if st, _ := os.Stat(s.path); st.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v", st.Mode())
	}
	raw, _ := os.ReadFile(s.path)
	if strings.Contains(string(raw), code) {
		t.Error("pairing code stored in the clear")
	}
	now = now.Add(time.Hour)
	if link, err := s.open(l[1].ID); err != nil || link != b1 {
		t.Errorf("open: %q %v", link, err)
	}
	if l := s.list(); l[0].RelayHost != "relay.example.com" {
		t.Errorf("open did not mark lastOpenedAt: %+v", l)
	}
	if _, err := s.open("missing"); err == nil || err.Error() != "This saved host no longer exists." {
		t.Errorf("open missing: %v", err)
	}
	_ = s.forget(h1.ID)
	if l := s.list(); len(l) != 1 {
		t.Errorf("forget: %+v", l)
	}
	for i := 0; i < 25; i++ {
		c := strings.Repeat(string(rune('a'+i)), 43)
		_, _ = s.remember(hoE2ELink("https://relay.alma.now", c), "")
	}
	if l := s.list(); len(l) != hoMaxHosts {
		t.Errorf("max hosts: %d", len(l))
	}
	off := &hoStore{path: filepath.Join(dir, "off.json"), sealer: hoE2ESealer{off: true}, now: time.Now}
	if _, err := off.remember(a1, ""); err == nil || !strings.Contains(err.Error(), "no OS-level encryption") {
		t.Errorf("no sealer: %v", err)
	}
	_ = os.WriteFile(s.path, []byte("{corrupt"), 0o600)
	if l := s.list(); len(l) != 0 {
		t.Errorf("corrupt: %+v", l)
	}
	// AES-GCM round trip under a fixed key.
	ks := &hoKeychainSealer{key: make([]byte, 32), known: true, ok: true}
	if v, err := ks.seal(a1); err != nil || strings.Contains(v, code) {
		t.Errorf("seal: %v", err)
	} else if back, err := ks.unseal(v); err != nil || back != a1 {
		t.Errorf("unseal: %q %v", back, err)
	}

	// Content rules: valid JSON; a loopback relay is let through.
	var rules []map[string]any
	if err := json.Unmarshal([]byte(hoRules(hoPairing{relayOrigin: "http://127.0.0.1:8787"})), &rules); err != nil || len(rules) != 8 {
		t.Errorf("rules: %d %v", len(rules), err)
	}
	if strings.Contains(hoRules(hoPairing{relayOrigin: "https://relay.alma.now"}), "ignore-previous") {
		t.Error("https relay should not be exempted")
	}

	// The scheme serves the renderer directory and nothing outside it.
	rd := t.TempDir()
	_ = os.WriteFile(filepath.Join(rd, "connected.html"), []byte("<title>Alma — Project handoff</title>"), 0o644)
	_ = os.MkdirAll(filepath.Join(rd, "assets"), 0o755)
	_ = os.WriteFile(filepath.Join(rd, "assets", "a.js"), []byte("export {}"), 0o644)
	_ = os.WriteFile(filepath.Join(filepath.Dir(rd), "secret.txt"), []byte("x"), 0o644)
	t.Setenv("ALMA_CONNECTED_DIR", rd)
	if d, err := hoRendererDir(); err != nil || d != rd {
		t.Fatalf("renderer dir %q %v", d, err)
	}
	hoProtoMu.Lock()
	hoProtoDir = rd
	hoProtoMu.Unlock()
	get := func(u string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		hoServe(w, httptest.NewRequest(http.MethodGet, u, nil))
		return w
	}
	if w := get("alma-handoff://localhost/connected.html"); w.Code != 200 || !strings.Contains(w.Body.String(), "Project handoff") {
		t.Errorf("connected.html: %d", w.Code)
	}
	if w := get("alma-handoff://localhost/assets/a.js"); w.Code != 200 || !strings.Contains(w.Header().Get("Content-Type"), "javascript") {
		t.Errorf("asset: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	if w := get("alma-handoff://localhost/../secret.txt"); w.Code != 404 {
		t.Errorf("escape: %d", w.Code)
	}
	if w := get("alma-handoff://localhost/%2e%2e/secret.txt"); w.Code != 404 {
		t.Errorf("escape2: %d", w.Code)
	}
}

// TestE2EHandoffSettings: the Remote Access card's handoff block with two
// saved hosts, hovering a host's ×, and a typed link with "Remember" and a
// name; light and dark. Then the flows: open without a window reports an
// error, Open of a saved host marks it opened, × forgets it.
func TestE2EHandoffSettings(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	dir := t.TempDir()
	clock := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	s := &hoStore{path: filepath.Join(dir, hoHostsFile), sealer: hoE2ESealer{}, now: func() time.Time { return clock }}
	if _, err := s.remember(hoE2ELink("https://relay.example.com", strings.Repeat("B", 43)), ""); err != nil {
		t.Fatal(err)
	}
	clock = time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	if _, err := s.remember(hoE2ELink("https://relay.alma.now", strings.Repeat("C", 43)), "Office Mac"); err != nil {
		t.Fatal(err)
	}
	prev := hoStoreFn
	hoStoreFn = func() *hoStore { return s }
	defer func() { hoStoreFn = prev }()

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.SettingsView, 980, 740)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "settings", 20*time.Second, tt, func() bool { return a.settingsTree != nil })
	settle := func(d time.Duration) {
		end := time.Now().Add(d)
		for virt := time.Duration(0); time.Now().Before(end) || virt < d; virt += 8 * time.Millisecond {
			select {
			case fn := <-p.ch:
				fn()
			default:
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
			time.Sleep(2 * time.Millisecond)
		}
	}
	a.sw.tab = "mobileRelay"
	a.settingsTab = "mobileRelay"
	settle(1500 * time.Millisecond)
	st := pageState[hoState](&a.sw, "handoff")
	mr := pageState[mobileRelayState](&a.sw, "mobileRelay")
	if len(st.hosts) != 2 || st.hosts[0].Label != "Office Mac" || !st.canRemem {
		t.Fatalf("hosts: %+v can=%v", st.hosts, st.canRemem)
	}
	link := hoE2ELink("https://relay.alma.now", hoE2ECode)
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		st.link, st.label, st.remember = "", "", false
		tt.Move(1, 1)
		settle(500 * time.Millisecond)
		shot(t, tt, scheme+"-ho-hosts")
		if fx := tt.FindAll("Forget this host"); len(fx) > 0 { // the first host's ×
			tt.Move(fx[0].X+fx[0].W/2, fx[0].Y+fx[0].H/2)
		}
		settle(400 * time.Millisecond)
		shot(t, tt, scheme+"-ho-hover-forget")
		tt.Move(1, 1)
		st.link, st.remember, st.label = link, true, "Home iMac"
		settle(200 * time.Millisecond)
		if r, ok := tt.Find("Name (optional), e.g. Office Mac"); ok { // focus the name field, as the reference leaves it
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		}
		tt.Move(1, 1)
		settle(500 * time.Millisecond)
		shot(t, tt, scheme+"-ho-remember")
	}
	tt.SetDark(false)

	// Open project handoff: here there is no main window, so it fails and
	// nothing is remembered; the error lands on the page's error line.
	if err := tt.Click("Open project handoff"); err != nil {
		t.Fatal(err)
	}
	p.until(t, "open error", 5*time.Second, tt, func() bool { return !st.busy && mr.err != "" })
	if !strings.Contains(mr.err, "main window") || len(s.list()) != 2 || st.link != link {
		t.Errorf("connect without window: err=%q hosts=%d", mr.err, len(s.list()))
	}
	settle(300 * time.Millisecond)
	shot(t, tt, "light-ho-error")
	// A bad link keeps the button disabled.
	st.link = "alma://connect?k=x"
	settle(200 * time.Millisecond)
	mr.err = ""
	_ = tt.Click("Open project handoff")
	settle(300 * time.Millisecond)
	if st.busy || mr.err != "" {
		t.Error("disabled button acted")
	}
	// Open a saved host: unsealed and marked opened (moves to the top).
	second := st.hosts[1].ID
	opens := tt.FindAll("Open")
	if len(opens) < 2 {
		t.Fatalf("Open buttons: %v", opens)
	}
	r := opens[len(opens)-1]
	for _, o := range opens {
		if o.Y > opens[0].Y {
			r = o
		}
	}
	clock = clock.Add(time.Hour)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	p.until(t, "saved open", 5*time.Second, tt, func() bool { return st.openingID == "" && len(st.hosts) == 2 && st.hosts[0].ID == second })
	// × forgets it.
	tt.Move(1, 1)
	settle(200 * time.Millisecond)
	if fx := tt.FindAll("Forget this host"); len(fx) > 0 {
		tt.ClickAt(fx[0].X+fx[0].W/2, fx[0].Y+fx[0].H/2)
	}
	p.until(t, "forget", 5*time.Second, tt, func() bool { return len(st.hosts) == 1 })
	if st.hosts[0].ID == second {
		t.Error("forgot the wrong host")
	}
}
