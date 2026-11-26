//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestCtActivityIdleG23 pins the activity services Go stands in for while
// the lazy Node child is idle (ensureActivityServices(): the store and a
// recorder constructed, never started) against Node, recorded in node mode
// (CT_UPDATE_GOLDEN=1): the config and status reads, PUT config's answer,
// the settings section it saves and its settings_updated frame on
// /ws/settings (one per change, none for a PUT that changes nothing), the
// session list, the empty semantic search and stop. A fresh lazy server
// answers all of it without Node; the Node a digest query it cannot parse
// then wakes has built the services before that request reaches it (the
// prime), and its status matches:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtActivityIdleG23 sh scripts/contract.sh node
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtActivityIdleG23$' sh scripts/contract.sh go
func TestCtActivityIdleG23(t *testing.T) {
	c := newClient(t)
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	lazy := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go"
	fresh := lazy && os.Getenv("ALMA_CT_LAZY_FRESH") == "1" && logf != ""
	readLog := func() string { b, _ := os.ReadFile(logf); return string(b) }
	if fresh && strings.Contains(readLog(), "[GoLazy] wake") {
		fresh = false // Node is up already
	}
	home := filepath.Dir(os.Getenv("ALMA_CT_DATA"))
	out := t.TempDir()
	norm := func(s string) string {
		s = strings.ReplaceAll(s, out, "<out>")
		if home != "." && home != "/" {
			s = strings.ReplaceAll(s, home, "<home>")
		}
		return s
	}
	// The store's own numbers (sessions other tests on a shared server
	// left) are not this port's: Go reads them from the database either way.
	counts := regexp.MustCompile(`"(totalBytes|sessionCount)":\d+`)
	var lines []string
	rec := func(label string, r *ctResp) {
		body := counts.ReplaceAllString(strings.TrimSpace(string(r.Body)), `"$1":N`)
		lines = append(lines, label+": "+itoa(r.Status)+" "+norm(body))
	}
	// The keys of the section this test writes (a shared server's earlier
	// tests restore their config by PUTting all of it).
	section := func(raw []byte) string {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			return "bad settings: " + err.Error()
		}
		var sec map[string]json.RawMessage
		if err := json.Unmarshal(m["activityRecorder"], &sec); err != nil {
			return "bad section: " + string(m["activityRecorder"])
		}
		own := map[string]json.RawMessage{}
		for _, k := range []string{"outputDir", "jpegQuality", "snapshotDebounceMs", "sensitiveApps"} {
			if v, ok := sec[k]; ok {
				own[k] = v
			}
		}
		b, _ := json.Marshal(own)
		return norm(string(b))
	}

	// route: GET /api/activity-recorder/config
	first := c.get("/api/activity-recorder/config").Want(200)
	rec("config", first)
	cfg := first.Obj()
	t.Cleanup(func() { c.put("/api/activity-recorder/config", cfg) })
	// route: GET /api/activity-recorder/status
	rec("status", c.get("/api/activity-recorder/status").Want(200))

	// route: WS /ws/settings
	ws := wsDial(t, "/ws/settings")
	put := map[string]any{
		"outputDir": out, "jpegQuality": 70, "snapshotDebounceMs": 10,
		"sensitiveApps": []any{"org.bitwarden.desktop", "com.ct.g23", 7},
	}
	for i, label := range []string{"put", "put again"} {
		mark := ws.mark()
		// route: PUT /api/activity-recorder/config
		rec(label, c.put("/api/activity-recorder/config", put).Want(200))
		if i == 0 {
			ws.waitFor(mark, 5*time.Second, "settings_updated", func(m map[string]any) bool { return m["type"] == "settings_updated" })
		}
		time.Sleep(300 * time.Millisecond) // a second frame would show here
		var frames []string
		for _, raw := range ws.rawSince(mark) {
			var m struct {
				Type string          `json:"type"`
				Data json.RawMessage `json:"data"`
			}
			if json.Unmarshal([]byte(raw), &m) == nil && m.Type == "settings_updated" {
				frames = append(frames, section(m.Data))
			}
		}
		lines = append(lines, "  settings_updated "+itoa(len(frames))+" "+strings.Join(frames, " | "))
	}
	// route: GET /api/settings
	lines = append(lines, "settings section: "+section(c.get("/api/settings").Want(200).Body))
	rec("config after put", c.get("/api/activity-recorder/config").Want(200))
	rec("status after put", c.get("/api/activity-recorder/status").Want(200))
	// route: GET /api/activity-recorder/sessions
	sessions := c.get("/api/activity-recorder/sessions?limit=5")
	lines = append(lines, "sessions: "+itoa(sessions.Status)+" "+strings.Join(sortedKeys(sessions.Obj()), ","))
	// route: GET /api/activity-recorder/search/semantic
	rec("semantic", c.get("/api/activity-recorder/search/semantic?q=%20"))
	// route: POST /api/activity-recorder/stop
	rec("stop", c.post("/api/activity-recorder/stop", map[string]any{}))
	rec("status after stop", c.get("/api/activity-recorder/status").Want(200))

	if fresh {
		g21NoNode(t, logf, "activity recorder")
		if k := strings.Count(readLog(), "activity recorder config saved in Go (Node idle)"); k != 2 {
			t.Errorf("fresh: %d of 2 config PUTs answered in Go", k)
		}
	}
	// A query Go hands to Node (parseInt's NaN): the Node it wakes answers
	// from the store the eager Node built at the first GET config, not 503
	// "not initialized" (the prime).
	dg := c.get("/api/activity-recorder/digest?lookbackMin=x")
	if dg.Status == 200 {
		lines = append(lines, "digest (Node's): 200")
	} else {
		rec("digest (Node's)", dg)
	}
	if lazy {
		ctG22WakeNode(c)
	}
	rec("status after wake", c.get("/api/activity-recorder/status").Want(200))

	got := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "activity-idle-g23.golden.txt")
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
	if fresh && !strings.Contains(readLog(), "[GoLazy] prime: Node built the activity services (store true, recorder replayed true, 1 follows)") {
		t.Errorf("the Node Go woke was not primed; prime lines:\n%s", regexp.MustCompile(`(?m)^.*\[GoLazy\] prime.*$`).FindAllString(readLog(), -1))
	}
}
