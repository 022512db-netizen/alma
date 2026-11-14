//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// TestCtIabB98 pins the in-app browser routes that need no browser in the
// headless server: the environments list, navigate with no host (--env
// check, thread → workspace mapping), the PiP frame, the Chromium-family
// profiles on disk and their History.
func TestCtIabB98(t *testing.T) {
	// route: GET /api/iab/envs
	// route: POST /api/iab/navigate
	// route: GET /api/iab/pip/frame
	c := newClient(t)
	iabNoHost(t, c)
	var lines []string
	wsID := ""
	add := func(name string, r *ctResp) {
		s := strings.TrimSpace(string(r.Body))
		if wsID != "" {
			s = strings.ReplaceAll(s, wsID, "<ws>")
		}
		lines = append(lines, name+": "+strconv.Itoa(r.Status)+" "+s)
	}
	add("envs none", c.get("/api/iab/envs"))
	ctPatchSettings(t, c, map[string]any{"browser": map[string]any{"environments": []any{
		map[string]any{"id": "work", "name": " Work ", "color": "red"},
		map[string]any{"id": "Bad", "name": "Bad"},
		map[string]any{"id": "two", "name": "WORK"},
		map[string]any{"id": "home", "name": "Home", "color": "toString"},
	}}})
	add("envs", c.get("/api/iab/envs"))

	var id string
	wsID, id = iabWorkspaceThread(t, c)
	for _, b := range []struct {
		name string
		body any
	}{
		{"unknown env", map[string]any{"url": "https://example.com", "env": " nope "}},
		{"env by name", map[string]any{"env": "HOME", "workspace": "w9"}},
		{"env default", map[string]any{"env": "default"}},
		{"env blank", map[string]any{"env": "  "}},
		{"env not string", map[string]any{"env": 5}},
		{"thread", map[string]any{"thread": id}},
		{"thread own workspace", map[string]any{"thread": id, "workspace": "mine"}},
		{"thread unknown", map[string]any{"thread": "ct-b98-no-such-thread"}},
		{"thread not string", map[string]any{"thread": 5}},
		{"workspace array", map[string]any{"workspace": []any{"a", nil, 2}}},
		{"no body", nil},
	} {
		add("navigate "+b.name, c.post("/api/iab/navigate", b.body))
	}
	add("navigate mixed case thread", c.post("/api/iab/Navigate", map[string]any{"thread": id}))
	add("navigate unknown env + thread", c.post("/api/iab/navigate", map[string]any{"thread": id, "env": "nope"}))

	for _, q := range []string{"", "?workspace=w1", "?workspace=a&workspace=b", "?workspace=", "?workspace=w%201&x=1"} {
		add("pip frame "+q, c.get("/api/iab/pip/frame"+q))
	}
	goldenCompare(t, "iab_b98.golden", lines)
}

// TestCtIabProfilesB98 lays out fake Chrome and Brave user-data dirs in the
// sandbox HOME (macOS only, as the importer is) and pins the profile list and
// History reads.
func TestCtIabProfilesB98(t *testing.T) {
	// route: GET /api/iab/profiles
	// route: POST /api/iab/history
	data := os.Getenv("ALMA_CT_DATA")
	if runtime.GOOS != "darwin" || data == "" {
		t.Skip("needs the sandbox HOME on macOS")
	}
	home := filepath.Dir(data)
	support := filepath.Join(home, "Library", "Application Support")
	chrome := filepath.Join(support, "Google", "Chrome")
	brave := filepath.Join(support, "BraveSoftware", "Brave-Browser")
	for _, d := range []string{filepath.Join(support, "Google"), filepath.Join(support, "BraveSoftware")} {
		if _, err := os.Stat(d); err == nil {
			t.Skipf("%s already exists", d)
		}
		t.Cleanup(func() { os.RemoveAll(d) })
	}
	mk := func(p, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c := newClient(t)
	var lines []string
	norm := func(s string) string { return strings.ReplaceAll(s, home, "<home>") }
	add := func(name string, r *ctResp) {
		lines = append(lines, name+": "+strconv.Itoa(r.Status)+" "+norm(strings.TrimSpace(string(r.Body))))
	}
	add("profiles none", c.get("/api/iab/profiles"))
	mk(filepath.Join(chrome, "Local State"), `{"profile":{"info_cache":{"Profile 3":{"name":"Work","gaia_name":"G","user_name":"u@example.invalid"},"Missing":{"name":"M"},"Default":{"name":""}}}}`)
	mk(filepath.Join(chrome, "Default", "Cookies"), "")
	mk(filepath.Join(chrome, "Profile 3", "Network", "Cookies"), "")
	mk(filepath.Join(chrome, "Profile 1", "Cookies"), "")
	mk(filepath.Join(chrome, "Profile x", "Cookies"), "")
	mk(filepath.Join(chrome, "Profile 2", "Preferences"), "{}")
	mk(filepath.Join(brave, "Local State"), "\uFEFF{\"profile\":{\"info_cache\":[{\"name\":\"zero\"}]}}")
	mk(filepath.Join(brave, "Default", "Cookies"), "")
	mk(filepath.Join(brave, "0", "Cookies"), "")
	add("profiles", c.get("/api/iab/profiles"))

	prof := filepath.Join(chrome, "Default")
	h := func(name string, body any) { add("history "+name, c.post("/api/iab/history", body)) }
	h("no body", nil)
	h("bad source", map[string]any{"source": "safari", "profilePath": prof})
	h("source array", map[string]any{"source": []any{"chrome", 1}})
	h("no path", map[string]any{"source": "chrome"})
	h("no db", map[string]any{"source": "chrome", "profilePath": prof})
	mk(filepath.Join(chrome, "Profile 1", "History"), "this is not sqlite at all, not even close......................................................")
	h("not a db", map[string]any{"source": "chrome", "profilePath": filepath.Join(chrome, "Profile 1")})
	mk(filepath.Join(chrome, "Profile 3", "History"), "")
	h("no table", map[string]any{"source": "chrome", "profilePath": filepath.Join(chrome, "Profile 3")})
	goldenCompare(t, "iab_profiles_b98.golden", lines)
}

// TestCtWindowCaptureB98 adds what TestWindowCapture* leave out: the
// write errors, the host's error bodies, the default file name and URLs
// Node refuses that look like loopback.
func TestCtWindowCaptureB98(t *testing.T) {
	// route: POST /api/window-capture
	// route: POST /api/window-capture/native-host
	c := newClient(t)
	var lines []string
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	stamp := regexp.MustCompile(`"/[^"]*/Alma \d{4}-\d\d-\d\d at \d\d\.\d\d\.\d\d\.png"`)
	add := func(name string, r *ctResp) {
		s := strings.ReplaceAll(strings.TrimSpace(string(r.Body)), dir, "<dir>")
		lines = append(lines, name+": "+strconv.Itoa(r.Status)+" "+stamp.ReplaceAllString(s, `"<tmp>/<stamp>"`))
	}
	add("no host", c.post("/api/window-capture", map[string]any{"output": filepath.Join(dir, "x.png")}))
	for _, u := range []string{"http://localhost.", "http://0x7f.1.2", "http://[::2]:9", "HTTPS://127.0.0.1", "http://127.0.0.1.5.6.7", "http://4294967296"} {
		add("register "+u, c.post("/api/window-capture/native-host", map[string]any{"url": u, "token": "0123456789abcdef"}))
	}
	h := newFakeCaptureHost(t)
	t.Cleanup(func() { ctDropCaptureHost(t, c) })
	add("register", c.post("/api/window-capture/native-host", map[string]any{"url": h.srv.URL + "///", "token": uniq("ct-b98-capture-token")}))
	add("enoent", c.post("/api/window-capture", map[string]any{"output": filepath.Join(dir, "no", "x.png")}))
	add("eisdir", c.post("/api/window-capture", map[string]any{"output": dir}))
	add("enotdir", c.post("/api/window-capture", map[string]any{"output": filepath.Join(dir, "f", "x.png")}))
	r := c.post("/api/window-capture", map[string]any{"output": "relative.png", "padding": 4.5, "redact": "yes"})
	add("default name", r)
	if p := str(r.Obj()["path"]); p != "" {
		os.Remove(p)
	}
	for _, rep := range []struct {
		status int
		body   string
	}{
		{500, `{"error":"Screen Recording is off"}`},
		{503, `{"error":""}`},
		{502, `not json`},
		{500, "\uFEFF{\"error\":7}"},
		{500, `{"error":[]}`},
		{404, `null`},
		{500, `{"error":{"a":1}}`},
	} {
		h.set(rep.status, []byte(rep.body))
		add("host "+strconv.Itoa(rep.status)+" "+rep.body, c.post("/api/window-capture", nil))
	}
	h.set(200, []byte("\x89PNG"))
	goldenCompare(t, "window_capture_b98.golden", lines)
}
