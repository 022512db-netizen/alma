//go:build contract

package contract

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestCtActivityKeepG23 pins the recorder's config across settings writes
// that drop keys from settings.activityRecorder, recorded in node mode
// (CT_UPDATE_GOLDEN=1) against the eager Node, whose recorder, once built,
// follows each changed section with updateConfig ({...config, ...section}:
// a key the section no longer has keeps its value; a null section changes
// nothing). A fresh lazy server answers it without Node from the recorder
// Go built at the first GET config; a section value Go does not compute
// (a string where a number goes, which Node turns into NaN) hands the reads
// to Node, which the prime gives the same history, so it answers as the
// eager one does:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtActivityKeepG23 sh scripts/contract.sh node
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtActivityKeepG23$' sh scripts/contract.sh go
func TestCtActivityKeepG23(t *testing.T) {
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
	// The keys this test writes, in this order (a shared server's earlier
	// tests leave the others as they restored them).
	keys := []string{"outputDir", "jpegQuality", "ocrEveryN", "snapshotDebounceMs"}
	pick := func(raw json.RawMessage) string {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil || m == nil {
			return "not an object: " + string(raw)
		}
		var b bytes.Buffer
		b.WriteString("{")
		for _, k := range keys {
			if v, ok := m[k]; ok {
				if b.Len() > 1 {
					b.WriteString(",")
				}
				b.WriteString(`"` + k + `":` + string(v))
			}
		}
		b.WriteString("}")
		return norm(b.String())
	}
	field := func(raw []byte, k string) json.RawMessage {
		var m map[string]json.RawMessage
		_ = json.Unmarshal(raw, &m)
		return m[k]
	}
	var lines []string
	add := func(label string, r *ctResp, body string) {
		lines = append(lines, label+": "+itoa(r.Status)+" "+body)
	}
	config := func(label string) {
		// route: GET /api/activity-recorder/config
		r := c.get("/api/activity-recorder/config")
		add(label, r, pick(r.Body))
	}
	status := func(label string) {
		// route: GET /api/activity-recorder/status
		r := c.get("/api/activity-recorder/status")
		add(label, r, "running "+string(field(r.Body, "running"))+" config "+pick(field(r.Body, "config")))
	}
	settings := func(label string, body map[string]any) {
		// route: PUT /api/settings
		r := c.put("/api/settings", body)
		add(label, r, "section "+pick(field(r.Body, "activityRecorder")))
	}

	first := c.get("/api/activity-recorder/config").Want(200)
	cfg := first.Obj()
	t.Cleanup(func() { c.put("/api/activity-recorder/config", cfg) })

	settings("settings with all four", map[string]any{"activityRecorder": map[string]any{
		"outputDir": out, "jpegQuality": 70, "ocrEveryN": 5, "snapshotDebounceMs": 4000,
	}})
	config("config")
	settings("settings section null", map[string]any{"activityRecorder": nil})
	config("config after null")
	settings("settings with two", map[string]any{"activityRecorder": map[string]any{"outputDir": out, "jpegQuality": 80}})
	config("config after two")
	status("status after two")
	// route: PUT /api/activity-recorder/config
	r := c.put("/api/activity-recorder/config", map[string]any{"ocrEveryN": 2})
	add("put ocrEveryN", r, pick(r.Body))
	// route: GET /api/settings
	r = c.get("/api/settings")
	add("settings", r, "section "+pick(field(r.Body, "activityRecorder")))
	if fresh {
		g21NoNode(t, logf, "activity recorder follows")
		if k := strings.Count(readLog(), "activity recorder config saved in Go (Node idle)"); k != 1 {
			t.Errorf("fresh: %d of 1 config PUTs answered in Go", k)
		}
	}

	// A value only Node computes: the reads go to Node, built and primed
	// with the history Go's recorder followed.
	// snapshotDebounceMs, out of the section since "settings with two",
	// is only in that history.
	settings("settings quality string", map[string]any{"activityRecorder": map[string]any{"jpegQuality": "abc"}})
	config("config after string")
	if lazy {
		ctG22WakeNode(c)
	}
	status("status after wake")

	got := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "activity-keep-g23.golden.txt")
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
	if fresh && !strings.Contains(readLog(), "[GoLazy] prime: Node built the activity services (store true, recorder replayed true, 2 follows)") {
		t.Errorf("the Node Go woke was not handed the recorder's history; prime lines:\n%s", regexp.MustCompile(`(?m)^.*\[GoLazy\] prime.*$`).FindAllString(readLog(), -1))
	}
}
