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

// The recorder is never started (POST /api/activity-recorder/start would
// capture the screen and monitor input); everything here reads or changes
// state of a stopped recorder. Headless, nothing records, so the store holds
// no sessions of its own.

// arConfig returns the recorder config, creating the services (and the
// store) on first use, and restores it when the test ends.
func arConfig(t *testing.T, c *ctClient) map[string]any {
	t.Helper()
	cfg := c.get("/api/activity-recorder/config").Want(200).Obj()
	t.Cleanup(func() { c.put("/api/activity-recorder/config", cfg) })
	return cfg
}

var arConfigShape = obj{
	"enabled": "bool", "outputDir": "string", "snapshotDebounceMs": "number", "heartbeatIntervalMs": "number",
	"idleThresholdMs": "number", "typingPauseMs": "number", "visualCheckIntervalMs": "number",
	"histogramChangeThreshold": "number", "pixelDiffThreshold": "number", "pixelTolerance": "number",
	"enableOcr": "bool", "ocrLanguages": arr{"string"}, "ocrEveryN": "number", "enableInputMonitor": "bool",
	"sensitiveApps": arr{"string"}, "maxStorageBytes": "number", "captureFormat": "string", "jpegQuality": "number",
	"browserPollIntervalMs": "number", "nativeCaptureMac": "bool",
}

func TestActivityRecorderConfigAndStatus(t *testing.T) {
	c := newClient(t)

	// route: GET /api/activity-recorder/config
	cfg := arConfig(t, c)
	assertShape(t, "config", cfg, arConfigShape)

	// route: GET /api/activity-recorder/status
	st := c.get("/api/activity-recorder/status").Want(200).Obj()
	assertShape(t, "status", st, obj{
		"running": false, "currentSessionId": "null", "screenLocked": "bool", "frontmost": "object",
		"config": arConfigShape, "outputDir": cfg["outputDir"], "totalBytes": "number", "sessionCount": "number",
	})

	// route: PUT /api/activity-recorder/config
	// Values are normalized: minimums, clamps, 0 disables the pollers.
	out := t.TempDir()
	got := c.put("/api/activity-recorder/config", map[string]any{
		"outputDir": out, "snapshotDebounceMs": 10, "heartbeatIntervalMs": 1, "typingPauseMs": 5,
		"visualCheckIntervalMs": 5000, "browserPollIntervalMs": -1, "ocrEveryN": 2.6, "jpegQuality": 200,
		"sensitiveApps": []any{"com.ct.app"}, "enabled": true,
	}).Want(200).Obj()
	assertShape(t, "config normalized", got, obj{
		"outputDir": out, "snapshotDebounceMs": 3000.0, "heartbeatIntervalMs": 60000.0, "typingPauseMs": 800.0,
		"visualCheckIntervalMs": 10000.0, "browserPollIntervalMs": 0.0, "ocrEveryN": 3.0, "jpegQuality": 95.0,
		"sensitiveApps": arr{"com.ct.app"}, "enabled": true,
		// Untouched keys keep their values.
		"captureFormat": cfg["captureFormat"], "idleThresholdMs": cfg["idleThresholdMs"],
	})
	if n := len(got["sensitiveApps"].([]any)); n != 1 {
		t.Errorf("sensitiveApps not replaced: %v", got["sensitiveApps"])
	}
	got = c.put("/api/activity-recorder/config", map[string]any{"jpegQuality": 1, "visualCheckIntervalMs": 0}).Want(200).Obj()
	if got["jpegQuality"] != 30.0 || got["visualCheckIntervalMs"] != 0.0 || got["outputDir"] != out {
		t.Errorf("config after second PUT = %v", got)
	}
	// The change is read back, and enabling it does not start a stopped recorder.
	if g := c.get("/api/activity-recorder/config").Want(200).Obj(); g["jpegQuality"] != 30.0 || g["outputDir"] != out {
		t.Errorf("GET config after PUT = %v", g)
	}
	st = c.get("/api/activity-recorder/status").Want(200).Obj()
	if st["running"] != false || st["outputDir"] != out {
		t.Errorf("status after PUT = %v", st)
	}

	// route: POST /api/activity-recorder/stop
	assertShape(t, "stop", c.post("/api/activity-recorder/stop", map[string]any{}).Want(200).Obj(), obj{"running": false})
	if c.get("/api/activity-recorder/status").Want(200).Obj()["running"] != false {
		t.Errorf("running after stop")
	}
}

func TestActivityRecorderPermissions(t *testing.T) {
	c := newClient(t)
	// route: GET /api/activity-recorder/permissions
	r := c.get("/api/activity-recorder/permissions")
	if r.Status == 500 {
		// NODE-BUG: on macOS the headless Electron shim has no
		// systemPreferences.isTrustedAccessibilityClient, so the route
		// answers 500 {error} instead of the permission state.
		assertShape(t, "permissions error", r.Obj(), obj{"error": "string"})
	} else {
		r.Want(200)
		assertShape(t, "permissions", r.Obj(), obj{"platform": "string", "screenRecording": "string", "accessibility": "bool", "openSettingsCapable": "bool"})
	}

	// route: POST /api/activity-recorder/permissions/open
	// (Headless, shell.openExternal only logs; nothing opens.)
	for _, which := range []string{"screen", "accessibility", "ct-unknown"} {
		o := c.post("/api/activity-recorder/permissions/open?which="+which, map[string]any{}).Want(200).Obj()
		if o["ok"] != true && !(o["ok"] == false && o["reason"] == "not darwin") {
			t.Errorf("permissions/open %s = %v", which, o)
		}
	}
}

func TestActivityRecorderSnapshotFile(t *testing.T) {
	c := newClient(t)
	arConfig(t, c)
	base := t.TempDir()
	out := filepath.Join(base, "rec")
	if err := os.MkdirAll(filepath.Join(out, "snapshots"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.put("/api/activity-recorder/config", map[string]any{"outputDir": out}).Want(200)

	// route: GET /api/activity-recorder/snapshot-file
	r := c.get("/api/activity-recorder/snapshot-file").Want(400)
	if got := str(r.Obj()["error"]); got != "path required" {
		t.Errorf("no path error = %q", got)
	}
	img := filepath.Join(out, "snapshots", "ct.jpg")
	ctTempFile(t, img, []byte("ct-jpeg-bytes"))
	r = c.get("/api/activity-recorder/snapshot-file?path=" + esc(img)).Want(200)
	if string(r.Body) != "ct-jpeg-bytes" || !strings.Contains(r.Header.Get("Content-Type"), "image/jpeg") {
		t.Errorf("snapshot = %q (%s)", r.Body, r.Header.Get("Content-Type"))
	}
	// Paths are resolved before the check.
	c.get("/api/activity-recorder/snapshot-file?path=" + esc(filepath.Join(out, "snapshots", "..", "snapshots", "ct.jpg"))).Want(200)
	r = c.get("/api/activity-recorder/snapshot-file?path=" + esc(filepath.Join(out, "missing.jpg"))).Want(404)
	if got := str(r.Obj()["error"]); got != "not found" {
		t.Errorf("missing error = %q", got)
	}
	outside := filepath.Join(base, "outside.txt")
	ctTempFile(t, outside, []byte("secret"))
	for _, p := range []string{outside, filepath.Join(out, "..", "outside.txt"), "/etc/hosts"} {
		r = c.get("/api/activity-recorder/snapshot-file?path=" + esc(p)).Want(403)
		if got := str(r.Obj()["error"]); got != "forbidden path" {
			t.Errorf("%s error = %q", p, got)
		}
	}
	// The root check is containment, not a string prefix: a sibling
	// directory whose name extends the output dir's (<outputDir>x/...) is
	// outside, and so is a symlink inside the output dir that points out.
	sib := out + "x"
	if err := os.MkdirAll(sib, 0o755); err != nil {
		t.Fatal(err)
	}
	ctTempFile(t, filepath.Join(sib, "s.txt"), []byte("sibling"))
	link := filepath.Join(out, "snapshots", "ct-link.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(sib, "s.txt"), link} {
		r = c.get("/api/activity-recorder/snapshot-file?path=" + esc(p)).Want(403)
		if got := str(r.Obj()["error"]); got != "forbidden path" {
			t.Errorf("%s error = %q", p, got)
		}
	}
}

func TestActivityRecorderSessionsAndSearch(t *testing.T) {
	c := newClient(t)
	arConfig(t, c)

	// route: GET /api/activity-recorder/sessions
	for _, q := range []string{"", "?limit=5&offset=0", "?since=0&until=1&analysisStatus=analyzed"} {
		s := c.get("/api/activity-recorder/sessions" + q).Want(200).Obj()
		assertShape(t, "sessions"+q, s, obj{"sessions": arr{obj{"id": "string"}}})
	}
	if n := len(c.get("/api/activity-recorder/sessions?since=0&until=1").Want(200).Obj()["sessions"].([]any)); n != 0 {
		t.Errorf("sessions in 1970 = %d", n)
	}

	missing := uniq("ct-session")
	// route: GET /api/activity-recorder/sessions/:id
	r := c.get("/api/activity-recorder/sessions/" + missing).Want(404)
	if got := str(r.Obj()["error"]); got != "not found" {
		t.Errorf("unknown session error = %q", got)
	}
	// route: POST /api/activity-recorder/sessions/:id/analyze
	// An unknown session is a no-op; the answer is the (absent) session.
	r = c.post("/api/activity-recorder/sessions/"+missing+"/analyze", map[string]any{}).Want(200)
	if b := strings.TrimSpace(string(r.Body)); b != "" && b != "null" {
		t.Errorf("analyze unknown session body = %q", b)
	}
	// route: DELETE /api/activity-recorder/sessions/:id
	assertShape(t, "delete unknown session", c.del("/api/activity-recorder/sessions/"+missing).Want(200).Obj(), obj{"ok": true})

	// route: GET /api/activity-recorder/search/keyword
	assertShape(t, "keyword empty", c.get("/api/activity-recorder/search/keyword").Want(200).Obj(), obj{"results": arr{}})
	kw := c.get("/api/activity-recorder/search/keyword?q=" + esc(uniq("ct-nothing")) + "&limit=5").Want(200).Obj()
	if n := len(kw["results"].([]any)); n != 0 {
		t.Errorf("keyword search for a unique word found %d", n)
	}

	// route: GET /api/activity-recorder/search/semantic
	// Only the empty query: a real one loads a local embedding model.
	for _, q := range []string{"", "?q=", "?q=%20%20"} {
		assertShape(t, "semantic empty", c.get("/api/activity-recorder/search/semantic"+q).Want(200).Obj(), obj{"results": arr{}})
	}

	// route: GET /api/activity-recorder/suggestions
	// No analyzed sessions: no suggestions (and no model call).
	sg := c.get("/api/activity-recorder/suggestions").Want(200).Obj()
	assertShape(t, "suggestions", sg, obj{"suggestions": arr{"string"}})
	c.get("/api/activity-recorder/suggestions?force=1").Want(200)
}

var dateKeyRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func TestActivityRecorderDigestAndReport(t *testing.T) {
	c := newClient(t)
	arConfig(t, c)

	// route: GET /api/activity-recorder/digest
	for _, q := range []string{"", "?lookbackMin=1&maxAnalyzed=0", "?lookbackMin=99999&maxCrystals=3", "?lookbackMin=abc"} {
		r := c.get("/api/activity-recorder/digest" + q).Want(200)
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "text/markdown") {
			t.Errorf("digest%s content type %q", q, r.Header.Get("Content-Type"))
		}
		if b := string(r.Body); b != "_No recent activity recorded._" && !strings.HasPrefix(b, "# Recent activity digest") {
			t.Errorf("digest%s body = %q", q, b)
		}
	}

	// route: GET /api/activity-recorder/report/:dateKey
	for _, k := range []string{"2001-2-3", "tomorrow", "20010203"} {
		r := c.get("/api/activity-recorder/report/" + k).Want(400)
		if got := str(r.Obj()["error"]); got != `dateKey must be YYYY-MM-DD, "today", or "yesterday"` {
			t.Errorf("report %s error = %q", k, got)
		}
	}
	const past = "2001-02-03"
	rep := c.get("/api/activity-recorder/report/" + past + "?format=json&force=1").Want(200).Obj()
	assertShape(t, "report", rep, obj{
		"dateKey": past, "markdown": "string", "isPartial": false, "model": "null", "generatedAt": "number",
		"stats": obj{"sessionCount": 0.0, "analyzedCount": 0.0, "totalActiveMinutes": 0.0, "clusterCount": 0.0, "topApps": arr{}},
	})
	if md := str(rep["markdown"]); !strings.HasPrefix(md, "# "+past) {
		t.Errorf("report markdown = %q", md)
	}
	// Past days are served from the cache (a fixed generatedAt — the write
	// time, a moment before the fresh answer's) unless forced.
	time.Sleep(5 * time.Millisecond)
	again := c.get("/api/activity-recorder/report/" + past + "?format=json").Want(200).Obj()
	again2 := c.get("/api/activity-recorder/report/" + past + "?format=json").Want(200).Obj()
	ga, _ := again["generatedAt"].(float64)
	if again2["generatedAt"] != again["generatedAt"] || again["markdown"] != rep["markdown"] || ga > rep["generatedAt"].(float64) {
		t.Errorf("cached report = %v / %v, want a fixed generatedAt <= %v", again, again2["generatedAt"], rep["generatedAt"])
	}
	time.Sleep(5 * time.Millisecond)
	forced := c.get("/api/activity-recorder/report/" + past + "?format=json&force=true&skeletonOnly=1").Want(200).Obj()
	if forced["generatedAt"].(float64) <= rep["generatedAt"].(float64) {
		t.Errorf("forced report not regenerated: %v", forced["generatedAt"])
	}
	// Without format=json the markdown itself.
	r := c.get("/api/activity-recorder/report/" + past).Want(200)
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "text/markdown") || string(r.Body) != str(forced["markdown"]) {
		t.Errorf("markdown report = %q (%s)", r.Body, r.Header.Get("Content-Type"))
	}
	// today/yesterday resolve to local date keys; today is partial.
	today := c.get("/api/activity-recorder/report/today?format=json&skeletonOnly=1").Want(200).Obj()
	yest := c.get("/api/activity-recorder/report/yesterday?format=json&skeletonOnly=1").Want(200).Obj()
	tk, yk := str(today["dateKey"]), str(yest["dateKey"])
	if !dateKeyRE.MatchString(tk) || !dateKeyRE.MatchString(yk) || yk >= tk {
		t.Errorf("today=%q yesterday=%q", tk, yk)
	}
	if today["isPartial"] != true || yest["isPartial"] != false {
		t.Errorf("isPartial today=%v yesterday=%v", today["isPartial"], yest["isPartial"])
	}
}

func TestActivityRecorderSummaries(t *testing.T) {
	c := newClient(t)
	arConfig(t, c)
	const day = "2001-02-03"

	// route: POST /api/activity-recorder/summary/daily/:dateKey
	// (narrative=true would call the tool model; not used.)
	d := c.post("/api/activity-recorder/summary/daily/"+day, map[string]any{}).Want(200).Obj()
	assertShape(t, "daily summary", d, obj{
		"id": "string", "kind": "daily", "dateKey": day, "summary": "null", "model": "null", "isPartial": false,
		"createdAt": "number", "updatedAt": "number",
		"stats": obj{"dateKey": day, "sessionCount": 0.0, "totalActiveMs": 0.0, "analyzedCount": 0.0, "notWorthCount": 0.0,
			"snapshotCount": 0.0, "ocrCharCount": 0.0, "apps": arr{}, "hours": arr{}, "keyMoments": arr{}},
	})
	// Regenerating updates the same row.
	time.Sleep(5 * time.Millisecond)
	d2 := c.post("/api/activity-recorder/summary/daily/"+day, map[string]any{}).Want(200).Obj()
	if d2["id"] != d["id"] || d2["createdAt"] != d["createdAt"] || d2["updatedAt"].(float64) <= d["updatedAt"].(float64) {
		t.Errorf("regenerated daily = %v, want same row, newer updatedAt", d2)
	}

	// route: GET /api/activity-recorder/summary/daily/:dateKey
	g := c.get("/api/activity-recorder/summary/daily/" + day).Want(200).Obj()
	if g["id"] != d2["id"] || g["updatedAt"] != d2["updatedAt"] {
		t.Errorf("cached daily = %v", g)
	}
	// NODE-BUG: the GET summary routes do not validate the key; any key
	// without a row answers 200 null.
	if b := strings.TrimSpace(string(c.get("/api/activity-recorder/summary/daily/" + esc(uniq("ct-bad"))).Want(200).Body)); b != "null" {
		t.Errorf("daily summary for an unknown key = %q, want null", b)
	}

	// route: POST /api/activity-recorder/summary/weekly/:endDateKey
	w := c.post("/api/activity-recorder/summary/weekly/"+day, map[string]any{}).Want(200).Obj()
	assertShape(t, "weekly summary", w, obj{
		"id": "string", "kind": "weekly", "dateKey": "string", "summary": "null", "model": "null", "isPartial": false,
		"createdAt": "number", "updatedAt": "number",
		"stats": obj{"weekKey": "string", "startDate": "string", "endDate": day, "totalActiveMs": 0.0, "sessionCount": 0.0,
			"apps": arr{}, "daily": arr{obj{"dateKey": "string", "activeMs": 0.0, "sessionCount": 0.0}}},
	})
	wk := str(w["dateKey"])
	if wk != dig(w, "stats", "weekKey") || !regexp.MustCompile(`^2001-W\d{2}$`).MatchString(wk) {
		t.Errorf("weekly dateKey %q, stats.weekKey %v", wk, dig(w, "stats", "weekKey"))
	}
	if n := len(dig(w, "stats", "daily").([]any)); n != 7 {
		t.Errorf("weekly daily entries = %d, want 7", n)
	}

	// route: GET /api/activity-recorder/summary/weekly/:weekKey
	gw := c.get("/api/activity-recorder/summary/weekly/" + wk).Want(200).Obj()
	if gw["id"] != w["id"] || gw["kind"] != "weekly" {
		t.Errorf("cached weekly = %v", gw)
	}
	// The weekly row is keyed by week, not by the end date.
	if b := strings.TrimSpace(string(c.get("/api/activity-recorder/summary/weekly/" + day).Want(200).Body)); b != "null" {
		t.Errorf("weekly by end date = %q, want null", b)
	}
}
