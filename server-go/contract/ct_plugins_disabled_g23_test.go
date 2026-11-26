//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestCtPluginsDisabledIdleG23 pins the plugin reads of a launch whose
// plugins are all disabled (contract.sh CT_G23_PLUGINS=1 seeds ct-g23-off:
// its row, disabled, with an installUrl and settings, and a denied record
// of one of its two manifest permissions; loadPlugins grants the other),
// recorded in node mode against the eager Node. A fresh lazy server starts
// no Node at boot and answers them all, the update check 20 s in included,
// from Go's stand-in for the host; once Node wakes, it answers the same:
//
//	CT_G23_PLUGINS=1 CT_UPDATE_GOLDEN=1 CT_RUN='^TestCtPluginsDisabledIdleG23$' sh scripts/contract.sh node
//	CT_G23_PLUGINS=1 ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtPluginsDisabledIdleG23$' sh scripts/contract.sh go
func TestCtPluginsDisabledIdleG23(t *testing.T) {
	if os.Getenv("CT_G23_PLUGINS") != "1" {
		t.Skip("needs contract.sh's CT_G23_PLUGINS=1 seed")
	}
	c := newClient(t)
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	lazy := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go"
	fresh := lazy && os.Getenv("ALMA_CT_LAZY_FRESH") == "1" && logf != ""
	home := filepath.Dir(os.Getenv("ALMA_CT_DATA"))
	stamp := regexp.MustCompile(`"(\d{4})-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z"`)
	norm := func(s string) string {
		if home != "." && home != "/" {
			s = strings.ReplaceAll(s, home, "<home>")
		}
		return stamp.ReplaceAllStringFunc(s, func(m string) string {
			if strings.HasPrefix(m, `"2001-`) {
				return m
			}
			return `"<now>"`
		})
	}
	var lines []string
	get := func(label, p string) {
		r := c.get(p)
		lines = append(lines, label+": "+itoa(r.Status)+" "+norm(string(r.Body)))
	}
	const id = "/api/plugins/ct-g23-off"
	reads := func(when string) {
		// route: GET /api/plugins
		get(when+" list", "/api/plugins")
		// route: GET /api/plugins/:id
		get(when+" one", id)
		get(when+" unknown", "/api/plugins/ct-g23-none")
		// route: GET /api/plugins/:id/settings
		get(when+" settings", id+"/settings")
		// route: GET /api/plugins/:id/permissions
		get(when+" permissions", id+"/permissions")
		// route: GET /api/plugins/updates/known
		get(when+" known", "/api/plugins/updates/known")
	}
	ws := wsDial(t, "/ws/settings")
	mark := ws.mark()
	isUpdates := func(m map[string]any) bool { return m["type"] == "plugin_updates_available" }
	frame := func(label string, from int) {
		ws.waitFor(from, 60*time.Second, label, isUpdates)
		for _, raw := range ws.rawSince(from) {
			if strings.Contains(raw, `"plugin_updates_available"`) {
				lines = append(lines, label+": "+norm(raw))
				return
			}
		}
	}
	reads("boot")
	if fresh {
		g21NoNode(t, logf, "plugin reads")
	}
	// The scheduled check, 20 s after boot (the registry is a closed port).
	frame("scheduled check", mark)
	get("after the check known", "/api/plugins/updates/known")
	mark = ws.mark()
	// route: GET /api/plugins/updates
	get("check", "/api/plugins/updates")
	frame("check broadcast", mark)
	if fresh {
		g21NoNode(t, logf, "plugin update checks")
		b, _ := os.ReadFile(logf)
		if strings.Contains(string(b), "Scheduled update check failed") {
			t.Errorf("the scheduled check failed in Go")
		}
	}
	if lazy {
		ctG22WakeNode(c)
	}
	reads("awake")
	// route: PUT /api/plugins/:id/settings
	r := c.put(id+"/settings", map[string]any{"k": 6})
	lines = append(lines, "put settings: "+itoa(r.Status)+" "+norm(string(r.Body)))
	get("after put one", id)

	got := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "plugins-disabled-idle-g23.golden.txt")
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("golden:\n%s", got)
		return
	}
	want, _ := os.ReadFile(golden)
	if got != string(want) {
		t.Errorf("differs from %s; got:\n%s\nwant:\n%s", golden, got, want)
	}
}
